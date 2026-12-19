package main

import (
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
	"github.com/gjtorikian/workgraph/workg/client"
)

func TestPartialMergeShowsTheCauseAndReadsTheHostAgain(t *testing.T) {
	m := plannedTask(t)
	// A merge has no text field. The Inbox sends it from the action menu.
	m.section, m.editing, m.busy = "issue", "", true
	m.retry = make(chan struct{}, 1)
	m.w, m.h = 39, 20
	e := client.Fail(6, "Approved on GitHub. The base branch policy prevented the merge.")
	updated, _ := m.Update(sent{nil, e})
	n := updated.(model)
	view := ansi.Strip(n.View())
	if n.draft != "" || n.editing != "" || n.section != "issue" || n.busy || !strings.Contains(n.notice, "prevented the merge") || len(strings.Split(view, "\n")) != n.h {
		t.Fatal(view)
	}
	if len(n.retry) != 1 {
		t.Fatal("a failed merge must read the host again")
	}
}

func TestReconcileShowsOriginalCauseAndDisambiguates(t *testing.T) {
	first, second := client.UUID(), client.UUID()
	n := obj{"kind": "uncertain-effect", "noticeId": first, "summary": "example/repo#17 · connection lost", "canReconcile": true}
	s := client.Snapshot{Notices: []obj{n, {"kind": "uncertain-effect", "noticeId": client.UUID(), "summary": "Unknown publication"}}}
	if row, err := reconcileSelection(s, ""); err != nil || row["noticeId"] != first {
		t.Fatalf("wrong notice: %v %v", row, err)
	}
	if got := inbox(s); !strings.Contains(got, "workg reconcile "+first) || !strings.Contains(got, "connection lost") || !strings.Contains(got, "workg command ") {
		t.Fatal(got)
	}
	m := model{s: s, section: "inbox", w: 38, h: 18}
	if view := ansi.Strip(m.View()); !strings.Contains(view, "R reconcile") || !strings.Contains(view, "example/repo#17") {
		t.Fatal(view)
	}
	if _, cmd := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'R'}}); cmd == nil {
		t.Fatal("missing shortcut")
	}
	m.s.Notices = append(m.s.Notices, obj{"kind": "uncertain-effect", "noticeId": second, "summary": "example/repo#42 · timed out", "canReconcile": true})
	if _, err := reconcileSelection(m.s, ""); err == nil {
		t.Fatal("ambiguous notice")
	}
	next, cmd := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'R'}})
	palette := next.(model)
	if cmd != nil || palette.section != "palette" || len(palette.actions) != 2 || palette.actions[1] != "reconcile "+second {
		t.Fatalf("did not disambiguate %v", palette.actions)
	}
	palette.s.Notices = nil
	_, cmd = palette.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if cmd != nil {
		t.Fatal("stale selection tried to reconcile")
	}
}
