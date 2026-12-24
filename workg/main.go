package main

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"os/exec"
	"os/signal"
	"regexp"
	"slices"
	"strings"
	"syscall"
	"time"
	"unicode"

	"github.com/charmbracelet/x/ansi"
	"github.com/charmbracelet/x/term"
	"github.com/gjtorikian/workgraph/workg/client"
	"github.com/spf13/cobra"
)

type obj = client.Object

var fail = client.Fail
var opt struct {
	profile, run, execution, role, decision, version, feedback, instructions, id, ref, bodyFile string
	json, plain, follow, all, again, force, yes, activity, dry, interactive, preview            bool
}
var cli *client.Client
var ctx = context.Background()

const version = "0.1.0"

func safe(v string) string {
	return strings.Map(func(r rune) rune {
		if r == '\n' {
			return r
		}
		if unicode.IsControl(r) || unicode.Is(unicode.Cf, r) {
			return ' '
		}
		return r
	}, ansi.Strip(v))
}
func flat(v string) string { return strings.Join(strings.Fields(safe(v)), " ") }
func val(o obj, k string) string {
	if o[k] == nil {
		return ""
	}
	return fmt.Sprint(o[k])
}
func emit(o any) error    { return json.NewEncoder(os.Stdout).Encode(o) }
func pretty(o any) string { b, _ := json.MarshalIndent(o, "", "  "); return safe(string(b)) }
func printResult(o any, t string) error {
	if opt.json {
		return emit(o)
	}
	_, err := fmt.Println(safe(t))
	return err
}
func tty() bool { return term.IsTerminal(os.Stdout.Fd()) && term.IsTerminal(os.Stdin.Fd()) }

// show prints the plan of a command that starts at once. A command does not
// ask a question: the --preview option shows the same plan and starts nothing.
func show(plan string) {
	if !opt.json {
		fmt.Fprintln(os.Stderr, safe(plan))
	}
}
func input(args []string, prompt string) (string, error) {
	if len(args) > 0 && args[0] != "-" {
		return strings.Join(args, " "), nil
	}
	if term.IsTerminal(os.Stdin.Fd()) {
		if opt.json {
			return "", fail(2, "Use stdin or a text argument")
		}
		fmt.Fprint(os.Stderr, safe(prompt)+"\n> ")
		s, err := bufio.NewReader(os.Stdin).ReadString('\n')
		return strings.TrimSpace(s), err
	}
	b, e := io.ReadAll(io.LimitReader(os.Stdin, 80001))
	if e != nil || len(b) > 80000 {
		return "", fail(2, "Unreadable or oversized input")
	}
	return strings.TrimSpace(string(b)), nil
}
func (d detail) text() string {
	i := d.Issue
	lines := []string{i.Target.Ref() + "  ·  " + i.Label(), i.Title, "Version " + i.Target.Version}
	if i.Task != nil {
		lines = lines[:1]
		if source := i.Task.EditSource; source != nil {
			head := source.Head[:min(8, len(source.Head))]
			if source.IssueID == "" {
				// A direct request to change a PR has no review before it.
				lines = append(lines, "Started from the PR head  ·  "+head)
			} else {
				lines = append(lines, "Original review  workg show tasks/"+source.IssueID+"  ·  "+head)
			}
		}
	}
	if i.PR != nil {
		lines = append(lines, i.PR.URL+"  "+i.PR.State+" "+i.PR.Head)
		if i.PR.CheckedAt != "" {
			lines = append(lines, prFacts(i.PR))
		}
	}
	if hasLocalEdits(i) {
		lines = append(lines, "Local edits  workg fix "+i.Target.Ref()+" --preview")
	}
	lines = append(lines, queueLines(i)...)
	if hint := activityHint(i); hint != "" {
		lines = append(lines, hint)
	}
	if i.PushStatus != "" {
		lines = append(lines, i.PushStatus)
	}
	for n := len(d.Discussion) - 1; n >= 0; n-- {
		turn := d.Discussion[n]
		lines = append(lines, "", "You asked  "+safe(val(turn, "question")), safe(val(turn, "answer")))
	}
	if d.Planning != "" {
		lines = append(lines, d.Planning)
	}
	if hasLocalDiff(i) {
		lines = append(lines, "Inspect  workg diff "+i.Target.Ref())
		if slices.Contains(i.Actions, "deliver") {
			lines = append(lines, "Make a PR  workg deliver "+i.Target.Ref())
		} else if i.PR != nil && i.PR.State == "OPEN" && !i.PR.Changed &&
			(i.Target.ProjectID != "tasks" || canPushEdits() && editSource(i) != nil && i.Task.State == "verified" && i.Status != "closed") {
			lines = append(lines, "Update PR  workg push "+i.Target.Ref())
		}
	}
	if d.Workspace != "" {
		lines = append(lines, "Workspace  "+d.Workspace)
	}
	if d.WorktreeCleanup != nil {
		lines = append(lines, "Worktree  "+d.WorktreeCleanup.text())
	}
	if d.FailedCheckOutput != "" {
		lines = append(lines, "", "Failed check · saved output", d.FailedCheckOutput)
	}
	if i.Task != nil {
		if c := i.Task.ReviewContext; c != nil {
			lines = append(lines, "Review source  "+c.Kind+" "+c.Commit+" (read-only)")
		}
		if len(i.Task.After) > 0 {
			lines = append(lines, "After "+strings.Join(i.Task.After, ", "))
		}
		if d.Result != "" {
			lines = append(lines, "", taskResult(i, d.Result))
			if change := d.verifiedChange(); change != "" {
				lines = append(lines, "", change)
			}
		}
		for n := len(d.Turns) - 1; n >= 0; n-- {
			if n < len(d.Turns)-1 {
				if earlier := val(d.Turns[n], "output"); earlier != "" {
					lines = append(lines, "", "Earlier result", earlier)
				} else if val(d.Turns[n], "input") == val(d.Turns[n+1], "input") {
					continue
				}
			}
			lines = append(lines, "", "Request  "+val(d.Turns[n], "input"))
		}
		d.Description = ""
		d.Timeline = nil
	} else if d.Result != "" {
		lines = append(lines, "", "Implementation report", d.Result)
	} else if clippedCompletion(val(i.Current, "summary")) {
		lines = append(lines, "", "Activity preview · full report unavailable")
	}
	if a := i.Attention; a != nil {
		if d.Result == "" || i.Task == nil && a.Kind != "verified" {
			lines = append(lines, "", taskResult(i, a.Summary))
		}
		if a.Decision != "" {
			lines = append(lines, "Decision "+a.Decision)
		}
	}
	for _, part := range []struct{ k, v string }{{d.reviewHeading(), d.reviewNote()}, {"Request", d.Description}, {"Acceptance", d.Acceptance}, {"Plan", planText(d.Plan)}} {
		if part.v != "" {
			lines = append(lines, "", part.k, part.v)
		}
	}
	if len(i.Actions) > 0 {
		lines = append(lines, "", "Actions  "+strings.Join(i.Actions, " · "))
	}
	for _, r := range d.Executions {
		lines = append(lines, "", summary(r))
	}
	for _, a := range d.Artifacts {
		lines = append(lines, val(a, "label")+"  "+val(a, "artifactId"))
	}
	for _, t := range d.Timeline {
		s := val(t, "summary")
		if d.hasReport(i.Current) && val(t, "runId") == val(i.Current, "runId") &&
			val(t, "executionId") == val(i.Current, "executionId") && strings.HasPrefix(s, "run-completed ") {
			s = "run-completed · see implementation report above"
		} else if d.Plan != "" && strings.HasPrefix(s, "run-completed {") && val(t, "executionId") != "" {
			// The timeline only has a clipped preview. Match the execution
			// before hiding it so JSON from unrelated runs stays readable.
			for _, r := range d.Executions {
				if val(r, "role") == "planner" && val(r, "runId") == val(t, "runId") && val(r, "executionId") == val(t, "executionId") {
					s = "run-completed · planning finished"
					break
				}
			}
		}
		lines = append(lines, val(t, "at")+"  "+s)
	}
	return safe(strings.Join(lines, "\n"))
}

type worktreeCleanup struct {
	State  string `json:"state"`
	Reason string `json:"reason"`
}

func (c worktreeCleanup) text() string {
	if c.State == "kept" {
		return "Kept · " + c.Reason
	}
	return c.Reason
}

type detail struct {
	Discussion        []obj            `json:"discussion,omitempty"`
	Result            string           `json:"result,omitempty"`
	ResultTraceID     string           `json:"resultTraceId,omitempty"`
	FailedCheckOutput string           `json:"failedCheckOutput,omitempty"`
	Workspace         string           `json:"workspace,omitempty"`
	WorktreeCleanup   *worktreeCleanup `json:"worktreeCleanup,omitempty"`
	Turns             []obj            `json:"turns,omitempty"`
	Issue             client.Issue     `json:"issue"`
	Description       string           `json:"description,omitempty"`
	Acceptance        string           `json:"acceptanceCriteria,omitempty"`
	Plan              string           `json:"plan,omitempty"`
	Planning          string           `json:"planning,omitempty"`
	Review            string           `json:"review,omitempty"`
	Executions        []obj            `json:"executions"`
	Artifacts         []obj            `json:"artifacts"`
	Timeline          []obj            `json:"timeline,omitempty"`
}

func inspect(t client.Target) (detail, error) {
	return fetchDetail(ctx, t, true)
}

// Only the CLI history and the explanation for an escalated run need the
// paginated timeline. Browsing a list should cost one read per selection.
func fetchDetail(ctx context.Context, t client.Target, history bool) (detail, error) {
	var d detail
	if e := cli.Get(ctx, t.Path(), &d); e != nil || !history {
		return d, e
	}
	cursor := ""
	for {
		var page struct {
			Entries    []obj
			NextCursor string
		}
		if e := cli.Get(ctx, t.Path()+"/timeline?limit=500"+cursor, &page); e != nil {
			return d, e
		}
		d.Timeline = append(d.Timeline, page.Entries...)
		if page.NextCursor == "" {
			break
		}
		cursor = "&cursor=" + url.QueryEscape(page.NextCursor)
	}
	return d, nil
}
func summary(e obj) string {
	return strings.Join([]string{val(e, "runId"), val(e, "executionId"), val(e, "role"), val(e, "model"), val(e, "state"), val(e, "coverage"), val(e, "coverageReason")}, " ")
}
func eventText(e obj) string {
	return strings.TrimSpace(strings.Join([]string{val(e, "at"), val(e, "kind"), val(e, "tool"), val(e, "outcome"), val(e, "summary")}, " "))
}

type page struct {
	Events           []obj
	NextAfter        int
	HasMore, Settled bool
}

func events(r obj, after int) (page, error) {
	var out page
	for {
		var p page
		err := cli.Get(ctx, fmt.Sprintf("/traces/%s/events?after=%d&limit=500", url.PathEscape(val(r, "traceId")), after), &p)
		if err != nil {
			return out, err
		}
		out.Events = append(out.Events, p.Events...)
		out.NextAfter = p.NextAfter
		out.Settled = p.Settled
		if !p.HasMore {
			return out, nil
		}
		if p.NextAfter <= after {
			return out, fail(5, "Invalid next cursor")
		}
		after = p.NextAfter
	}
}
func readDetail(name, ref string) error {
	s, e := cli.Work(ctx, true)
	if e != nil {
		return e
	}
	i, e := s.Resolve(ref)
	if e != nil {
		return e
	}
	d, e := inspect(i.Target)
	if e != nil {
		return e
	}
	if name == "diff" && hasLocalDiff(d.Issue) {
		d, err := readLocalDiff(d.Issue.Target)
		if err != nil {
			return err
		}
		return listResult(d, d.Diff)
	}
	switch name {
	case "show":
		return listResult(d, d.text())
	case "why":
		return interpret("Explain the evidence, linking run IDs and times. Do not propose actions.", &d)
	case "runs":
		var lines []string
		for _, r := range d.Executions {
			lines = append(lines, summary(r))
		}
		if len(lines) == 0 {
			lines = append(lines, "No recorded executions. See workg show "+i.Target.Ref())
		}
		return listResult(d.Executions, strings.Join(lines, "\n"))
	case "diff", "artifact":
		for _, a := range d.Artifacts {
			if name == "diff" && a["kind"] == "patch" || name == "artifact" && a["artifactId"] == opt.id {
				var out obj
				if e = cli.Get(ctx, "/artifacts/"+url.PathEscape(val(a, "artifactId")), &out); e != nil {
					return e
				}
				return listResult(out, val(out, "text"))
			}
		}
		return fail(3, "No matching artifact for this issue")
	}
	var selected obj
	for _, r := range d.Executions {
		if (opt.run == "" || opt.run == r["runId"]) && (opt.execution == "" || opt.execution == r["executionId"]) && (opt.role == "" || opt.role == r["role"]) {
			selected = r
			break
		}
	}
	if selected == nil {
		return fail(3, "No matching execution. See workg show "+i.Target.Ref())
	}
	if opt.follow && !opt.json {
		fmt.Println(safe(summary(selected)))
	}
	after := 0
	for {
		p, e := events(selected, after)
		if e != nil {
			var f *client.Failure
			if errors.As(e, &f) && f.Problem["code"] == "history_expired" {
				earliest, _ := f.Problem["earliestSeq"].(float64)
				if int(earliest) > after+1 {
					fmt.Fprintln(os.Stderr, "Gap in recorded history. Resuming at", earliest)
					after = int(earliest) - 1
					continue
				}
			}
			if !opt.follow || ctx.Err() != nil {
				return e
			}
			if errors.Is(e, context.DeadlineExceeded) {
				fmt.Fprintln(os.Stderr, "Refresh timed out · retrying")
			} else {
				fmt.Fprintln(os.Stderr, "Offline · retrying")
			}
			time.Sleep(2 * time.Second)
			continue
		}
		after = p.NextAfter
		items := []obj{}
		var lines []string
		for _, ev := range p.Events {
			if name == "tools" && !strings.HasPrefix(val(ev, "kind"), "tool-") {
				continue
			}
			items = append(items, ev)
			if opt.json && opt.follow {
				emit(obj{"traceId": selected["traceId"], "event": ev})
			} else if !opt.json && opt.follow {
				fmt.Println(safe(eventText(ev)))
			} else if !opt.json {
				lines = append(lines, eventText(ev))
			}
		}
		if opt.json && !opt.follow {
			return emit(obj{"execution": selected, "events": items, "nextAfter": after, "settled": p.Settled})
		}
		if !opt.follow {
			return listResult(nil, strings.Join(append([]string{summary(selected)}, lines...), "\n"))
		}
		if p.Settled {
			return nil
		}
		select {
		case <-ctx.Done():
			return nil
		case <-time.After(time.Second):
		}
	}
}
func envelope(a obj) obj {
	id := opt.id
	if id == "" {
		id = client.UUID()
	}
	return obj{"hostId": cli.Meta.HostID, "commandId": id, "action": a}
}

// A lookup always prints the original receipt. Preserve an actionable exit
// status without emitting a second document in JSON mode.
type receiptExit int

func (e receiptExit) Error() string { return "Command did not complete successfully" }
func receiptStatus(state string) error {
	switch state {
	case "applied", "pending":
		return nil
	case "unknown", "partial":
		return receiptExit(6)
	case "rejected":
		return receiptExit(1)
	default:
		return receiptExit(5)
	}
}
func receipt(r obj) error {
	lines := []string{val(r, "state") + "  " + val(r, "commandId"), val(r, "summary")}
	if evidence := val(r, "resolution"); evidence != "" {
		lines = append(lines, "Reconciled · "+safe(evidence))
	}
	if results, ok := r["results"].([]any); ok {
		for _, item := range results {
			if row, ok := item.(obj); ok {
				if row["outcome"] == "registered" || row["outcome"] == "unregistered" {
					continue
				}
				line := strings.TrimRight(val(row, "projectId")+"/"+val(row, "issueId"), "/") + "  " + val(row, "outcome")
				if src := val(row, "sourceRef"); row["outcome"] == "queued" && reviewURL.MatchString(src) {
					line += "  " + inboxTitle(src)
				}
				lines = append(lines, line)
			}
		}
	}
	if warnings, ok := r["warnings"].([]any); ok {
		for _, w := range warnings {
			lines = append(lines, fmt.Sprint(w))
		}
	}
	if err := printResult(r, strings.Join(lines, "\n")); err != nil {
		return err
	}
	return receiptStatus(val(r, "state"))
}
func send(env obj) error {
	r, e := cli.Send(ctx, env)
	if e != nil {
		return e
	}
	return receipt(r)
}

var remote = regexp.MustCompile(`^(?:(?:https?|ssh)://(?:[^/]*@)?github\.com/|git@github\.com:)([\w.-]+/[\w.-]+?)(?:\.git)?$`)

func reviewTarget(s client.Snapshot, ref string, again bool) (obj, error) {
	q := url.Values{}
	var bound *client.Issue
	if ref == "this" && opt.ref != "" {
		ref = opt.ref
	}
	if slackReviewText.MatchString(strings.TrimSpace(ref)) {
		plans, err := resolveTask(obj{"hostId": cli.Meta.HostID, "description": strings.TrimSpace(ref)})
		if err != nil {
			return nil, err
		}
		choice := plans.Choices[0]
		if choice.Action["kind"] == "review-batch" {
			return nil, fail(2, "This message has several PRs. Preview them together with workg review LINK --preview.")
		}
		return reviewAction(choice.Action, again)
	}
	if ref == "this" {
		branch, e := exec.Command("git", "symbolic-ref", "--quiet", "--short", "HEAD").Output()
		if e != nil {
			return nil, fail(3, "Detached or missing branch. Provide a PR URL.")
		}
		origin, e := exec.Command("git", "remote", "get-url", "origin").Output()
		m := remote.FindStringSubmatch(strings.TrimSpace(string(origin)))
		if e != nil || len(m) < 2 {
			return nil, fail(3, "Expected a GitHub origin")
		}
		q.Set("headRepository", m[1])
		q.Set("branch", strings.TrimSpace(string(branch)))
	} else if strings.HasPrefix(ref, "https://") {
		q.Set("url", ref)
	} else {
		i, e := s.Resolve(ref)
		if e != nil {
			return nil, e
		}
		if i.PR == nil {
			return nil, fail(3, "Selected issue has no pull request")
		}
		bound = &i
		if i.Task == nil {
			q.Set("projectId", i.Target.ProjectID)
		} else if !supports(i, "review-again") {
			return nil, fail(4, "This task cannot be re-reviewed yet. Check the current run and PR state.")
		}
		q.Set("url", i.PR.URL)
	}
	var rows []obj
	if e := cli.Get(ctx, "/review-targets?"+q.Encode(), &rows); e != nil {
		return nil, e
	}
	if len(rows) != 1 {
		return nil, fail(3, "Expected one exact PR. Candidates "+pretty(rows))
	}
	a := rows[0]
	if bound != nil && bound.Task != nil {
		if !strings.EqualFold(val(a, "url"), bound.PR.URL) || !reviewHead.MatchString(val(a, "headSha")) {
			return nil, fail(4, "Review target changed.")
		}
		return obj{"kind": "review-again", "projectId": bound.Target.ProjectID, "target": bound.Target, "url": bound.PR.URL, "headSha": a["headSha"]}, nil
	}
	if bound != nil {
		t, _ := a["target"].(obj)
		if t["issueId"] != bound.Target.IssueID || t["version"] != bound.Target.Version {
			return nil, fail(4, "Issue changed while resolving PR")
		}
	}
	return reviewAction(a, again)
}

func reviewAction(a obj, again bool) (obj, error) {
	if again {
		if a["target"] == nil {
			return nil, fail(3, "No previous review")
		}
		a["kind"] = "review-again"
	} else {
		a["kind"] = "review"
	}
	return a, nil
}
func unavailableAction(i client.Issue, kind string) error {
	if kind == "resume" && i.Task != nil && supports(i, "review-again") {
		return fail(4, "To review the latest commit on this card, run workg review "+i.Target.Ref()+" --again")
	}
	return fail(4, "Action unavailable. Refresh the issue or check workg doctor.")
}

func write(name string, args []string) error {
	if name == "review" && len(args) > 1 {
		return reviewLinks(args)
	}
	if name == "review" && listURL.MatchString(strings.TrimSpace(args[0])) {
		return reviewList(strings.TrimSpace(args[0]))
	}
	s, e := cli.Work(ctx, true)
	if e != nil {
		return e
	}
	ref := args[0]
	a := obj{}
	switch name {
	case "review":
		if slackReviewText.MatchString(strings.TrimSpace(ref)) {
			plans, err := resolveTask(obj{"hostId": cli.Meta.HostID, "description": strings.TrimSpace(ref)})
			if err != nil {
				return err
			}
			c := plans.Choices[0]
			if c.Action["kind"] == "review-batch" {
				if opt.again || opt.ref != "" {
					return fail(2, "Use a single task reference to re-review.")
				}
				return reviewBatch(c)
			}
			a, e = reviewAction(c.Action, opt.again)
		} else {
			a, e = reviewTarget(s, ref, opt.again)
		}
		if e != nil {
			return e
		}
		if opt.preview {
			return listResult(a, safe(val(a, "url")+"  "+val(a, "headSha")))
		}
		if !opt.json {
			fmt.Println(safe(val(a, "url") + "  " + val(a, "headSha")))
		}
	case "add", "import", "start-coordinator", "stop-coordinator":
		p, e := s.Project(ref)
		if e != nil {
			return e
		}
		if p.Stale {
			return fail(4, "Store unavailable")
		}
		a = obj{"projectId": p.ID, "kind": name}
		switch name {
		case "add":
			a["kind"] = "create"
			a["description"], e = input(args[1:], "New work")
			if e != nil {
				return e
			}
		case "import":
			for _, link := range args[1:] {
				if slackReviewText.MatchString(link) && !slices.Contains(cli.Meta.Capabilities, "slack-thread-imports") {
					return fail(4, "Update workgraphd to import Slack threads through Pi.")
				}
			}
			a["urls"] = args[1:]
			if opt.force {
				a["force"] = true
			}
			if opt.instructions != "" {
				a["instructions"] = opt.instructions
			}
		default:
			a["version"] = p.Version
		}
	default:
		i, e := s.Resolve(ref)
		if e != nil {
			return e
		}
		k := map[string]string{"retry": "resume", "fix": "follow-up", "follow": "follow-up", "push": "follow-up"}[name]
		if k == "" {
			k = name
		}
		// A read-only task with edit instructions starts them with fix.
		if name == "fix" && i.Edits != nil && supports(i, "pull-edits") {
			k = "pull-edits"
		}
		if !slices.Contains(i.Actions, k) {
			return unavailableAction(i, k)
		}
		a = obj{"kind": k, "target": i.Target}
		switch name {
		case "answer":
			if i.Attention == nil || i.Attention.Decision == "" {
				return fail(4, "No decision")
			}
			if opt.json || !tty() || len(args) > 1 {
				if opt.version != i.Target.Version || opt.decision != i.Attention.Decision {
					return fail(4, "Supply the displayed --decision and --version or use submit --json")
				}
			}
			a["decisionId"] = i.Attention.Decision
			prompt := i.Attention.Summary
			// Only a person at a terminal can accept the host's draft.
			draft := draftAnswer(i)
			if opt.json || !tty() || len(args) > 1 {
				draft = ""
			}
			if draft != "" {
				prompt += "\n\nDraft answer\n" + draft + "\n\nPress Enter to accept the draft, or type a different answer."
			}
			a["instructions"], e = input(args[1:], prompt)
			if e == nil && draft != "" && val(a, "instructions") == "" {
				a["instructions"] = draft
			}
		case "push":
			if !slices.Contains(cli.Meta.Capabilities, "pr-push") {
				return fail(4, "Update workgraphd for linked PR pushes.")
			}
			a["instructions"] = "push"
			a["operation"] = "push"
		case "comment":
			// The host posts the text of this command to the PR of the draft.
			// With no text and no file, the text is the draft of the worker.
			if i.Comment == nil {
				return fail(4, "No comment draft. Ask for a comment in a follow-up first.")
			}
			body := strings.TrimSpace(strings.Join(args[1:], " "))
			if opt.bodyFile != "" {
				if body != "" {
					return fail(2, "Give the text or --body-file, not both.")
				}
				var raw []byte
				if opt.bodyFile == "-" {
					raw, e = io.ReadAll(io.LimitReader(os.Stdin, 80000))
				} else {
					raw, e = os.ReadFile(opt.bodyFile)
				}
				if e != nil {
					return fail(2, "Cannot read the comment file.")
				}
				body = strings.TrimSpace(string(raw))
			}
			if body == "" {
				body = strings.TrimSpace(i.Comment.Body)
			}
			if body == "" {
				return fail(2, "The comment is empty. Nothing posted.")
			}
			a["url"] = i.Comment.URL
			a["instructions"] = body
			plan := "Comment on " + inboxTitle(i.Comment.URL) + "\n\n" + body
			if opt.preview {
				return listResult(obj{"hostId": cli.Meta.HostID, "action": a}, plan)
			}
			show(plan)
		case "follow":
			a["instructions"], e = input(args[1:], "Follow-up for "+ref)
			if e != nil {
				return e
			}
			request := val(a, "instructions")
			plan, err := planFollowUp(i, request)
			if err != nil {
				return err
			}
			if plan.Intent == "deliver" {
				return deliver(i, true)
			}
			// The non-interactive client cannot grant delivery from text.
			// Send the complete request through the ordinary local edit path.
			if plan.Intent == "edit-push" && !opt.preview {
				plan.Intent = "work"
				show("Starting local work. Use workg push on the verified result to publish it.")
			}
			choice, err := plan.choice(i, request)
			if err != nil {
				return err
			}
			a = choice.Action
			if plan.Intent == "pr-actions" {
				preview := plan.Proposal.URL + " · " + plan.Proposal.Head + "\n" + choice.confirm
				if opt.preview {
					return listResult(obj{"hostId": cli.Meta.HostID, "action": a, "confirmation": choice.confirm}, preview)
				}
				if opt.json || !tty() {
					return fail(4, "Use --preview to inspect the GitHub actions or confirm interactively. Nothing sent.")
				}
				show(preview)
				reply, err := input(nil, "Confirm these GitHub actions? [y/N]")
				if err != nil || !slices.Contains([]string{"y", "yes"}, strings.ToLower(reply)) {
					return fail(4, "Cancelled. Nothing sent.")
				}
				a["confirmed"] = true
				return send(envelope(a))
			}
			if opt.preview {
				return listResult(obj{"hostId": cli.Meta.HostID, "action": a, "location": choice.Location, "confirmation": choice.confirm}, "Follow-up for "+ref+"\n"+request+"\n"+strings.TrimSpace(editReferences(a)+"\n"+choice.confirm))
			}
			if choice.confirm != "" {
				if plan.Intent == "push" {
					return fail(4, "Confirm the push in the Inbox or run workg push "+ref+". Nothing pushed.")
				}
				return fail(4, "Confirm this action in the Inbox. Nothing started.")
			}
		case "fix":
			if k != "pull-edits" {
				return fixReview(i, args[1:])
			}
			// The host starts a separate task at the head of the PR. With no
			// text, the instructions are the draft of the worker.
			text := strings.TrimSpace(strings.Join(args[1:], " "))
			if text == "" {
				text = strings.TrimSpace(i.Edits.Instructions)
			}
			a["url"] = i.Edits.URL
			a["instructions"] = text
			plan := "Edit " + inboxTitle(i.Edits.URL) + " · no push"
			if i.Edits.Push {
				a["push"] = true
				plan = "Edit and push to " + inboxTitle(i.Edits.URL) + " after checks"
			}
			plan += "\n\n" + text
			if opt.preview {
				return listResult(obj{"hostId": cli.Meta.HostID, "action": a}, plan)
			}
			show(plan)
		case "retry":
			if i.Phase == nil || *i.Phase != "escalated" {
				return fail(4, "Retry requires a failed issue")
			}
		case "approve-plan", "reject-plan":
			if i.Attention == nil || i.Attention.Plan == "" {
				return fail(4, "No plan")
			}
			a["planId"] = i.Attention.Plan
			if name == "reject-plan" {
				a["feedback"] = opt.feedback
			}
			if opt.version != i.Target.Version {
				if !tty() || opt.json {
					return fail(4, "Supply the displayed --version")
				}
				d, err := inspect(i.Target)
				if err != nil {
					return err
				}
				if d.Issue.Target != i.Target {
					return fail(4, "The plan changed. Run the command again.")
				}
				show(planText(d.Plan))
			}
		case "delete", "merge":
			if name == "merge" {
				if i.PR == nil || i.PR.Head == "" {
					return fail(4, "Review a current head first")
				}
				a["headSha"] = i.PR.Head
			}
			// The contract field stays. The command itself is the decision.
			a["confirmed"] = true
		}
		if e != nil {
			return e
		}
	}
	return send(envelope(a))
}
func rootCommand() *cobra.Command {
	root := &cobra.Command{Use: "workg", Version: version, Short: "Manage your workgraph from a terminal or Rex", SilenceUsage: true, SilenceErrors: true, Args: cobra.NoArgs, RunE: func(c *cobra.Command, _ []string) error {
		if !tty() {
			return c.Help()
		}
		return watch(false)
	}}
	root.PersistentPreRunE = func(c *cobra.Command, _ []string) error {
		if c.Parent() != nil && c.Parent().Name() == "rex" {
			switch c.Name() {
			case "install", "uninstall", "doctor", "rehearsal":
				return nil
			}
		}
		if c.Name() == "guide" || c.Name() == "demo" || c.Parent() != nil && c.Parent().Name() == "completion" || c.Name() == "workg" && !tty() {
			return nil
		}
		var e error
		cli, e = client.Connect(ctx, opt.profile)
		return e
	}
	f := root.PersistentFlags()
	f.StringVar(&opt.profile, "profile", client.ProfilePath(), "owner-only host profile")
	f.BoolVar(&opt.json, "json", false, "machine output, no prompts")
	f.BoolVar(&opt.plain, "plain", false, "no screen controls")
	f.BoolVar(&opt.all, "all", false, "include archived work")
	// No command asks a question. Old scripts can still pass this option.
	f.BoolVarP(&opt.yes, "yes", "y", false, "accepted for old scripts, has no effect")
	_ = f.MarkHidden("yes")
	f.StringVar(&opt.id, "id", "", "command UUID or artifact ID")
	add := func(parent *cobra.Command, use, desc string, n, m int, run func([]string) error) *cobra.Command {
		c := &cobra.Command{Use: use, Short: desc, Args: cobra.RangeArgs(n, m), RunE: func(_ *cobra.Command, args []string) error { return run(args) }}
		parent.AddCommand(c)
		return c
	}
	add(root, "demo", "Try sample data offline", 0, 0, func([]string) error { return watch(true) })
	add(root, "doctor", "Verify profile and daemon", 0, 0, func([]string) error {
		return printResult(cli.Meta, "workg "+version+" · workgraphd "+cli.Meta.ServerVersion+" · "+cli.Meta.HostID+"\n"+strings.Join(cli.Meta.Capabilities, " · "))
	})
	registerHostCommands(root)
	registerReports(root)
	add(root, "inbox", "Show work and notices", 0, 0, func([]string) error {
		s, e := cli.Work(ctx, opt.all)
		if e != nil {
			return e
		}
		return listResult(s, inbox(s))
	})
	add(root, "assistant", "Check the skills and context in use on the work host", 0, 0, func(_ []string) error {
		var config struct {
			HostID string `json:"hostId"`
			Steps  []struct {
				Name         string   `json:"name"`
				Skills       []string `json:"skills"`
				ContextFiles int      `json:"contextFiles"`
				Instructions bool     `json:"instructions"`
			} `json:"steps"`
		}
		if err := cli.Get(ctx, "/assistant", &config); err != nil {
			return err
		}
		if config.HostID != cli.Meta.HostID {
			return fail(4, "Work host changed.")
		}
		lines := []string{"Workgraph assistant · host settings"}
		for _, step := range config.Steps {
			skills := strings.Join(step.Skills, ", ")
			if skills == "" {
				skills = "none"
			}
			lines = append(lines, fmt.Sprintf("%-10s  skills %s · context files %d · extra instructions %t", step.Name, safe(skills), step.ContextFiles, step.Instructions))
		}
		return listResult(config, strings.Join(lines, "\n"))
	})
	w := add(root, "watch", "Follow changes or open a selected issue", 0, 1, func(a []string) error {
		if len(a) > 0 {
			opt.ref = a[0]
		}
		return watch(false)
	})
	w.Flags().BoolVar(&opt.activity, "activity", false, "publish Rex Activity on this terminal")
	for _, name := range []string{"show", "runs", "tools", "logs", "diff", "artifact", "why"} {
		c := add(root, name+" REF", "Inspect issue "+name, 1, 1, func(a []string) error { return readDetail(name, a[0]) })
		if name == "tools" || name == "logs" {
			f := c.Flags()
			f.StringVar(&opt.run, "run", "", "workflow run ID")
			f.StringVar(&opt.execution, "execution", "", "execution ID")
			f.StringVar(&opt.role, "role", "", "worker role")
			f.BoolVar(&opt.follow, "follow", false, "follow until settled")
		}
	}
	for _, spec := range []struct {
		use, desc string
		max       int
	}{{"add PROJECT [TEXT]", "Start work", 999}, {"import PROJECT URL...", "Import issues or pull requests", 101}, {"review URL|REF|this [URL...]", "Resolve and queue exact PRs", 20}, {"answer REF [TEXT]", "Answer a pending decision", 999}, {"follow REF [TEXT]", "Send a follow-up", 999}, {"push REF", "Push the verified change to its existing PR after checks and review", 1}, {"comment REF [TEXT]", "Post the drafted comment on the PR of a task", 999}, {"fix REF [TEXT]", "Start local edits from review findings", 999}, {"halt REF", "Fence and stop one issue", 1}, {"resume REF", "Resume eligible work", 1}, {"retry REF", "Retry failed work", 1}, {"close REF", "Archive a result or stopped task locally", 1}, {"reopen REF", "Move an archived task back to the Inbox, with no new run", 1}, {"merge REF", "Approve if needed and merge a reviewed PR", 1}, {"delete REF", "Cancel and remove an issue", 1}} {
		name := strings.Fields(spec.use)[0]
		n := 1
		if name == "import" {
			n = 2
		}
		c := add(root, spec.use, spec.desc, n, spec.max, func(a []string) error { return write(name, a) })
		switch name {
		case "fix", "follow":
			c.Flags().BoolVar(&opt.preview, "preview", false, "show the request without starting work")
		case "comment":
			c.Long = "Post a comment on the PR of a host task. A worker cannot post: ask for a comment in a follow-up, and the worker writes a draft. This command posts the draft, or the TEXT, or the text of --body-file."
			c.Flags().BoolVar(&opt.preview, "preview", false, "show the comment and its PR without posting")
			c.Flags().StringVar(&opt.bodyFile, "body-file", "", "post the text of this file (- reads standard input)")
		case "close":
			c.Aliases = []string{"archive"}
		case "reopen":
			c.Aliases = []string{"unarchive"}
		case "review":
			c.Short = "Queue private reviews from GitHub, a Slack message link or an issue"
			c.Flags().BoolVar(&opt.preview, "preview", false, "check heads and dependencies without starting reviews")
			c.Flags().BoolVar(&opt.again, "again", false, "explicitly repeat")
			c.Flags().StringVar(&opt.ref, "issue", "", "bind this to an issue")
		case "import":
			c.Short = "Import an issue, PR or full Slack thread. Slack imports start project work."
			c.Flags().BoolVar(&opt.force, "force", false, "allow duplicate creation")
			c.Flags().StringVar(&opt.instructions, "instructions", "", "instructions for new PRs")
		case "answer":
			c.Flags().StringVar(&opt.version, "version", "", "observed issue version")
			c.Flags().StringVar(&opt.decision, "decision", "", "observed decision ID")
		}
	}
	for _, group := range []string{"plan", "coordinator"} {
		g := &cobra.Command{Use: group}
		root.AddCommand(g)
		names := []string{"start", "stop"}
		arg := " PROJECT"
		if group == "plan" {
			names = []string{"approve", "reject"}
			arg = " REF"
		}
		for _, name := range names {
			c := add(g, name+arg, name+" "+group, 1, 1, func(a []string) error { return write(name+"-"+group, a) })
			if group == "plan" {
				c.Flags().StringVar(&opt.version, "version", "", "observed issue version")
				if name == "reject" {
					c.Flags().StringVar(&opt.feedback, "feedback", "", "required feedback")
				}
			}
		}
	}
	add(root, "reconcile [UUID]", "Check a merge on GitHub and record its outcome without retrying", 0, 1, reconcileCommand)
	add(root, "command UUID", "Recover a submission", 1, 1, func(a []string) error {
		r, e := cli.Command(ctx, a[0])
		if e != nil {
			return e
		}
		return receipt(r)
	})
	add(root, "submit", "Submit one v1 envelope from stdin", 0, 0, func([]string) error {
		var in obj
		b, e := io.ReadAll(io.LimitReader(os.Stdin, 2<<20))
		if e != nil || json.Unmarshal(b, &in) != nil {
			return fail(2, "Expected one JSON command")
		}
		normalizeTaskEnvelope(in)
		return send(in)
	})
	add(root, "ask [TEXT]", "Ask Pi for an explanation or proposed operation", 0, 999, func(a []string) error {
		s, e := input(a, "Ask Pi")
		if e != nil {
			return e
		}
		return interpret(s, nil)
	})
	rexCommands(root)
	return root
}
func main() {
	var stop context.CancelFunc
	ctx, stop = signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := rootCommand().Execute(); err != nil && ctx.Err() == nil {
		if code, ok := err.(receiptExit); ok {
			os.Exit(int(code))
		}
		var f *client.Failure
		if !errors.As(err, &f) {
			f = fail(2, err.Error())
		}
		if opt.json {
			emit(f.Problem)
		} else {
			fmt.Fprintln(os.Stderr, safe(f.Error()))
			if r, ok := f.Problem["receipt"].(obj); ok {
				receipt(r)
			}
		}
		os.Exit(f.Exit)
	}
}
