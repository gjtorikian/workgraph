package main

import (
	"context"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
	"github.com/gjtorikian/workgraph/workg/client"
)

func TestFeedbackInReviewSession(t *testing.T) {
	i := client.Issue{Target: client.Target{ProjectID: "p", IssueID: "item", Version: "v1"}, PR: &client.PR{URL: "https://github.com/example/project/pull/12", Head: "rev"}, Attention: &client.Attention{Kind: "review-ready"}, Actions: []string{"review", "review-again"}}
	m := model{section: "issue", review: true, selected: i.Target.Ref(), s: client.Snapshot{Issues: []client.Issue{i}}, detail: detail{Issue: i, Review: strings.Repeat("Findings and evidence\n", 40), Executions: []obj{{"state": "succeeded"}}}}
	update := func(msg tea.Msg) tea.Cmd {
		next, cmd := m.Update(msg)
		m = next.(model)
		return cmd
	}
	key := func(k tea.KeyType) tea.Cmd { return update(tea.KeyMsg{Type: k}) }
	typeText := func(s string) {
		for _, r := range s {
			update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{r}})
		}
	}
	for _, size := range []tea.WindowSizeMsg{{Width: 37, Height: 16}, {Width: 125, Height: 36}} {
		update(size)
		frame := m.View()
		if !strings.Contains(frame, "Ask Pi") || !strings.Contains(frame, "Findings") || strings.Contains(frame, "supervisor") || strings.Contains(frame, "inbox") {
			t.Fatal(frame)
		}
		for _, line := range strings.Split(frame, "\n") {
			if ansi.StringWidth(line) > size.Width {
				t.Fatal(line)
			}
		}
		if strings.Count(frame, "\n") != size.Height-1 {
			t.Fatal(frame)
		}
	}
	if key(tea.KeyEnter) != nil {
		t.Fatal("blank submission")
	}
	typeText("Handle all the MEDIUM/LOW work")
	if key(tea.KeyEnter) != nil || m.busy || !strings.Contains(m.notice, "Workgraph Inbox") {
		t.Fatal("restricted review session sent an edit request as a question")
	}
	key(tea.KeyEsc)
	typeText("qafjr? → 日本語")
	key(tea.KeyLeft)
	key(tea.KeyBackspace)
	typeText("本")
	key(tea.KeyTab)
	if m.section != "attempts" || !strings.Contains(m.View(), "Review 1") {
		t.Fatal(m.View())
	}
	key(tea.KeyEsc)
	if string(m.editor.text) != "qafjr? → 日本語" || m.section != "issue" {
		t.Fatal(m.View())
	}
	update(refresh{err: client.Fail(5, "disconnected")})
	if key(tea.KeyEnter) != nil || len(m.editor.text) == 0 {
		t.Fatal("offline draft lost or sent")
	}
	update(refresh{err: context.DeadlineExceeded})
	if !strings.Contains(m.reviewView(38, 18), "Refresh timed out · draft kept") || key(tea.KeyEnter) != nil {
		t.Fatal("timed out review should keep the draft and block sending")
	}
	changed := i
	changed.Target.Version = "v2"
	update(refresh{s: client.Snapshot{Issues: []client.Issue{changed}}})
	if key(tea.KeyEnter) != nil || !strings.Contains(m.notice, "changed") {
		t.Fatal("stale draft sent")
	}
	key(tea.KeyEsc)
	typeText("Check optional fields")
	if key(tea.KeyEnter) == nil || !m.busy || key(tea.KeyEnter) != nil {
		t.Fatal("expected one submission")
	}
	update(sent{err: client.Fail(4, "stale")})
	if len(m.editor.text) == 0 || m.busy {
		t.Fatal("failed draft lost")
	}
	update(sent{r: obj{"state": "applied"}})
	if m.section != "issue" || len(m.editor.text) > 0 {
		t.Fatal("sent draft still shown")
	}
}

func TestReviewMergeConfirmation(t *testing.T) {
	head := strings.Repeat("a", 40)
	i := client.Issue{
		Target:    client.Target{ProjectID: "p", IssueID: "item", Version: "v1"},
		PR:        &client.PR{URL: "https://github.com/example/project/pull/12", Head: head, State: "OPEN"},
		Actions:   []string{"review", "review-again", "merge"},
		Attention: &client.Attention{Kind: "review-ready"},
	}
	fresh := func() model {
		return model{w: 37, h: 16, section: "issue", review: true, selected: i.Target.Ref(),
			s: client.Snapshot{Issues: []client.Issue{i}}, detail: detail{Issue: i, Review: "One finding"}}
	}
	m := fresh()
	update := func(msg tea.Msg) tea.Cmd {
		next, cmd := m.Update(msg)
		m = next.(model)
		return cmd
	}
	key := func(k tea.KeyType) tea.Cmd { return update(tea.KeyMsg{Type: k}) }
	text := func(s string) { update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(s)}) }
	if view := m.View(); !strings.Contains(view, "/merge") || !strings.Contains(view, "Ask Pi") {
		t.Fatal(view)
	}
	for _, msg := range []string{"Do not merge", "Is it safe to merge?", "/merge\nyes", "do a squash merge later"} {
		m = fresh()
		text(msg)
		if key(tea.KeyEnter) == nil || m.editor.confirm != nil || !m.busy {
			t.Fatalf("expected feedback for %q", msg)
		}
	}
	open := func(msg string) {
		t.Helper()
		m = fresh()
		text(msg)
		if key(tea.KeyEnter) != nil || m.busy || m.editor.confirm == nil {
			t.Fatal(m.View())
		}
		frame := m.View()
		for _, part := range []string{"Approve & Merge", "example/project", "12", head[:12], "squash-merge", "yes", "Esc"} {
			if !strings.Contains(frame, part) {
				t.Fatal(frame)
			}
		}
		if strings.Count(frame, "\n") >= m.h {
			t.Fatal(frame)
		}
		for _, line := range strings.Split(frame, "\n") {
			if ansi.StringWidth(line) > m.w {
				t.Fatal(frame)
			}
		}
	}
	open("merge")
	if key(tea.KeyEnter) != nil {
		t.Fatal("blank approval")
	}
	text("yes")
	key(tea.KeyEsc)
	if m.editor.confirm != nil || len(m.editor.text) > 0 || key(tea.KeyEnter) != nil {
		t.Fatal(m.View())
	}
	open("/merge")
	text("yes")
	update(refresh{err: client.Fail(5, "offline")})
	if m.editor.confirm != nil || key(tea.KeyEnter) != nil {
		t.Fatal("offline approval")
	}
	open("Approve & Merge")
	text("yes")
	changed := i
	changed.Target.Version = "v2"
	update(refresh{s: client.Snapshot{Issues: []client.Issue{changed}}})
	if m.editor.confirm != nil || key(tea.KeyEnter) != nil {
		t.Fatal("stale approval")
	}
	m = fresh()
	m.s.Issues[0].Actions = []string{"review", "review-again"}
	text("merge")
	if key(tea.KeyEnter) != nil || m.editor.confirm != nil || m.busy || strings.Contains(m.View(), "Approve & Merge") {
		t.Fatal(m.View())
	}
	open("/merge")
	text("yes")
	update(tea.WindowSizeMsg{Width: 26, Height: 7})
	if key(tea.KeyEnter) != nil {
		t.Fatal("confirmed a clipped dialog")
	}
	update(tea.WindowSizeMsg{Width: 37, Height: 16})
	if key(tea.KeyEnter) == nil || !m.busy || key(tea.KeyEnter) != nil {
		t.Fatal(m.View())
	}
	update(sent{err: &client.Failure{Exit: 4, Problem: obj{"message": "Tests still running on GitHub", "receipt": obj{"state": "rejected"}}}})
	if m.editor.confirm != nil || !strings.Contains(m.View(), "Tests still running") || m.busy {
		t.Fatal(m.View())
	}
	text("merge")
	key(tea.KeyEnter)
	text("yes")
	if key(tea.KeyEnter) == nil {
		t.Fatal(m.View())
	}
	update(sent{r: obj{"state": "applied", "results": []any{obj{"outcome": "approved"}, obj{"outcome": "merged"}}}})
	if !strings.Contains(m.View(), "Merged on GitHub") || strings.Contains(m.View(), "/merge") {
		t.Fatal(m.View())
	}
}
