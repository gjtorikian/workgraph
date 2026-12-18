package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/gjtorikian/workgraph/workg/client"
)

const slackLink = "https://example.enterprise.slack.com/archives/C0123/p1700000000000001"
const githubPR = "https://github.com/example/platform/pull/17"

// Use the real loopback client. A preview must never POST /commands, re-read
// a message on submit, or pass a Slack permalink to /review-targets.
func planHost(t *testing.T, response taskPlans) *atomic.Int32 {
	t.Helper()
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Method + " " + r.URL.Path {
		case "GET /api/v1/meta":
			json.NewEncoder(w).Encode(client.Meta{HostID: "local", APIMajor: 1, Commands: []string{"run"}, Capabilities: []string{"slack-review-links"}})
		case "POST /api/v1/task-plans":
			var req obj
			if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req["hostId"] != "local" || req["description"] == "" {
				t.Errorf("bad preview request %v", req)
			}
			calls.Add(1)
			json.NewEncoder(w).Encode(response)
		default:
			t.Errorf("unexpected request %s %s", r.Method, r.URL)
			http.NotFound(w, r)
		}
	}))
	connectTestHost(t, server)
	return &calls
}

func connectTestHost(t *testing.T, server *httptest.Server) {
	t.Helper()
	t.Cleanup(server.Close)
	dir := t.TempDir()
	profile := filepath.Join(dir, "profile.json")
	token := filepath.Join(dir, "token")
	b, _ := json.Marshal(client.Profile{HostID: "local", Endpoint: server.URL + "/api/v1", TokenPath: token})
	if err := client.Private(profile, b); err != nil {
		t.Fatal(err)
	}
	if err := client.Private(token, []byte("test")); err != nil {
		t.Fatal(err)
	}
	oldClient, oldCtx := cli, ctx
	t.Cleanup(func() { cli, ctx = oldClient, oldCtx })
	ctx = context.Background()
	var err error
	cli, err = client.Connect(ctx, profile)
	if err != nil {
		t.Fatal(err)
	}
}

func slackPlan() taskPlans {
	return taskPlans{HostID: "local", Via: "slack", Choices: []taskChoice{{
		Label: "Private review · read-only checkout", Location: "unchecked text",
		Action: obj{"kind": "review", "projectId": "tasks", "url": githubPR, "headSha": strings.Repeat("b", 40), "workspaceVersion": "commit-v1"},
	}}}
}

func TestSlackReviewCLIAndInbox(t *testing.T) {
	calls := planHost(t, slackPlan())
	a, err := reviewTarget(client.Snapshot{}, slackLink, false)
	if err != nil || a["kind"] != "review" || a["url"] != githubPR || a["workspaceVersion"] != "commit-v1" || calls.Load() != 1 {
		t.Fatalf("unexpected action %v %v", a, err)
	}
	if _, err := reviewTarget(client.Snapshot{}, slackLink, true); err == nil {
		t.Fatal("an unbound review must not be repeated")
	}
	draft := "Review this PR " + slackLink
	m := model{section: "compose", editing: "run", draft: draft, w: 37, h: 16}
	msg := m.submit()()
	next, _ := m.Update(msg)
	m = next.(model)
	view := m.View()
	if !strings.Contains(view, "example/platform#17") || !strings.Contains(view, "bbbbbbbb") || strings.Contains(view, "slack.com") || strings.Contains(view, "unchecked text") {
		t.Fatal(view)
	}
	next, cmd := m.Update(tea.KeyMsg{Type: tea.KeyEsc})
	m = next.(model)
	if cmd != nil || m.draft != draft || len(m.taskChoices) != 0 || calls.Load() != 3 {
		t.Fatal("cancel sent work, re-read the message or lost the draft")
	}
}

func TestSlackReviewRejectsUnboundRedirects(t *testing.T) {
	for name, change := range map[string]func(*taskPlans){
		"legacy scratch": func(p *taskPlans) { p.Choices[0].Action = obj{"kind": "run", "description": slackLink} },
		"many choices":   func(p *taskPlans) { p.Choices = append(p.Choices, p.Choices[0]) },
		"wrong host":     func(p *taskPlans) { p.HostID = "elsewhere" },
		"wrong source":   func(p *taskPlans) { p.Via = "" },
		"short SHA":      func(p *taskPlans) { p.Choices[0].Action["headSha"] = "abc" },
		"non-PR":         func(p *taskPlans) { p.Choices[0].Action["url"] = githubPR + "/files" },
		"message text":   func(p *taskPlans) { p.Choices[0].Action["instructions"] = "send a reply" },
	} {
		t.Run(name, func(t *testing.T) {
			p := slackPlan()
			change(&p)
			planHost(t, p)
			if _, err := resolveTask(obj{"hostId": "local", "description": slackLink}); err == nil {
				t.Fatal("accepted an unexpected redirect")
			}
		})
	}
}

func TestSlackReviewRequiresExplicitIntentAndCapableHost(t *testing.T) {
	calls := planHost(t, slackPlan())
	for _, req := range []obj{
		{"description": "review " + githubPR}, {"description": "discuss " + slackLink},
		{"description": slackLink, "scratch": true}, {"description": slackLink, "paths": []string{"/checkout"}},
		{"description": slackLink, "after": []string{"task-1"}},
	} {
		req["hostId"] = "local"
		if _, err := resolveTask(req); err == nil {
			t.Fatalf("unexpected Slack lookup for %v", req)
		}
	}
	before := calls.Load()
	cli.Meta.Capabilities = nil
	if _, err := resolveTask(obj{"hostId": "local", "description": "review " + slackLink}); err == nil || calls.Load() != before {
		t.Fatal("sent a Slack link to a host that could start a scratch task")
	}
}
