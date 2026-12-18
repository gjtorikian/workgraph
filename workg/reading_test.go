package main

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
	"github.com/gjtorikian/workgraph/workg/client"
)

func decisionReader(t *testing.T, question string) *model {
	t.Helper()
	m := phone(t)
	i := m.s.Issues[0]
	i.Title = "Get https://github.com/example/demo/pull/17 green"
	i.Attention.Summary = question
	i.Current = obj{"role": "implementer", "state": "interrupted", "summary": "Needs your decision: " + question[:min(55, len(question))]}
	m.s.Issues = []client.Issue{i}
	m.s.Notices = nil
	m.selected = i.Target.Ref()
	m.detail = detail{Issue: i, Description: strings.ToLower(i.Title), Executions: []obj{{"runId": "r"}}}
	return m
}

func TestReadDecisionOnceWithActions(t *testing.T) {
	m := decisionReader(t, "Which grouping should we use? The following tags are missing.\n\n**Choose one**.")
	m.w, m.h = 150, 46
	check := func(keys ...string) {
		t.Helper()
		screen := ansi.Strip(m.View())
		if strings.Count(screen, "Which grouping") != 1 || strings.Contains(screen, "Needs your decision:") || strings.Contains(screen, "Request") {
			t.Fatalf("repeated or hidden information\n%s", screen)
		}
		for _, key := range keys {
			if !strings.Contains(screen, key) {
				t.Fatalf("missing %q\n%s", key, screen)
			}
		}
	}
	check("a Answer", "↵ Focus")
	press(m, "enter")
	check("Tab › Answer this question", "↵ Inspect run", "Esc back")
	m.detail.Executions = nil
	if strings.Contains(m.View(), "↵ runs") || strings.Contains(m.View(), "Inspect run") {
		t.Fatal("offered inspection without a run")
	}
	m.s.Issues[0].Current["summary"] = "Different diagnostic"
	check("Different diagnostic")
}

func TestReadToEndAndReturnFromRun(t *testing.T) {
	m := decisionReader(t, strings.Repeat("Some **important** context for this question.\n\n", 25)+"Final instruction")
	press(m, "enter")
	first := ansi.Strip(m.View())
	if !strings.Contains(first, "1–13/") || strings.Contains(first, "Final instruction") {
		t.Fatal(first)
	}
	press(m, "pgdown")
	if m.scroll != 12 {
		t.Fatalf("expected one line of overlap, got offset %d", m.scroll)
	}
	press(m, "pgup")
	if m.scroll != 0 {
		t.Fatal(m.scroll)
	}
	press(m, "end")
	end := m.scroll
	if end == 0 || !strings.Contains(m.View(), "Final instruction") {
		t.Fatal(m.View())
	}
	for n := 0; n < 30; n++ {
		press(m, "down")
	}
	press(m, "up")
	if m.scroll != end-1 {
		t.Fatalf("overscrolled, got %d, end was %d", m.scroll, end)
	}
	press(m, "enter")
	if m.section != "attempts" {
		t.Fatal(m.section)
	}
	press(m, "esc")
	if m.section != "issue" || m.scroll != end-1 {
		t.Fatalf("lost position on back: %s %d", m.section, m.scroll)
	}
	press(m, "home")
	if ansi.Strip(m.View()) != first {
		t.Fatal(m.View())
	}
	press(m, "tab")
	for _, key := range []string{"j", "k", " ", "g", "G"} {
		press(m, key)
	}
	if m.draft != "jk gG" || !strings.Contains(m.View(), "↵ Send") {
		t.Fatal(m.draft, m.View())
	}
	fits(t, *m)
	press(m, "esc")
	if m.section != "issue" || m.draft != "" {
		t.Fatal(m.section, m.draft)
	}
	press(m, "esc")
	press(m, "a")
	if m.editing != "answer" {
		t.Fatal(m.View())
	}
	press(m, "pgdown")
	press(m, "esc")
	if m.section != "inbox" || m.scroll != 0 {
		t.Fatal(m.section, m.scroll)
	}
}

func TestReadImplementationReportOnPhone(t *testing.T) {
	m := decisionReader(t, "Local result ready.")
	i := &m.s.Issues[0]
	i.Attention.Kind, i.Attention.Decision = "verified", ""
	i.Actions = []string{"follow-up", "deliver"}
	body := "**Changes**\n\n" + strings.Repeat("- Updated a file with new logic.\n", 30) + "\n**Checks run**\n\nAll passed.\n\n**Risks**\n\nNone known.\n\n**Next step**\n\nInspect the diff."
	preview := body[:500] + "…"
	i.Current = obj{"traceId": "trace", "runId": "run", "executionId": "exec", "role": "implementer", "state": "succeeded", "summary": "Implementation worker finished: success — " + preview}
	m.detail = detail{Issue: *i, Result: body, ResultTraceID: "trace", Executions: []obj{i.Current}, Timeline: []obj{{"runId": "run", "executionId": "exec", "summary": "run-completed " + preview}}}
	press(m, "enter")
	if first := ansi.Strip(m.View()); !strings.Contains(first, "Implementation report") || !strings.Contains(first, "Space page · G end") {
		t.Fatal(first)
	}
	fits(t, *m)
	press(m, " ")
	if m.scroll == 0 {
		t.Fatal("Space did not advance")
	}
	press(m, "G")
	if !strings.Contains(ansi.Strip(m.View()), "Inspect the diff.") {
		t.Fatal(m.View())
	}
	all := ansi.Strip(strings.Join(m.contextLines(*i, m.w), "\n"))
	for _, text := range []string{all, m.detail.text()} {
		if strings.Count(text, "Updated a file") != 30 || !strings.Contains(text, "Next step") || strings.Contains(text, "…") {
			t.Fatal(text)
		}
	}
	press(m, "g")
	if m.scroll != 0 {
		t.Fatal(m.scroll)
	}
	press(m, "enter")
	press(m, "enter")
	m.history = []obj{{"kind": "lifecycle", "summary": i.Current["summary"], "seq": 1}}
	press(m, "enter")
	press(m, "G")
	if m.section != "tool" || !strings.Contains(ansi.Strip(m.View()), "Inspect the diff.") {
		t.Fatal(m.View())
	}
	fits(t, *m)
	m.history[0] = obj{"seq": 1, "kind": "message", "summary": body + "extra data", "truncated": true}
	if end := ansi.Strip(m.View()); strings.Contains(end, "extra data") || !strings.Contains(end, "Inspect the diff.") {
		t.Fatal(end)
	}
	m.detail.Executions = []obj{{"traceId": "older"}}
	m.history[0] = obj{"seq": 1, "kind": "lifecycle", "summary": i.Current["summary"]}
	press(m, "g")
	if old := ansi.Strip(m.View()); !strings.Contains(old, "Activity preview") || strings.Contains(old, "Implementation report") {
		t.Fatal(old)
	}
	m.detail.Result = ""
	if s := strings.Join(m.contextLines(*i, 80), "\n"); !strings.Contains(s, "full report unavailable") {
		t.Fatal(s)
	}
}

func TestFailedCheckOutputStaysLiteralAboveWorkerReport(t *testing.T) {
	m := decisionReader(t, "Verification failed")
	i := &m.s.Issues[0]
	i.Attention.Kind = "escalated"
	m.detail.Result = "Worker completed"
	m.detail.FailedCheckOutput = "build\n**Missing SDK**"
	for _, s := range []string{ansi.Strip(strings.Join(m.contextLines(*i, 38), "\n")), m.detail.text()} {
		if !strings.Contains(s, "**Missing SDK**") || strings.Index(s, "Missing SDK") > strings.Index(s, "Worker completed") {
			t.Fatal(s)
		}
	}
	fits(t, *m)
}

func TestShowFailureForCurrentEscalatedRunOnly(t *testing.T) {
	m := decisionReader(t, "Escalated")
	i := &m.s.Issues[0]
	i.Attention.Kind = "escalated"
	i.Current = obj{"runId": "r", "summary": "Operation failed"}
	m.detail.Timeline = []obj{
		{"runId": "r", "kind": "lease", "summary": "escalated implementer execution failed: Subagent timed out after 1800000ms."},
		{"runId": "other", "kind": "lease", "summary": "escalated earlier attempt"},
	}
	text := ansi.Strip(strings.Join(m.contextLines(*i, 110), "\n"))
	if !strings.Contains(text, "Why it stopped") || !strings.Contains(text, "timed out after 30 minutes.") || strings.Contains(text, "earlier attempt") {
		t.Fatal(text)
	}
	i.Current["runId"] = "new"
	if why := escalationReason(*i, m.detail); why != "" {
		t.Fatal(why)
	}
	i.Current["runId"] = "r"
	i.Attention.Kind = "decision"
	if why := escalationReason(*i, m.detail); why != "" {
		t.Fatal(why)
	}
}
