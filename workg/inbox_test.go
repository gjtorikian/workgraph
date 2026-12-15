package main

import (
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
	"github.com/gjtorikian/workg/client"
	"slices"
	"strings"
	"testing"
)

func phone(t *testing.T) *model {
	t.Helper()
	old := cli
	t.Cleanup(func() { cli = old })
	cli = &client.Client{Meta: client.Meta{HostID: "host-a", Commands: []string{"run", "answer", "review-again", "follow-up"}, Capabilities: []string{"brief"}}}
	s := demo()
	s.Demo = false
	m := &model{section: "inbox", s: s, w: 38, h: 18}
	m.selectFirst()
	return m
}
func press(m *model, key string) tea.Cmd {
	var msg tea.Msg
	switch key {
	case "tab":
		msg = tea.KeyMsg{Type: tea.KeyTab}
	case "esc":
		msg = tea.KeyMsg{Type: tea.KeyEsc}
	case "left":
		msg = tea.KeyMsg{Type: tea.KeyLeft}
	case "enter":
		msg = tea.KeyMsg{Type: tea.KeyEnter}
	default:
		msg = tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(key)}
	}
	n, cmd := m.Update(msg)
	*m = n.(model)
	return cmd
}
func fits(t *testing.T, m model) {
	t.Helper()
	for _, w := range []int{24, 32, 38, 55, 100, 135} {
		for _, h := range []int{10, 18, 30} {
			m.w = w
			m.h = h
			lines := strings.Split(m.View(), "\n")
			if len(lines) != h {
				t.Fatalf("%dx%d %s height %d", w, h, m.section, len(lines))
			}
			for _, l := range lines {
				if ansi.StringWidth(l) > w {
					t.Fatalf("%dx%d %s overflows %q", w, h, m.section, l)
				}
			}
		}
	}
}
func TestInboxContextAtPhoneWidth(t *testing.T) {
	m := phone(t)
	view := m.View()
	if !strings.Contains(view, "Needs you") || !strings.Contains(view, "Working") || !strings.Contains(view, "What would you like to do?") || strings.Contains(view, "Old merged") {
		t.Fatal(view)
	}
	t.Log("\n" + view)
	fits(t, *m)
	press(m, "?")
	if !slices.Equal(m.actions, []string{"inspect", "answer", "supervisor", "more"}) {
		t.Fatal(m.actions)
	}
	press(m, "esc")
	press(m, "enter")
	if !strings.Contains(m.View(), "Answer this question") {
		t.Fatal(m.View())
	}
	press(m, "tab")
	press(m, "👋é")
	press(m, "left")
	press(m, "hello")
	if !strings.Contains(m.View(), "Keep v1") || m.draft != "👋helloé" {
		t.Fatalf("%s\n%s", m.draft, m.View())
	}
	fits(t, *m)
	press(m, "esc")
	press(m, "esc")
	press(m, "j")
	press(m, "enter")
	m.detail = detail{Issue: m.s.Issues[1], Review: "Check the v1 example."}
	if !strings.Contains(m.View(), "Ask Pi about this review") {
		t.Fatal(m.View())
	}
	press(m, "tab")
	press(m, "Look at the old API too")
	if !m.feedback || m.editing != "review-again" || !strings.Contains(m.View(), "Check the v1 example.") {
		t.Fatal(m.View())
	}
	t.Log("\n" + m.View())
	fits(t, *m)
	m.s.Issues[1].Target.Version = "new-head"
	if press(m, "enter") != nil || !strings.Contains(m.notice, "changed") {
		t.Fatal(m.View())
	}
}
func TestPasteAndStaleSelection(t *testing.T) {
	m := phone(t)
	n, _ := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Paste: true, Runes: []rune("https://github.com/example/docs/pull/1")})
	*m = n.(model)
	if m.section != "compose" || m.editing != "run" || !strings.HasPrefix(m.draft, "https://") {
		t.Fatal(m.View())
	}
	press(m, "esc")
	m.s.Issues[0].State = "done"
	m.s.Issues[0].Attention = nil
	n, _ = m.Update(refresh{s: m.s})
	*m = n.(model)
	if m.selected != "docs/pr-81" {
		t.Fatal("selected hidden row", m.selected)
	}
	press(m, "?")
	if slices.Contains(m.actions, "delete") || !slices.Contains(m.actions, "suggest") || !strings.Contains(m.View(), "Start local edits") {
		t.Fatal(m.View())
	}
	m.choice = slices.Index(m.actions, "more")
	press(m, "enter")
	if !slices.Contains(m.actions, "stats") {
		t.Fatal(m.actions)
	}
	press(m, "esc")
	if m.section != "palette" || m.moreOptions {
		t.Fatal(m.View())
	}
}
func TestReportOnPhone(t *testing.T) {
	m := phone(t)
	m.s.Issues = nil
	if !strings.Contains(m.View(), "↵ new task") || strings.Contains(m.View(), "↵ open") {
		t.Fatal(m.View())
	}
	if press(m, "b") == nil {
		t.Fatal("brief unavailable in empty inbox")
	}
	r := report{Kind: "brief", Host: "host-a"}
	b := briefData{Cursor: readCursor{Through: 7}, Needs: []briefItem{{ProjectID: "api", IssueID: "api-42", Project: "api", Title: "Fix this", Summary: "What now?"}}}
	r.brief(b, 0)
	n, _ := m.Update(reported{r, nil})
	*m = n.(model)
	fits(t, *m)
	if !strings.Contains(m.View(), "mark read") || !strings.Contains(m.View(), "What now?") || strings.Contains(m.View(), "↵ open") {
		t.Fatal(m.View())
	}
	m.s = demo()
	m.s.Demo = false
	_, refs := m.reportLines(m.w)
	m.scroll = slices.Index(refs, "api/api-42")
	if !strings.Contains(m.View(), "↵ open") {
		t.Fatal(m.View())
	}
	if press(m, "enter") == nil || m.section != "issue" || m.selected != "api/api-42" {
		t.Fatal(m.View())
	}
	press(m, "esc")
	if m.section != "report" || press(m, "m") == nil {
		t.Fatal(m.View())
	}
	n, _ = m.Update(marked{})
	*m = n.(model)
	if m.report.Cursor != nil {
		t.Fatal("cursor left after acknowledgment")
	}
}
func TestQualityAndCostCoverage(t *testing.T) {
	var r report
	var s statsData
	s.Totals.Workflows = 3
	s.Totals.Reviewed = 2
	s.Totals.FirstPass = 1
	r.stats(s)
	if !strings.Contains(r.text(), "First review passed · 1/2") || strings.Contains(r.text(), "$0.00") || !strings.Contains(r.text(), "Cost per merged change · unavailable") {
		t.Fatal(r.text())
	}
	if !strings.Contains(prFacts(&client.PR{State: "OPEN", Changed: true, Checks: "failing", ChecksFailed: 2, MergeState: "DIRTY"}), "new commits · review again") {
		t.Fatal("missing PR change")
	}
}
func TestQuittingPagerIsNotAcknowledgement(t *testing.T) {
	p := pager{text: "line\nline\nline"}
	p.resize(23, 3)
	quit, _ := p.Update(tea.KeyMsg{Type: tea.KeyEsc})
	if quit.(pager).complete {
		t.Fatal("canceled page marked read")
	}
	next, _ := p.Update(tea.KeyMsg{Type: tea.KeyEnter})
	last, _ := next.(pager).Update(tea.KeyMsg{Type: tea.KeyEnter})
	if !last.(pager).complete {
		t.Fatal("last page not marked complete")
	}
}
