package main

import (
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
	"github.com/gjtorikian/workg/client"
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
