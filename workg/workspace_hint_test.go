package main

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/gjtorikian/workgraph/workg/client"
)

func TestWorkspaceHint(t *testing.T) {
	for _, tc := range []struct{ input, path, rest string }{
		{"can you implement https://github.com/example/widget/issues/88 ? it is at ~/example/sdks/frontend/widget", "", "can you implement https://github.com/example/widget/issues/88 ? it is at ~/example/sdks/frontend/widget"},
		{"fix it --cwd ~/src/platform", "~/src/platform", "fix it"},
		{"--cwd=\"/src/first project\" fix it", "/src/first project", "fix it"},
		{"fix it --cwd='/tmp/my project'", "/tmp/my project", "fix it"},
		{"dir is at ~/src/project", "", "dir is at ~/src/project"},
		{"read ~/project", "", "read ~/project"},
		{"read /tmp/a in this dir", "", "read /tmp/a in this dir"},
		{"show path to a directory", "", "show path to a directory"},
		{"change dir is at $(pwd)", "", "change dir is at $(pwd)"},
	} {
		if path, rest := workspaceHint(tc.input); path != tc.path || rest != tc.rest {
			t.Errorf("%q gave %q and %q", tc.input, path, rest)
		}
	}
}

func TestTaskPreviewUsesEditedDirectory(t *testing.T) {
	const question = "why is " + githubPR + " failing?"
	const directory = "~/sdks/platform"
	const suffix = " dir is at " + directory
	connectTestHost(t, httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Method + " " + r.URL.Path {
		case "GET /api/v1/meta":
			json.NewEncoder(w).Encode(client.Meta{HostID: "local", APIMajor: 1, Commands: []string{"run"}})
		case "POST /api/v1/task-plans":
			var req struct {
				Description string
				Paths       []string
				ReadOnly    bool
				Scratch     bool
			}
			if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
				t.Error(err)
			}
			switch {
			case req.Scratch:
				if len(req.Paths) != 0 {
					t.Error("Hint took precedence over scratch")
				}
			case req.Description == question+suffix:
				if len(req.Paths) != 0 || req.ReadOnly {
					t.Errorf("wrong preview: %+v", req)
				}
				req.Paths = []string{directory} // The host planner selects the literal path.
			case req.Description == "fix it"+suffix:
				if !slices.Equal(req.Paths, []string{"/explicit"}) || req.ReadOnly {
					t.Errorf("explicit path lost: %+v", req)
				}
			default:
				t.Errorf("unexpected preview %+v", req)
			}
			json.NewEncoder(w).Encode(taskPlans{HostID: "local", Choices: []taskChoice{{
				Location: strings.Join(req.Paths, " + "), Action: obj{"kind": "run", "description": req.Description},
			}}})
		default:
			t.Errorf("unexpected request %s %s", r.Method, r.URL)
			http.NotFound(w, r)
		}
	})))
	m := &model{section: "inbox", w: 38, h: 20}
	press(m, "n")
	press(m, question)
	press(m, "enter")
	updateInbox(m, planned{lookup: m.lookup, err: errors.New("No local match")})
	press(m, "left")
	if m.notice != "No local match" {
		t.Fatal("cursor movement dismissed the error")
	}
	updateInbox(m, tea.KeyMsg{Type: tea.KeyEnd})
	press(m, suffix)
	if m.notice != "" || m.draft != question+suffix {
		t.Fatal(m.View())
	}
	cmd := press(m, "enter")
	if cmd == nil {
		t.Fatal("missing new preview")
	}
	updateInbox(m, cmd())
	if m.busy || len(m.taskChoices) != 1 || m.taskChoices[0].Location != directory {
		t.Fatal(m.View())
	}
	fits(t, *m)
	for _, req := range []obj{
		{"description": "fix it" + suffix, "paths": []string{"/explicit"}},
		{"description": "fix it" + suffix, "scratch": true},
	} {
		if _, err := resolveTask(req); err != nil {
			t.Fatal(err)
		}
	}
}

func TestOnlyCurrentLookupCanChangeTaskDraft(t *testing.T) {
	m := phone(t)
	press(m, "n")
	press(m, "why is "+githubPR+" failing?")
	press(m, "enter")
	first := m.lookup
	if first == nil || !m.busy {
		t.Fatal("expected lookup")
	}
	if cmd := press(m, "enter"); cmd != nil || m.lookup != first {
		t.Fatal("duplicate lookup")
	}
	cancelled := false
	cancel := first.cancel
	first.cancel = func() { cancelled = true; cancel() }
	press(m, " dir is at ~/sdks/platform")
	if !cancelled || m.busy || m.lookup != nil || m.notice != "" {
		t.Fatal(m.View())
	}
	press(m, "enter")
	second := m.lookup
	if second == nil || second == first {
		t.Fatal("expected fresh lookup")
	}
	updateInbox(m, planned{lookup: first, plans: taskPlans{Choices: []taskChoice{{Location: "/old"}}}})
	updateInbox(m, planned{lookup: first, err: errors.New("stale lookup error")})
	if m.lookup != second || !m.busy || len(m.taskChoices) != 0 || strings.Contains(m.notice, "stale") {
		t.Fatal(m.View())
	}
	press(m, "esc")
	updateInbox(m, planned{lookup: second, err: errors.New("cancelled lookup")})
	if m.busy || m.lookup != nil || m.notice != "" || !strings.HasSuffix(m.draft, "~/sdks/platform") {
		t.Fatal(m.View())
	}
}
