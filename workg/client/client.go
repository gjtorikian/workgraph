// Package client speaks the authenticated, local Workgraph v1 protocol.
package client

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/big"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"time"

	"github.com/coder/websocket"
)

type Object = map[string]any
type Profile struct {
	HostID    string `json:"hostId"`
	Endpoint  string `json:"endpoint"`
	TokenPath string `json:"tokenPath"`
}
type Meta struct {
	HostID         string   `json:"hostId"`
	InstanceID     string   `json:"instanceId"`
	APIMajor       int      `json:"apiMajor"`
	ServerVersion  string   `json:"serverVersion"`
	SlackLastSeen  string   `json:"slackLastSeen,omitempty"`
	SlackReactions Object   `json:"slackReactions,omitempty"`
	Commands       []string `json:"commands"`
	Capabilities   []string `json:"capabilities"`
}
type Project struct {
	ID          string `json:"projectId"`
	Name        string `json:"name"`
	Version     string `json:"version"`
	Coordinator string `json:"coordinator"`
	Stale       bool   `json:"stale"`
	Paused      bool   `json:"autoPaused"`
	Group       string `json:"group,omitempty"`
	Repository  string `json:"githubRepository,omitempty"`
	Refreshed   string `json:"refreshedAt,omitempty"`
}
type Target struct {
	ProjectID string `json:"projectId"`
	IssueID   string `json:"issueId"`
	Version   string `json:"version"`
}

func (t Target) Ref() string { return t.ProjectID + "/" + t.IssueID }
func (t Target) Path() string {
	return "/projects/" + url.PathEscape(t.ProjectID) + "/issues/" + url.PathEscape(t.IssueID)
}

type Attention struct {
	ID       string `json:"attentionId"`
	Kind     string `json:"kind"`
	Summary  string `json:"summary"`
	Decision string `json:"decisionId,omitempty"`
	Plan     string `json:"planId,omitempty"`
	// Suggested is a reply that the host drafted for a decision. Show it to
	// the operator. Send it only after the operator accepts it.
	Suggested string `json:"suggestedAnswer,omitempty"`
}
type PR struct {
	URL            string `json:"url"`
	Head           string `json:"headSha,omitempty"`
	State          string `json:"state"`
	GitHubHead     string `json:"githubHead,omitempty"`
	HeadRepository string `json:"headRepository,omitempty"`
	HeadBranch     string `json:"headBranch,omitempty"`
	BaseBranch     string `json:"baseBranch,omitempty"`
	Changed        bool   `json:"changed,omitempty"`
	CheckedAt      string `json:"checkedAt,omitempty"`
	MergedAt       string `json:"mergedAt,omitempty"`
	Checks         string `json:"checks,omitempty"`
	ChecksFailed   int    `json:"checksFailed,omitempty"`
	ChecksTotal    int    `json:"checksTotal,omitempty"`
	ReviewDecision string `json:"reviewDecision,omitempty"`
	MergeState     string `json:"mergeState,omitempty"`
	Draft          bool   `json:"draft,omitempty"`
	Comments       int    `json:"comments,omitempty"`
	Reviews        int    `json:"reviews,omitempty"`
}
type Task struct {
	QueueReason   string         `json:"queueReason,omitempty"`
	QueueLimit    int            `json:"queueLimit,omitempty"`
	RunningTasks  []string       `json:"runningTasks,omitempty"`
	BatchID       string         `json:"batchId,omitempty"`
	WaitingFor    []string       `json:"waitingFor,omitempty"`
	QueuePosition int            `json:"queuePosition,omitempty"`
	State         string         `json:"state"`
	Mode          string         `json:"mode"`
	Paths         []string       `json:"paths"`
	After         []string       `json:"after"`
	InspectedPull bool           `json:"inspectedPull,omitempty"`
	ReviewContext *ReviewContext `json:"reviewContext,omitempty"`
	EditSource    *EditSource    `json:"editSource,omitempty"`
}

// EditSource is the PR commit that a local edit started from. IssueID names
// the review that originated the edit. It is empty for a direct request to
// change a PR.
type EditSource struct {
	IssueID string `json:"issueId,omitempty"`
	Head    string `json:"headSha"`
}
type ReviewContext struct {
	Kind   string `json:"kind"`
	Commit string `json:"commit"`
}
type CommentDraft struct {
	URL  string `json:"url"`
	Body string `json:"body"`
}

// EditDraft has the edit instructions that the worker of a read-only task
// wrote. Push is true when the operator asked for a push.
type EditDraft struct {
	URL          string `json:"url"`
	Instructions string `json:"instructions"`
	Push         bool   `json:"push"`
}

type Operation struct {
	Name      string `json:"name"`
	StartedAt string `json:"startedAt"`
	Reason    string `json:"reason,omitempty"`
}

type Issue struct {
	PushStatus string `json:"pushStatus,omitempty"`
	// Change is the name of the change of an edit that a read-only task
	// started. The title of such an edit is the title of that task.
	Change string `json:"change,omitempty"`
	// Comment is the PR comment that the worker drafted. Nothing is posted
	// until the operator sends the text in a comment command.
	Comment *CommentDraft `json:"commentDraft,omitempty"`
	// Edits has the instructions for a change to the PR of a read-only task.
	// No work starts until the operator sends them in a pull-edits command.
	Edits       *EditDraft `json:"editDraft,omitempty"`
	Task        *Task      `json:"task,omitempty"`
	Target      Target     `json:"target"`
	Title       string     `json:"title"`
	Status      string     `json:"status"`
	Phase       *string    `json:"phase"`
	State       string     `json:"displayState"`
	Actions     []string   `json:"actions"`
	Attention   *Attention `json:"attention,omitempty"`
	PR          *PR        `json:"pullRequest,omitempty"`
	Current     Object     `json:"current,omitempty"`
	Operation   *Operation `json:"operation,omitempty"`
	Unconfirmed bool       `json:"unconfirmedHalt,omitempty"`
	Expires     string     `json:"leaseExpiresAt,omitempty"`
}

func (i Issue) Label() string {
	if i.Unconfirmed {
		return "halt unconfirmed"
	}
	if i.Attention != nil {
		return i.Attention.Kind
	}
	// The last recorded attempt can predate a merge or have an incomplete
	// trace. Keep its state in the run history, separate from the issue.
	if i.State == "done" {
		if i.PR != nil && i.PR.State == "MERGED" {
			return "merged"
		}
		return i.State
	}
	// Private workflows can move on while Current still describes the
	// previous worker. Its result belongs in the run history.
	if i.Task != nil && i.Task.State == "working" && i.Task.Mode == "workflow" {
		s, _ := i.Current["state"].(string)
		if s != "quiet" && s != "unknown" && i.Phase != nil {
			switch *i.Phase {
			case "planning", "implementing", "reviewing", "revising", "verifying":
				return *i.Phase
			}
		}
		if (s == "succeeded" || s == "finished" || s == "") && i.State == "working" {
			return "working"
		}
	}
	if s, ok := i.Current["state"].(string); ok {
		// The implementer can finish before the coordinator checks its
		// result or starts the reviewer. Only the whole task can be verified.
		if i.State == "reviewing" && (s == "succeeded" || s == "finished" || s == "working") {
			if i.Phase != nil && *i.Phase == "verifying" {
				return "verifying"
			}
			return "reviewing"
		}
		return s
	}
	if i.Phase != nil {
		return *i.Phase
	}
	return i.State
}

type TaskCapacity struct {
	Maximum   int      `json:"maximum"`
	Running   int      `json:"running"`
	Budget    int      `json:"budgetPercent"`
	Resume    int      `json:"resumePercent"`
	CPU       *int     `json:"cpuPercent,omitempty"`
	Memory    *int     `json:"memoryPercent,omitempty"`
	PausedFor []string `json:"pausedFor,omitempty"`
}
type Snapshot struct {
	Capacity   *TaskCapacity `json:"taskCapacity,omitempty"`
	HostID     string        `json:"hostId"`
	InstanceID string        `json:"instanceId"`
	AsOf       string        `json:"asOf"`
	Projects   []Project     `json:"projects"`
	Issues     []Issue       `json:"issues"`
	Notices    []Object      `json:"notices"`
	Demo       bool          `json:"demo,omitempty"`
}

func (s Snapshot) Name(id string) string {
	for _, p := range s.Projects {
		if p.ID == id {
			return p.Name
		}
	}
	return id
}

type Failure struct {
	Exit    int
	Problem Object
	cause   error
}

func (e *Failure) Unwrap() error { return e.cause }
func (e *Failure) Error() string { return fmt.Sprint(e.Problem["message"]) }
func Fail(n int, msg string) *Failure {
	return &Failure{Exit: n, Problem: Object{"code": []string{"", "failed", "invalid_input", "not_found", "conflict", "unavailable", "uncertain"}[n], "message": msg}}
}

func readFailure(err error, fallback string) *Failure {
	if errors.Is(err, context.DeadlineExceeded) {
		f := Fail(5, "Timed out waiting for workgraphd")
		f.cause = context.DeadlineExceeded
		return f
	}
	return Fail(5, fallback)
}
func (s Snapshot) Project(ref string) (Project, error) {
	var matches []Project
	for _, p := range s.Projects {
		if p.ID == ref {
			return p, nil
		}
		if p.Name == ref {
			matches = append(matches, p)
		}
	}
	if len(matches) != 1 {
		return Project{}, Fail(3, "Expected one registered project matching "+ref)
	}
	return matches[0], nil
}
func (s Snapshot) Resolve(ref string) (Issue, error) {
	var found []Issue
	var names []string
	p, id, full := strings.Cut(ref, "/")
	if !full {
		id = p
	}
	byID := slices.ContainsFunc(s.Projects, func(x Project) bool { return x.ID == p })
	for _, i := range s.Issues {
		if i.Target.IssueID == id && (!full || i.Target.ProjectID == p || !byID && s.Name(i.Target.ProjectID) == p) {
			found = append(found, i)
			names = append(names, i.Target.Ref())
		}
	}
	if len(found) == 1 {
		return found[0], nil
	}
	if len(found) == 0 {
		return Issue{}, Fail(3, "No exact issue matches "+ref)
	}
	e := Fail(3, "Ambiguous issue. Choose "+strings.Join(names, ", "))
	e.Problem["candidates"] = names
	return Issue{}, e
}
func Root(env, fallback string) string {
	if dir := os.Getenv(env); dir != "" {
		return dir
	}
	home, _ := os.UserHomeDir()
	return filepath.Join(home, fallback)
}
func ProfilePath() string {
	if name := os.Getenv("WORKG_PROFILE"); name != "" {
		return name
	}
	dir := os.Getenv("WORKGRAPHD_CONFIG_DIR")
	if dir == "" {
		dir = filepath.Join(Root("XDG_CONFIG_HOME", ".config"), "workgraphd")
	}
	return filepath.Join(dir, "profile.json")
}
func UUID() string {
	var b [16]byte
	rand.Read(b[:])
	b[6] = b[6]&15 | 64
	b[8] = b[8]&63 | 128
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[:4], b[4:6], b[6:8], b[8:10], b[10:])
}
func Private(path string, b []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(path), ".tmp-")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	defer f.Close()
	if _, err = f.Write(b); err != nil {
		return err
	}
	if err = f.Sync(); err != nil {
		return err
	}
	if err = f.Close(); err != nil {
		return err
	}
	return os.Rename(f.Name(), path)
}
func State() string { return filepath.Join(Root("XDG_STATE_HOME", ".local/state"), "workg") }
func privateRead(file string) ([]byte, error) {
	st, err := os.Lstat(file)
	if err != nil || !st.Mode().IsRegular() || st.Mode().Perm()&0077 != 0 || int(st.Sys().(*syscall.Stat_t).Uid) != os.Getuid() {
		return nil, Fail(5, "Missing or unsafe owner-only file "+file)
	}
	return os.ReadFile(file)
}

type Client struct {
	Profile Profile
	Meta    Meta
	token   string
	http    *http.Client
}

func Connect(ctx context.Context, file string) (*Client, error) {
	b, err := privateRead(file)
	if err != nil {
		return nil, err
	}
	var p Profile
	if json.Unmarshal(b, &p) != nil || p.HostID == "" {
		return nil, Fail(5, "Invalid profile")
	}
	u, e := url.Parse(p.Endpoint)
	if e != nil || u.Scheme != "http" || u.Hostname() != "127.0.0.1" || u.Port() == "" || u.User != nil || u.Path != "/api/v1" || u.RawQuery != "" || u.Fragment != "" {
		return nil, Fail(5, "Expected a loopback v1 endpoint")
	}
	b, err = privateRead(p.TokenPath)
	if err != nil {
		return nil, err
	}
	c := &Client{Profile: p, token: strings.TrimSpace(string(b)), http: &http.Client{Transport: &http.Transport{Proxy: nil}, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}
	if err = c.Get(ctx, "/meta", &c.Meta); err != nil {
		return nil, err
	}
	if c.Meta.APIMajor != 1 || p.HostID != c.Meta.HostID {
		return nil, Fail(5, "Profile host or API mismatch. Check workgraphd.")
	}
	return c, nil
}
func (c *Client) headers() http.Header {
	return http.Header{"Authorization": {"Bearer " + c.token}, "Content-Type": {"application/json"}}
}
func (c *Client) Get(ctx context.Context, path string, dest any) error {
	return c.request(ctx, path, nil, dest)
}

// Post performs an authenticated read with a structured request body.
func (c *Client) Post(ctx context.Context, path string, data Object, dest any) error {
	b, e := json.Marshal(data)
	if e != nil {
		return e
	}
	return c.request(ctx, path, b, dest)
}
func (c *Client) request(ctx context.Context, path string, body []byte, dest any) error {
	timeout := 35 * time.Second
	if path == "/task-plans" {
		// A filtered PR list can require separate routing and selection calls.
		timeout = 7 * time.Minute
	} else if path == "/follow-up-plans" {
		// Routing and composing a GitHub review can each take three minutes.
		timeout = 8 * time.Minute
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	method := "GET"
	if body != nil {
		method = "POST"
	}
	req, err := http.NewRequestWithContext(ctx, method, c.Profile.Endpoint+path, bytes.NewReader(body))
	if err != nil {
		return Fail(2, "Invalid path")
	}
	req.Header = c.headers()
	if path == "/follow-up-plans" {
		// A running Inbox may outlive an upgrade of the daemon.
		req.Header.Set("X-Workgraph-Features", "pr-actions")
	}
	res, err := c.http.Do(req)
	if err != nil {
		return readFailure(err, "Cannot reach workgraphd at "+c.Profile.Endpoint)
	}
	defer res.Body.Close()
	dec := json.NewDecoder(io.LimitReader(res.Body, 32<<20))
	if res.StatusCode/100 != 2 {
		var problem Object
		if err := dec.Decode(&problem); err != nil || problem["message"] == nil {
			return readFailure(err, "Invalid service response")
		}
		n := map[int]int{400: 2, 401: 5, 403: 5, 404: 3, 409: 4, 410: 6, 422: 1, 503: 5}[res.StatusCode]
		if n == 0 {
			n = 1
		}
		if r, ok := problem["receipt"].(Object); ok && (r["state"] == "unknown" || r["state"] == "partial") {
			n = 6
		}
		return &Failure{Exit: n, Problem: problem}
	}
	if err := dec.Decode(dest); err != nil {
		return readFailure(err, "Unreadable service response")
	}
	return nil
}
func (c *Client) Work(ctx context.Context, all bool) (Snapshot, error) {
	var s Snapshot
	path := "/work"
	if all {
		path += "?include=all"
	}
	err := c.Get(ctx, path, &s)
	if err == nil && s.HostID != c.Meta.HostID {
		err = Fail(5, "Workgraph host changed")
	}
	return s, err
}
func (c *Client) Send(ctx context.Context, envelope Object) (Object, error) {
	action, _ := envelope["action"].(Object)
	kind, _ := action["kind"].(string)
	if envelope["hostId"] != c.Meta.HostID {
		return nil, Fail(4, "Host changed")
	}
	if !slices.Contains(c.Meta.Commands, kind) {
		return nil, Fail(4, "Operation unavailable on this host. Check workg doctor.")
	}
	id, _ := envelope["commandId"].(string)
	if len(id) != 36 || strings.ContainsAny(id, "/.\\") {
		return nil, Fail(2, "Expected a command UUID")
	}
	b, e := json.Marshal(envelope)
	if e != nil {
		return nil, e
	}
	pending := filepath.Join(State(), "pending", id)
	if e = Private(pending, []byte(c.Meta.HostID)); e != nil {
		return nil, e
	}
	var result Object
	e = c.request(ctx, "/commands", b, &result)
	if e != nil {
		var f *Failure
		if errors.As(e, &f) && f.Exit == 5 {
			// A confirmed rejection (for example, GitHub read unavailable)
			// includes its own actionable error. Only a lost reply needs recovery.
			if r, ok := f.Problem["receipt"].(Object); ok && r["state"] == "rejected" && r["hostId"] == c.Meta.HostID && r["commandId"] == id {
				os.Remove(pending)
				return nil, e
			}
			return nil, Fail(6, "Response uncertain. Run workg command "+id)
		}
		if errors.As(e, &f) && f.Exit != 6 {
			os.Remove(pending)
		}
		return nil, e
	}
	if result["commandId"] != id || result["hostId"] != c.Meta.HostID {
		return nil, Fail(6, "Check workg command "+id)
	}
	// A refreshed card can require a new answer after the preview. A pending
	// receipt contains no answer. Poll that receipt without sending a second command.
	if kind == "follow-up" && action["replyOnly"] == true && result["state"] == "pending" {
		wait, cancel := context.WithTimeout(ctx, 200*time.Second)
		defer cancel()
		for result["state"] == "pending" {
			select {
			case <-wait.Done():
				return nil, Fail(6, "Check workg command "+id)
			case <-time.After(time.Second):
				result, e = c.Command(wait, id)
				if e != nil {
					return nil, Fail(6, "Check workg command "+id)
				}
			}
		}
		return result, nil
	}
	if result["state"] == "applied" {
		os.Remove(pending)
	}
	return result, nil
}

// Command recovers a receipt without resubmitting its action.
func (c *Client) Command(ctx context.Context, id string) (Object, error) {
	var r Object
	if err := c.Get(ctx, "/commands/"+url.PathEscape(id), &r); err != nil {
		return nil, err
	}
	if r["hostId"] != c.Meta.HostID || r["commandId"] != id {
		return nil, Fail(5, "Wrong receipt")
	}
	if r["state"] == "applied" && len(id) == 36 && !strings.ContainsAny(id, "/.\\") {
		os.Remove(filepath.Join(State(), "pending", id))
	}
	return r, nil
}

// Changes are hints. A fresh HTTP read is always the source of truth.
func (c *Client) Changes(ctx context.Context, ch chan<- struct{}) {
	signal := func() {
		select {
		case ch <- struct{}{}:
		default:
		}
	}
	delay := time.Second
	for ctx.Err() == nil {
		dial, cancel := context.WithTimeout(ctx, 4*time.Second)
		conn, _, err := websocket.Dial(dial, "ws"+strings.TrimPrefix(c.Profile.Endpoint, "http")+"/changes", &websocket.DialOptions{HTTPHeader: c.headers(), HTTPClient: c.http})
		cancel()
		if err == nil {
			for {
				_, data, e := conn.Read(ctx)
				if e != nil {
					break
				}
				var msg struct {
					HostID string `json:"hostId"`
				}
				if json.Unmarshal(data, &msg) != nil || msg.HostID != c.Meta.HostID {
					break
				}
				delay = time.Second
				signal()
			}
			conn.CloseNow()
		}
		signal()
		jitter, _ := rand.Int(rand.Reader, big.NewInt(int64(delay/3)))
		select {
		case <-ctx.Done():
			return
		case <-time.After(min(time.Second*30, delay+time.Duration(jitter.Int64()))):
		}
		delay = min(30*time.Second, delay*2)
	}
}
