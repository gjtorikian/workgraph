package main

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
	"github.com/gjtorikian/workgraph/workg/client"
)

func TestDemoAndIdentity(t *testing.T) {
	s := demo()
	if _, err := s.Resolve("api-42"); err == nil || !strings.Contains(err.Error(), "docs/api-42") {
		t.Fatal("Ambiguous ID accepted", err)
	}
	if _, err := s.Resolve("api/api-42"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Resolve("api/api"); err == nil {
		t.Fatal("Prefix matched")
	}
	if strings.Contains(inbox(s), "Old merged") {
		t.Fatal("Merged escalation surfaced")
	}
	var contract client.Snapshot
	if err := json.Unmarshal(sample, &contract); err != nil {
		t.Fatal(err)
	}
	if len(contract.Issues) != 3 || len(contract.Notices) != 1 || contract.Issues[0].Attention.Decision != "d17" {
		t.Fatal("Contract drift")
	}
}

func TestMergedHistoryStaysOutOfInboxAndActivity(t *testing.T) {
	s := demo()
	s.Issues = s.Issues[len(s.Issues)-1:]
	s.Notices = nil
	s.Issues[0].Current = obj{"state": "unknown"}
	m := model{s: s}
	if len(m.rows()) != 0 || len(badges(s, false)) != 0 {
		t.Fatal("old run resurfaced in live work")
	}
	m.archive, m.query = true, "merged"
	m.s.Issues[0].Title = "Old review"
	if rows := m.rows(); len(rows) != 1 || rows[0].Label() != "merged" || rows[0].Current["state"] != "unknown" {
		t.Fatal("archive must show the merge while preserving attempt history", rows)
	}
}
func TestReviewPrecedesImportedBody(t *testing.T) {
	d := detail{Issue: demo().Issues[0], Review: "Check the migration", Description: strings.Repeat("Long PR body ", 100)}
	output := d.text()
	if !strings.Contains(output, d.Review) || strings.Index(output, d.Review) > strings.Index(output, "Long PR body") {
		t.Fatal("review buried below the PR description")
	}
}
func TestMobileJourney(t *testing.T) {
	m := model{section: "inbox", w: 38, h: 18, s: demo()}
	m.s.Issues[0].Title = strings.Repeat("こんにちは", 20)
	m.selectFirst()
	frame := func() {
		lines := strings.Split(m.View(), "\n")
		if len(lines) != m.h {
			t.Fatalf("height %d in %s", len(lines), m.section)
		}
		for _, l := range lines {
			if ansi.StringWidth(l) > m.w {
				t.Fatalf("%q overflows %d", l, m.w)
			}
		}
	}
	update := func(msg tea.Msg) {
		next, cmd := m.Update(msg)
		m = next.(model)
		if cmd != nil {
			next, _ = m.Update(cmd())
			m = next.(model)
		}
		frame()
	}
	key := func(k tea.KeyType) { update(tea.KeyMsg{Type: k}) }
	typeText := func(s string) { update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(s)}) }
	frame()
	for _, dest := range []string{"issue", "attempts", "events"} {
		key(tea.KeyEnter)
		if m.section != dest {
			t.Fatal(m.section)
		}
	}
	key(tea.KeyUp)
	key(tea.KeyEnter)
	if m.section != "tool" || !strings.Contains(m.View(), "failed") {
		t.Fatal(m.View())
	}
	update(tea.WindowSizeMsg{Width: 100, Height: 30})
	if !strings.Contains(m.View(), "│") {
		t.Fatal("expected split view")
	}
	typeText("a")
	typeText(strings.Repeat("yes ", 160))
	update(tea.WindowSizeMsg{Width: 38, Height: 18})
	if len(m.draft) != 640 || m.bound.Target.Ref() != "api/api-42" {
		t.Fatal("draft lost")
	}
	changed := demo()
	changed.Issues[0].Target.Version = "v18"
	update(refresh{s: changed})
	key(tea.KeyEnter)
	if m.section != "compose" || !strings.Contains(m.notice, "changed") {
		t.Fatal("stale answer submitted")
	}
	key(tea.KeyEsc)
	key(tea.KeyEsc)
	key(tea.KeyEsc)
	key(tea.KeyEsc)
	key(tea.KeyEsc)
	if m.selected != "api/api-42" || m.section != "inbox" {
		t.Fatal("lost selection")
	}
	typeText("a")
	typeText("Keep v1")
	key(tea.KeyEnter)
	if m.s.Issues[0].Attention != nil {
		t.Fatal("Demo answer did not take effect")
	}
}
func TestActivityAndSafety(t *testing.T) {
	s := demo()
	s.Notices = nil
	for n := 0; n < 100; n++ {
		i := s.Issues[0]
		i.Target.IssueID = fmt.Sprintf("x%d\x1b]7501;forged\x07", n)
		s.Issues = append(s.Issues, i)
	}
	b := badges(s, false)
	if len(b) != 64 || changes(b, b) != "" {
		t.Fatal("cap or deduplication failed")
	}
	for id, osc := range b {
		if len(id) != 30 || strings.Contains(osc, "forged") || strings.Contains(osc, "Keep v1") || strings.Count(osc, "7501") != 1 {
			t.Fatal("unsafe badge", id)
		}
	}
	if strings.Count(changes(b, nil), "state=clear") != 64 {
		t.Fatal("missing clears")
	}
	if safe("ok\x1b[31m\u202e") != "ok " {
		t.Fatal("terminal injection")
	}
}
func TestIncludeOwnership(t *testing.T) {
	for _, before := range []string{"", "-- custom", "-- custom\n"} {
		block := begin + "\n-- bundle\n" + end
		applied, _ := include(before, block)
		twice, _ := include(applied, block)
		after, _ := include(twice, "")
		if applied != twice || after != before {
			t.Fatal("config drift")
		}
	}
	if _, e := include(begin, ""); e == nil {
		t.Fatal("broken include overwritten")
	}
	// The CLI embeds the extension from the rex directory. The digest of that
	// source names the installed file.
	if !strings.Contains(lua, "rex.action") || bundlePath("/x/init.lua") != "/x/workgraph-"+digest(lua)[:12]+".lua" {
		t.Fatal("bundle")
	}
}

func TestRecoveryExit(t *testing.T) {
	for _, state := range []string{"unknown", "partial"} {
		if receiptStatus(state) != receiptExit(6) {
			t.Fatal("Uncertain receipt reported success", state)
		}
	}
	if receiptStatus("applied") != nil || receiptStatus("pending") != nil || receiptStatus("rejected") != receiptExit(1) {
		t.Fatal("Bad receipt status")
	}
}

func TestRefreshTimeoutPreservesTaskAndDraft(t *testing.T) {
	m := phone(t)
	m.detail = detail{Issue: m.s.Issues[0]} // already previewing this version
	m.retry = make(chan struct{}, 1)
	selected := m.selected
	asOf, err := time.Parse(time.RFC3339, m.s.AsOf)
	if err != nil {
		t.Fatal(err)
	}
	update := func(msg refresh) {
		next, cmd := m.Update(msg)
		if cmd != nil {
			t.Fatal("unexpected command")
		}
		*m = next.(model)
	}
	update(refresh{err: context.DeadlineExceeded})
	v := ansi.Strip(m.View())
	if !m.offline || !strings.Contains(v, "Refresh timed out") || !strings.Contains(v, "Last update "+asOf.Local().Format("15:04:05")) || strings.Contains(v, "OFFLINE") || m.selected != selected {
		t.Fatal(v)
	}
	fits(t, *m)
	update(refresh{err: fmt.Errorf("refused")})
	if m.timedOut || !strings.Contains(m.View(), "OFFLINE") {
		t.Fatal(m.View())
	}
	update(refresh{s: m.s})
	press(m, "a")
	press(m, "Keep this draft")
	update(refresh{err: context.DeadlineExceeded})
	if cmd := press(m, "enter"); cmd != nil || m.busy || m.draft != "Keep this draft" || len(m.retry) != 1 {
		t.Fatal(m.View())
	}
	update(refresh{s: m.s})
	if m.offline || m.timedOut || m.draft != "Keep this draft" || m.busy || m.selected != selected {
		t.Fatal(m.View())
	}
}

func TestReconnectWithPhoneMenuOpen(t *testing.T) {
	m := model{s: demo(), w: 38, h: 18, section: "inbox", retry: make(chan struct{}, 1)}
	m.selectFirst()
	m.detail = detail{Issue: m.s.Issues[0]} // unchanged on reconnect
	update := func(msg tea.Msg) {
		next, cmd := m.Update(msg)
		if cmd != nil {
			t.Fatal("unexpected command queued", msg)
		}
		m = next.(model)
	}
	key := func(k string) { update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(k)}) }
	key("?")
	update(refresh{err: fmt.Errorf("unreachable")})
	if m.section != "inbox" || !strings.Contains(m.View(), "retrying") {
		t.Fatal(m.View())
	}
	key("?")
	if len(m.actions) == 0 || m.actions[0] != "retry connection" {
		t.Fatal(m.actions)
	}
	update(tea.KeyMsg{Type: tea.KeyEnter})
	if len(m.retry) != 1 || !m.refreshing {
		t.Fatal("retry not requested")
	}
	<-m.retry
	update(refresh{s: demo()})
	if m.offline || m.refreshing || m.section != "inbox" || m.notice != "" || m.selected != "api/api-42" {
		t.Fatal(m.View())
	}
	key("a")
	key("r")
	if m.draft != "r" || len(m.retry) > 0 {
		t.Fatal("retry consumed draft")
	}
	update(refresh{err: fmt.Errorf("connection dropped")})
	update(tea.KeyMsg{Type: tea.KeyEnter})
	if m.busy || len(m.retry) != 1 || m.draft != "r" {
		t.Fatal(m.View())
	}
	<-m.retry
	update(refresh{s: demo()})
	if m.section != "compose" || m.draft != "r" || !strings.Contains(m.View(), "review your draft") {
		t.Fatal(m.View())
	}
	update(refresh{err: fmt.Errorf("connection dropped")})
	changed := demo()
	changed.Issues[0].Target.Version = "new"
	update(refresh{s: changed})
	update(tea.KeyMsg{Type: tea.KeyEnter})
	if m.busy || !strings.Contains(m.notice, "changed") {
		t.Fatal(m.View())
	}
}

func TestEmptyInboxDoesNotAskForRefresh(t *testing.T) {
	m := model{s: client.Snapshot{}, w: 38, h: 18, section: "inbox"}
	m.action("answer")
	if !strings.Contains(m.notice, "Select an issue") {
		t.Fatal(m.notice)
	}
	next, _ := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("?")})
	if next.(model).actions[0] == "inspect" {
		t.Fatal("offered inspection without a selection")
	}
}
