package main

import (
	"slices"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
	"github.com/gjtorikian/workgraph/workg/client"
)

const (
	prURL       = "https://github.com/example/demo/pull/235"
	originalURL = "https://github.com/example/demo/pull/234#discussion_r123456"
)

func linkedTask(t *testing.T) *model {
	t.Helper()
	m := phone(t)
	i := client.Issue{Target: client.Target{ProjectID: "demo", IssueID: "demo-123", Version: "v1"},
		Title: "Fix this " + originalURL, PR: &client.PR{URL: prURL, State: "OPEN", Checks: "passing"},
		Attention: &client.Attention{Kind: "delivered", Summary: "Ready for review."}}
	m.s.Issues = []client.Issue{i}
	m.selected = i.Target.Ref()
	m.detail = detail{Issue: i, Description: i.Title, Result: "Filter connections before paging."}
	return m
}

func TestLinkedTaskShowsDestinationAndSource(t *testing.T) {
	m := linkedTask(t)
	if got := ansi.Strip(strings.Join(m.abovePreview(38, 13), "\n")); !strings.Contains(got, "Fix this example/demo#234") || strings.Contains(got, "https://") || strings.Contains(got, "discussion_r") {
		t.Fatal(got)
	}
	m.w, m.h = 154, 32
	screen := ansi.Strip(m.View())
	for _, want := range []string{prURL, originalURL} {
		if strings.Count(screen, want) != 1 {
			t.Fatal(screen)
		}
	}
	if strings.Index(screen, prURL) > strings.Index(screen, originalURL) || strings.Index(screen, originalURL) > strings.Index(screen, "checks passing") {
		t.Fatal(screen)
	}
	m.w, m.h = 38, 18
	press(m, "enter")
	fits(t, *m)
	t.Log("\n" + ansi.Strip(m.View()))
	for _, w := range []int{18, 24, 32, 38, 52, 80, 132} {
		lines := m.contextLines(m.s.Issues[0], w)
		for _, line := range lines {
			if strings.Count(line, "\x1b]8;") > 0 && (strings.Count(line, "\x1b]8;") != 2 || !strings.HasSuffix(line, ansi.ResetHyperlink())) {
				t.Fatalf("%d columns, link leaked off the row %q", w, line)
			}
		}
		display := strings.Join(lines, "\n")
		content := strings.Join(strings.Fields(ansi.Strip(display)), "")
		for _, want := range []string{prURL, originalURL} {
			if !strings.Contains(display, ansi.SetHyperlink(want)) || strings.Count(content, want) != 1 {
				t.Fatalf("width %d\n%s", w, ansi.Strip(display))
			}
		}
	}
}

func TestOnlyTaskAndRequestLinks(t *testing.T) {
	m := linkedTask(t)
	i := m.s.Issues[0]
	i.Title = "Review " + prURL
	d := detail{Issue: i, Description: i.Title, Review: "[elsewhere](https://out.example/)", Result: "https://another.example/"}
	if got := taskLinks(i, d); !slices.Equal(got, []taskLink{{"PR", prURL}}) {
		t.Fatal(got)
	}
	i.Title = "Triage"
	slack := "https://example.slack.com/archives/C0123/p1234567890123456?thread_ts=123.456&cid=C0123"
	d.Description = "Imported from " + slack + "\n\nMessage: " + originalURL
	if got := taskLinks(i, d); !slices.Equal(got, []taskLink{{"PR", prURL}, {"Source", slack}}) {
		t.Fatal(got)
	}
	d.Issue.Target.Version = "stale"
	if got := taskLinks(i, d); len(got) != 1 || got[0].URL != prURL {
		t.Fatal(got)
	}
	i.PR = nil
	if got := taskLinks(i, d); len(got) != 0 {
		t.Fatal(got)
	}
	for _, text := range []string{"See [thread](" + originalURL + ").", "See <" + originalURL + "|thread>", originalURL + ","} {
		i.Title = text
		if got := taskLinks(i, d); !slices.Equal(got, []taskLink{{"Source", originalURL}}) {
			t.Fatal(got)
		}
	}
	for _, bad := range []string{"file:///tmp/private", "javascript:alert(1)", "https://u:secret@example.org/path", "https://", "https://bad.org/\x1b]52;c;xxx\a", "https://ex.org/\u202eabc", "https://e.org\\unsafe", "https://e.org/" + strings.Repeat("x", 2050)} {
		i.PR = &client.PR{URL: bad}
		i.Title = bad
		if got := taskLinks(i, d); len(got) != 0 {
			t.Fatal("unsafe link", got)
		}
	}
}

func TestPRLinkInReviewAndShow(t *testing.T) {
	m := linkedTask(t)
	i := m.s.Issues[0]
	m.review = true
	m.section = "issue"
	m.detail.Review = strings.Repeat("Review findings\n\n", 23) + "Last finding"
	if view := m.View(); !strings.Contains(view, ansi.SetHyperlink(prURL)) {
		t.Fatal(view)
	}
	for range 12 {
		m.reviewKey(tea.KeyMsg{Type: tea.KeyPgDown})
	}
	if screen := ansi.Strip(m.View()); !strings.Contains(screen, "Last finding") {
		t.Fatal(screen)
	}
	for _, kind := range []*client.Task{nil, {Mode: "inspect"}} {
		m.detail.Issue.Task = kind
		text := m.detail.text()
		if !strings.Contains(text, i.PR.URL) || strings.Index(text, i.PR.URL) > strings.Index(text, m.detail.Result) || strings.Contains(text, "\x1b") {
			t.Fatal("missing plain PR URL")
		}
	}
}

func TestSourceInPastedTitle(t *testing.T) {
	m := linkedTask(t)
	i := m.s.Issues[0]
	i.Title = "Read https://docs.example.com/intro"
	i.PR = nil
	m.detail = detail{Issue: i, Description: i.Title}
	got := ansi.Strip(strings.Join(m.contextLines(i, 90), "\n"))
	if !strings.HasPrefix(got, "Read docs.example.com") || strings.Count(got, "https://docs.example.com/intro") != 1 {
		t.Fatal(got)
	}
	i.PR = &client.PR{URL: prURL, Comments: 1, Reviews: 2, State: "OPEN"}
	if facts := prFacts(i.PR); !strings.Contains(facts, "1 comment · 2 reviews") {
		t.Fatal(facts)
	}
	i.Title = "Review " + prURL + "/"
	if links := taskLinks(i, detail{}); len(links) != 1 {
		t.Fatal(links)
	}
}

func TestMergedLinkHasNoPendingReviewOrMergePrompt(t *testing.T) {
	m := linkedTask(t)
	i := m.s.Issues[0]
	i.PR.ReviewDecision, i.PR.MergeState = "REVIEW_REQUIRED", "BLOCKED"
	for _, state := range []string{"OPEN", "MERGED", "CLOSED"} {
		i.PR.State = state
		screen := ansi.Strip(strings.Join(m.contextLines(i, 100), "\n"))
		for _, prompt := range []string{"review required", "merge blocked"} {
			if strings.Contains(screen, prompt) != (state == "OPEN") || !strings.Contains(screen, prURL) || !strings.Contains(screen, "checks passing") {
				t.Fatal(screen)
			}
		}
	}
}
