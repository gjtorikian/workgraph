package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
	"github.com/gjtorikian/workgraph/workg/client"
)

func TestCommentProgressOnReviewCard(t *testing.T) {
	m := reviewInbox(t)
	i := m.s.Issues[0]
	i.Status, i.State, i.Task.State, i.Attention = "in_progress", "working", "working", nil
	i.Current = obj{"role": "agent", "state": "working", "lastActivityAt": "2026-01-01T10:00:10Z"}
	i.Operation = &client.Operation{Name: "drafting comment", StartedAt: "2026-01-01T10:00:00Z"}
	view := strings.Join(taskProgress(i, "2026-01-01T10:00:16Z", 80), "\n")
	for _, want := range []string{"drafting comment · 16s", "6s ago", "nothing posted to GitHub"} {
		if !strings.Contains(view, want) {
			t.Fatalf("missing %q in %s", want, view)
		}
	}
}

func TestPostCommentSendsTheTextOfTheField(t *testing.T) {
	pull := "https://github.com/example/demo/pull/7"
	draft := "First line.\n\nSecond paragraph."
	var sent atomic.Value
	connectTestHost(t, httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Method + " " + r.URL.Path {
		case "GET /api/v1/meta":
			json.NewEncoder(w).Encode(client.Meta{HostID: "local", APIMajor: 1, Commands: []string{"run", "follow-up", "comment"}})
		case "POST /api/v1/commands":
			var req obj
			if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
				t.Error(err)
			}
			sent.Store(req)
			json.NewEncoder(w).Encode(obj{"hostId": "local", "commandId": req["commandId"], "state": "applied", "summary": "Comment posted · " + pull + "#issuecomment-5", "results": []obj{}, "warnings": []string{}})
		default:
			t.Errorf("unexpected request %s %s", r.Method, r.URL)
			http.NotFound(w, r)
		}
	})))
	card := client.Issue{
		Target: client.Target{ProjectID: "tasks", IssueID: "t-1", Version: "v1"},
		Title:  "is this a real problem? " + pull, Status: "open", State: "ready",
		Task:      &client.Task{State: "delivered", Mode: "inspect"},
		Attention: &client.Attention{ID: "a1", Kind: "delivered", Summary: "Not posted."},
		Comment:   &client.CommentDraft{URL: pull, Body: draft},
		Actions:   []string{"follow-up", "close", "comment"},
	}
	open := func(c client.Issue) *model {
		m := &model{section: "inbox", s: client.Snapshot{HostID: "local", Issues: []client.Issue{c}}, w: 80, h: 24}
		m.selectFirst()
		press(m, "?")
		if !slices.Contains(m.actions, "comment") || m.menuName("comment") != "Post comment…" {
			t.Fatal(m.actions)
		}
		for m.actions[m.choice] != "comment" {
			press(m, "j")
		}
		return m
	}
	key := func(m *model, k tea.KeyType) {
		next, _ := m.Update(tea.KeyMsg{Type: k})
		*m = next.(model)
	}
	// The action opens the draft of the worker in the field. Nothing is sent.
	m := open(card)
	if cmd := press(m, "enter"); cmd != nil || m.busy || m.section != "compose" || m.editing != "comment" || m.draft != draft || m.draftCursor != 0 {
		t.Fatal(m.section, m.editing, m.draft, m.draftCursor)
	}
	view := ansi.Strip(m.View())
	for _, want := range []string{"↵ Post to example/demo#7", "↵ post comment  ↑↓ line  Esc cancel", "First line.", "Second paragraph."} {
		if !strings.Contains(view, want) {
			t.Fatalf("no %q in\n%s", want, view)
		}
	}
	// The arrows move between the lines of the text, and each line has its
	// own start and end.
	key(m, tea.KeyDown)
	key(m, tea.KeyDown)
	press(m, "Edited: ")
	key(m, tea.KeyEnd)
	press(m, "!")
	key(m, tea.KeyUp)
	key(m, tea.KeyUp)
	key(m, tea.KeyEnd)
	press(m, " More.")
	key(m, tea.KeyHome)
	press(m, "> ")
	key(m, tea.KeyCtrlJ)
	want := "> \nFirst line. More.\n\nEdited: Second paragraph.!"
	if m.draft != want {
		t.Fatalf("%q", m.draft)
	}
	// Enter posts the text of the field to the PR of the draft.
	cmd := press(m, "enter")
	if cmd == nil || !m.busy {
		t.Fatal(m.notice)
	}
	next, _ := m.Update(cmd())
	*m = next.(model)
	req, _ := sent.Load().(obj)
	action, _ := req["action"].(obj)
	target, _ := action["target"].(obj)
	if action["kind"] != "comment" || action["url"] != pull || action["instructions"] != want || target["issueId"] != "t-1" || target["version"] != "v1" || len(action) != 4 {
		t.Fatal(req)
	}
	if m.busy || !strings.Contains(m.notice, "Comment posted") {
		t.Fatal(m.notice)
	}
	// Esc drops the changes of the operator. The draft of the worker stays
	// on the card.
	m = open(card)
	press(m, "enter")
	press(m, "changed ")
	press(m, "esc")
	if m.editing != "" || m.draft != "" || m.section != "inbox" {
		t.Fatal(m.section, m.editing, m.draft)
	}
	press(m, "?")
	for m.actions[m.choice] != "comment" {
		press(m, "j")
	}
	press(m, "enter")
	if m.draft != draft {
		t.Fatalf("%q", m.draft)
	}
	// The card tells that the comment waits for a post, and one key opens
	// the field.
	press(m, "esc")
	if humanState(card) != "comment ready to post" {
		t.Fatal(humanState(card))
	}
	// A narrow screen has no state line in the row. The key is in the pane.
	if view := ansi.Strip(m.View()); !strings.Contains(view, "c Post comment") {
		t.Fatal(view)
	}
	if cmd := press(m, "c"); cmd != nil || m.editing != "comment" || m.draft != draft {
		t.Fatal(m.section, m.editing, m.notice)
	}
	if kind, placeholder := (model{section: "issue", s: m.s, selected: m.selected}).prompt(); kind != "comment" || placeholder != "Post comment…" {
		t.Fatal(kind, placeholder)
	}
	// An empty field posts nothing.
	sent = atomic.Value{}
	key(m, tea.KeyCtrlU)
	if cmd := press(m, "enter"); cmd != nil || sent.Load() != nil || m.notice != "Enter text first" {
		t.Fatal(m.notice)
	}
	// A card that lost its draft opens no field.
	gone := card
	gone.Comment = nil
	m = open(gone)
	if cmd := press(m, "enter"); cmd != nil || m.editing != "" || !strings.Contains(m.notice, "No comment draft") {
		t.Fatal(m.editing, m.notice)
	}
}

func TestLineKeysKeepTheColumn(t *testing.T) {
	text := []rune("abcdef\nxy\n\nlast line")
	for _, c := range []struct{ cursor, start, end int }{{0, 0, 6}, {4, 0, 6}, {6, 0, 6}, {7, 7, 9}, {9, 7, 9}, {10, 10, 10}, {11, 11, 20}, {20, 11, 20}} {
		if s, e := lineStart(text, c.cursor), lineEnd(text, c.cursor); s != c.start || e != c.end {
			t.Fatalf("cursor %d: %d-%d, expected %d-%d", c.cursor, s, e, c.start, c.end)
		}
	}
	m := &model{section: "compose", editing: "comment", draft: string(text), draftCursor: 4}
	move := func(k tea.KeyType, want int) {
		t.Helper()
		m.edit(tea.KeyMsg{Type: k})
		if m.draftCursor != want {
			t.Fatalf("cursor %d, expected %d", m.draftCursor, want)
		}
	}
	move(tea.KeyUp, 4)    // The first line has no line above it.
	move(tea.KeyDown, 9)  // "xy" is shorter: the cursor goes to its end.
	move(tea.KeyDown, 10) // The empty line.
	move(tea.KeyDown, 11) // Column 0 of the last line.
	move(tea.KeyDown, 11) // No line below.
	move(tea.KeyEnd, 20)
	move(tea.KeyUp, 10)
	move(tea.KeyUp, 7)
	move(tea.KeyUp, 0)
}

func TestCommentCommandPostsTheDraftTheTextOrTheFile(t *testing.T) {
	pull := "https://github.com/example/demo/pull/7"
	card := client.Issue{
		Target: client.Target{ProjectID: "tasks", IssueID: "t-1", Version: "v1"},
		Title:  "is this a real problem? " + pull, Status: "open", State: "ready",
		Task:    &client.Task{State: "delivered", Mode: "inspect"},
		Comment: &client.CommentDraft{URL: pull, Body: "The draft.\n\nSecond paragraph."},
		Actions: []string{"follow-up", "close", "comment"},
	}
	bare := card
	bare.Target.IssueID, bare.Comment, bare.Actions = "t-2", nil, []string{"follow-up", "close"}
	var sent atomic.Value
	connectTestHost(t, httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Method + " " + r.URL.Path {
		case "GET /api/v1/meta":
			json.NewEncoder(w).Encode(client.Meta{HostID: "local", APIMajor: 1, Commands: []string{"follow-up", "comment"}})
		case "GET /api/v1/work":
			json.NewEncoder(w).Encode(client.Snapshot{HostID: "local", Issues: []client.Issue{card, bare}})
		case "POST /api/v1/commands":
			var req obj
			if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
				t.Error(err)
			}
			sent.Store(req)
			json.NewEncoder(w).Encode(obj{"hostId": "local", "commandId": req["commandId"], "state": "applied", "summary": "Comment posted", "results": []obj{}, "warnings": []string{}})
		default:
			t.Errorf("unexpected request %s %s", r.Method, r.URL)
			http.NotFound(w, r)
		}
	})))
	saved := opt
	t.Cleanup(func() { opt = saved })
	opt.json = true
	file := t.TempDir() + "/comment.md"
	if err := os.WriteFile(file, []byte("\nFrom a file.\n\n@name stays text.\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		args []string
		file string
		want string
	}{
		{[]string{"tasks/t-1"}, "", "The draft.\n\nSecond paragraph."},
		{[]string{"tasks/t-1", "Short", "text."}, "", "Short text."},
		{[]string{"tasks/t-1"}, file, "From a file.\n\n@name stays text."},
	} {
		sent = atomic.Value{}
		opt.bodyFile, opt.preview = c.file, true
		if err := write("comment", c.args); err != nil || sent.Load() != nil {
			t.Fatal("a preview posts nothing", err)
		}
		opt.preview = false
		if err := write("comment", c.args); err != nil {
			t.Fatal(err)
		}
		req, _ := sent.Load().(obj)
		action, _ := req["action"].(obj)
		target, _ := action["target"].(obj)
		if action["kind"] != "comment" || action["url"] != pull || action["instructions"] != c.want || target["issueId"] != "t-1" || len(action) != 4 {
			t.Fatal(req)
		}
	}
	// Nothing is posted for two texts, a file that does not exist, or a task
	// with no draft.
	sent = atomic.Value{}
	opt.bodyFile = file
	if err := write("comment", []string{"tasks/t-1", "and text"}); err == nil {
		t.Fatal("accepted a text and a file")
	}
	opt.bodyFile = file + ".none"
	if err := write("comment", []string{"tasks/t-1"}); err == nil {
		t.Fatal("accepted a file that does not exist")
	}
	opt.bodyFile = ""
	if err := write("comment", []string{"tasks/t-2"}); err == nil {
		t.Fatal("accepted a task with no draft")
	}
	if sent.Load() != nil {
		t.Fatal("posted")
	}
}

func TestReplyStaysOnTheSelectedCard(t *testing.T) {
	m := reviewInbox(t)
	i := m.s.Issues[0]
	choice, err := followChoice(i, "Why does that matter?", "reply")
	if err != nil || choice.Action["kind"] != "follow-up" || choice.Action["replyOnly"] != true || choice.Action["target"] != i.Target || len(choice.Action) != 4 || choice.confirm != "" {
		t.Fatalf("unexpected reply command %+v %v", choice, err)
	}
	m.detail = detail{Issue: i, Result: "Original finding", Discussion: []obj{{"question": "Why does that matter?", "answer": "We may lose edits."}}}
	for _, s := range []string{m.detail.text(), strings.Join(m.issueBody(i, 100), "\n")} {
		for _, want := range []string{"Why does that matter?", "We may lose edits.", "Original finding"} {
			if !strings.Contains(s, want) {
				t.Fatalf("missing %q in %s", want, s)
			}
		}
	}
	i.Target.Version = "different"
	if strings.Contains(strings.Join(m.issueBody(i, 100), "\n"), "We may lose edits.") {
		t.Fatal("showed reply on a different revision")
	}
}
