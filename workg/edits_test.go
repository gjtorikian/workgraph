package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
	"github.com/gjtorikian/workgraph/workg/client"
)

func TestStartEditsSendsTheInstructionsOfTheField(t *testing.T) {
	pull := "https://github.com/example/demo/pull/7"
	brief := "Use the reviewed text\n\nChange notes.txt. Run the check."
	var sent atomic.Value
	card := client.Issue{
		Target: client.Target{ProjectID: "tasks", IssueID: "t-1", Version: "v1"},
		Title:  "why does this fail " + pull, Status: "open", State: "ready",
		Task:      &client.Task{State: "delivered", Mode: "inspect"},
		Attention: &client.Attention{ID: "a1", Kind: "delivered", Summary: "Not started."},
		Edits:     &client.EditDraft{URL: pull, Instructions: brief, Push: true},
		Actions:   []string{"follow-up", "close", "pull-edits"},
	}
	local := card
	local.Target.IssueID = "t-2"
	local.Edits = &client.EditDraft{URL: pull, Instructions: brief}
	connectTestHost(t, httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Method + " " + r.URL.Path {
		case "GET /api/v1/meta":
			json.NewEncoder(w).Encode(client.Meta{HostID: "local", APIMajor: 1, Commands: []string{"run", "follow-up", "pull-edits"}})
		case "GET /api/v1/work":
			json.NewEncoder(w).Encode(client.Snapshot{HostID: "local", Issues: []client.Issue{card, local}})
		case "POST /api/v1/commands":
			var req obj
			if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
				t.Error(err)
			}
			sent.Store(req)
			json.NewEncoder(w).Encode(obj{"hostId": "local", "commandId": req["commandId"], "state": "applied", "summary": "Edits queued", "results": []obj{}, "warnings": []string{}})
		default:
			t.Errorf("unexpected request %s %s", r.Method, r.URL)
			http.NotFound(w, r)
		}
	})))
	open := func(c client.Issue) *model {
		m := &model{section: "inbox", s: client.Snapshot{HostID: "local", Issues: []client.Issue{c}}, w: 100, h: 24}
		m.selectFirst()
		press(m, "?")
		if m.menuName("pull-edits") != "Start edits…" {
			t.Fatal(m.actions)
		}
		for m.actions[m.choice] != "pull-edits" {
			press(m, "j")
		}
		return m
	}
	action := func() obj {
		req, _ := sent.Load().(obj)
		a, _ := req["action"].(obj)
		return a
	}
	// The action opens the instructions of the worker. The card tells before
	// the start that the host pushes to the PR.
	m := open(card)
	if cmd := press(m, "enter"); cmd != nil || m.busy || m.editing != "pull-edits" || m.draft != brief || m.draftCursor != 0 {
		t.Fatal(m.section, m.editing, m.draft)
	}
	view := ansi.Strip(m.View())
	for _, want := range []string{"↵ Edit and push to example/demo#7 after checks", "↵ start edits  ↑↓ line  Esc cancel", "Use the reviewed text", "Change notes.txt."} {
		if !strings.Contains(view, want) {
			t.Fatalf("no %q in\n%s", want, view)
		}
	}
	// The arrows move between the lines of the field.
	next, _ := m.Update(tea.KeyMsg{Type: tea.KeyDown})
	*m = next.(model)
	next, _ = m.Update(tea.KeyMsg{Type: tea.KeyDown})
	*m = next.(model)
	press(m, "Also: ")
	want := "Use the reviewed text\n\nAlso: Change notes.txt. Run the check."
	cmd := press(m, "enter")
	if cmd == nil || !m.busy || m.draft != want {
		t.Fatalf("%q %s", m.draft, m.notice)
	}
	next, _ = m.Update(cmd())
	*m = next.(model)
	if a := action(); a["kind"] != "pull-edits" || a["url"] != pull || a["instructions"] != want || a["push"] != true || len(a) != 5 {
		t.Fatal(a)
	}
	// A card with no request for a push starts local edits only.
	sent = atomic.Value{}
	m = open(local)
	press(m, "enter")
	if view := ansi.Strip(m.View()); !strings.Contains(view, "↵ Edit example/demo#7 · no push") || strings.Contains(view, "Edit and push") {
		t.Fatal(view)
	}
	cmd = press(m, "enter")
	next, _ = m.Update(cmd())
	*m = next.(model)
	if a := action(); a["kind"] != "pull-edits" || a["instructions"] != brief || len(a) != 4 {
		t.Fatal(a)
	}
	// The card tells that the work waits for a start: in its row, in the keys
	// of the pane, and as the Tab action of the focused card. One key opens
	// the field.
	m = &model{section: "inbox", s: client.Snapshot{HostID: "local", Issues: []client.Issue{card}}, w: 100, h: 24}
	m.selectFirst()
	if humanState(card) != "edits ready to start" {
		t.Fatal(humanState(card))
	}
	if view := ansi.Strip(m.View()); !strings.Contains(view, "edits ready to start") || !strings.Contains(view, "e Start edits") {
		t.Fatal(view)
	}
	if cmd := press(m, "e"); cmd != nil || m.editing != "pull-edits" || m.draft != brief {
		t.Fatal(m.section, m.editing, m.notice)
	}
	press(m, "esc")
	m.section = "issue"
	if kind, placeholder := m.prompt(); kind != "pull-edits" || placeholder != "Start edits…" {
		t.Fatal(kind, placeholder)
	}
	if press(m, "tab"); m.editing != "pull-edits" || m.draft != brief {
		t.Fatal(m.section, m.editing)
	}
	// The edit card has the title of the question. Its row names the change.
	started := client.Issue{
		Target: client.Target{ProjectID: "tasks", IssueID: "t-9", Version: "v1"},
		Title:  card.Title, Status: "in_progress", State: "working", Change: "Use the reviewed text",
		Task:    &client.Task{State: "working", Mode: "workflow"},
		Actions: []string{"halt"},
	}
	m = &model{section: "inbox", s: client.Snapshot{HostID: "local", Issues: []client.Issue{started}}, w: 100, h: 24}
	m.selectFirst()
	if view := ansi.Strip(m.View()); !strings.Contains(view, "why does this fail example/demo#7") || !strings.Contains(view, " · Use the reviewed text · ") {
		t.Fatal(view)
	}
	// A card that lost its instructions opens no field.
	gone := card
	gone.Edits = nil
	m = open(gone)
	if cmd := press(m, "enter"); cmd != nil || m.editing != "" || !strings.Contains(m.notice, "No edit instructions") {
		t.Fatal(m.editing, m.notice)
	}

	// The fix command starts the same edits. A preview starts nothing.
	saved := opt
	t.Cleanup(func() { opt = saved })
	opt.json = true
	for _, c := range []struct {
		args []string
		text string
		push bool
	}{
		{[]string{"tasks/t-1"}, brief, true},
		{[]string{"tasks/t-1", "Only", "notes.txt"}, "Only notes.txt", true},
		{[]string{"tasks/t-2"}, brief, false},
	} {
		sent = atomic.Value{}
		opt.preview = true
		if err := write("fix", c.args); err != nil || sent.Load() != nil {
			t.Fatal("a preview starts nothing", err)
		}
		opt.preview = false
		if err := write("fix", c.args); err != nil {
			t.Fatal(err)
		}
		a := action()
		_, push := a["push"]
		if a["kind"] != "pull-edits" || a["url"] != pull || a["instructions"] != c.text || push != c.push {
			t.Fatal(c.args, a)
		}
	}
}
