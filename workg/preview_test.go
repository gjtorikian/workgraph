package main

import (
	"context"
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

func reviewInbox(t *testing.T) *model {
	t.Helper()
	m := phone(t)
	m.w, m.h = 169, 32
	m.s.Issues, m.s.Notices, m.selected = nil, nil, ""
	for _, pair := range [][2]string{{"21", "Document consent"}, {"22", "Explain key rotation"}} {
		number, title := pair[0], pair[1]
		url := "https://github.com/example/docs/pull/" + number
		head := "abcdef123456"
		m.s.Issues = append(m.s.Issues, client.Issue{
			Target: client.Target{ProjectID: "tasks", IssueID: "t-" + number, Version: "v1"},
			Title:  "Review " + url + " · " + title, Status: "open", State: "ready",
			Task:      &client.Task{State: "delivered", Mode: "inspect", Paths: []string{"/source"}, ReviewContext: &client.ReviewContext{Kind: "head", Commit: head}},
			PR:        &client.PR{URL: url, Head: head, State: "OPEN", Checks: "failing", ChecksFailed: 2, ReviewDecision: "REVIEW_REQUIRED", Reviews: 1, Comments: 2},
			Attention: &client.Attention{Kind: "delivered", Summary: "GitHub · approval required · 2 failing checks"},
		})
	}
	m.selectFirst()
	return m
}

func updateInbox(m *model, msg tea.Msg) tea.Cmd {
	next, cmd := m.Update(msg)
	*m = next.(model)
	return cmd
}

func TestVerifiedEditShowsOutcomeOnceAndOffersOnlyLocalChanges(t *testing.T) {
	m := phone(t)
	review := "pass blocking=0 advisory=2: 2"
	text := "Checked and reviewed locally. " + review
	i := client.Issue{Target: client.Target{ProjectID: "tasks", IssueID: "t-edit", Version: "3"},
		Status: "open", State: "ready", Title: "Fix a link", Actions: []string{"follow-up", "close"},
		Task:      &client.Task{Mode: "workflow", State: "verified", EditSource: &client.EditSource{IssueID: "t-review", Head: "abc12345"}},
		Attention: &client.Attention{Kind: "verified", Summary: text},
	}
	m.s.Issues = []client.Issue{i}
	m.selectFirst()
	m.section = "issue"
	m.detail = detail{Issue: i, Description: i.Title, Result: text, Review: review,
		Turns: []obj{{"run": "first", "input": i.Title}, {"run": "second", "input": i.Title, "output": text}},
		Executions: []obj{
			{"role": "reviewer", "runId": "accepted", "state": "succeeded"},
			{"role": "revision", "runId": "accepted", "state": "succeeded", "summary": "Revision worker finished: success — Restored the link.\n\nLong report"},
			{"role": "implementer", "runId": "accepted", "state": "succeeded", "summary": "Implementation worker finished: success — First draft."},
			{"role": "agent", "runId": "second", "state": "succeeded"},
		}}
	for _, view := range []string{m.detail.text(), ansi.Strip(strings.Join(m.issueBody(i, 38), "\n"))} {
		if strings.Contains(view, "blocking=") || strings.Count(view, "2 suggestions") != 1 || !strings.Contains(view, "Restored the link.") ||
			strings.Contains(view, "First draft") || strings.Contains(view, "Long report") || strings.Count(view, "Fix a link") > 1 {
			t.Fatal(view)
		}
	}
	if got := inbox(m.s); !strings.Contains(got, "2 suggestions") || strings.Contains(got, "advisory=") {
		t.Fatal(got)
	}
	if kind, hint := m.prompt(); kind != "follow-up" || !strings.Contains(hint, "local") || strings.Contains(hint, "PR") {
		t.Fatal(kind, hint)
	}
	m.detail.Executions[0]["runId"] = "other"
	if strings.Contains(m.detail.text(), "Restored the link.") {
		t.Fatal("stale edit summary")
	}
	m.detail.Executions[0]["runId"] = "accepted"
	m.detail.Turns[1]["run"] = "third"
	if strings.Contains(m.detail.text(), "Restored the link.") {
		t.Fatal("stale turn")
	}
}

func TestRetryDistinguishesThePreviousVerdict(t *testing.T) {
	m := phone(t)
	const verdict = "reject blocking=1 advisory=0: check"
	i := client.Issue{
		Target: client.Target{ProjectID: "tasks", IssueID: "t-edit"},
		Title:  "Repair the link", Status: "in_progress", State: "reviewing",
		Task: &client.Task{Mode: "workflow", State: "working"},
	}
	m.detail = detail{Issue: i, Review: verdict}
	if got := m.detail.text(); !strings.Contains(got, "Previous verdict\n"+verdict) {
		t.Fatal(got)
	}
	if got := strings.Join(m.issueBody(i, 75), "\n"); strings.Contains(got, verdict) {
		t.Fatal(got)
	}
	i.Status, i.State, i.Task.State = "open", "queued", "queued"
	m.detail.Issue = i
	if got := ansi.Strip(strings.Join(m.issueBody(i, 75), "\n")); !strings.Contains(got, "Previous verdict\n"+verdict) {
		t.Fatal(got)
	}
	i.Task.State = "failed"
	if got := m.detail.text(); !strings.Contains(got, "\nReview\n"+verdict) {
		t.Fatal(got)
	}
}

func TestResultPreservesCriteriaAndUnknownOutcomes(t *testing.T) {
	i := client.Issue{Task: &client.Task{Mode: "workflow", State: "verified"}}
	const prefix = "Checked and reviewed locally. "
	for _, test := range []struct{ input, want string }{
		{"pass blocking=0 advisory=0", "Local checks and review passed"},
		{"pass blocking=0 advisory=1 criteria=2/3: criterion-3", "Local checks and review passed · 1 suggestion · 2/3 criteria met"},
		{"pass blocking=0 advisory=0 No files changed.", "Local checks and review passed · No files changed"},
		{"reject blocking=1 advisory=2: check", prefix + "reject blocking=1 advisory=2: check"},
		{"A newer report format", prefix + "A newer report format"},
	} {
		if got := taskResult(i, prefix+test.input); got != test.want {
			t.Errorf("got %q, want %q", got, test.want)
		}
	}
	i.Task.State = "failed"
	raw := prefix + "pass blocking=0 advisory=0"
	if taskResult(i, raw) != raw {
		t.Fatal("changed the report of an unverified attempt")
	}
}

func TestInboxReadsOnlySettledSelection(t *testing.T) {
	m := reviewInbox(t)
	var reads atomic.Int32
	issues := m.s.Issues
	connectTestHost(t, httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == "GET" && r.URL.Path == "/api/v1/meta" {
			json.NewEncoder(w).Encode(client.Meta{HostID: "local", APIMajor: 1})
			return
		}
		for _, i := range issues {
			if r.Method == "GET" && r.URL.Path == "/api/v1"+i.Target.Path() {
				reads.Add(1)
				json.NewEncoder(w).Encode(detail{Issue: i, Result: "**Verdict** for " + i.Target.IssueID})
				return
			}
		}
		t.Errorf("unexpected request %s %s", r.Method, r.URL)
		http.NotFound(w, r)
	})))
	run := func(cmd tea.Cmd) {
		t.Helper()
		for cmd != nil {
			cmd = updateInbox(m, cmd())
		}
	}
	run(m.Init())
	if !strings.Contains(ansi.Strip(m.View()), "Verdict for t-21") || reads.Load() != 1 || m.section != "inbox" {
		t.Fatal(m.View())
	}
	run(updateInbox(m, refresh{s: m.s}))
	run(press(m, "up"))
	run(press(m, "enter"))
	run(press(m, "esc"))
	if reads.Load() != 1 {
		t.Fatal("reloaded a visible preview")
	}
	skipped := press(m, "down")
	if strings.Contains(m.View(), "Verdict for t-21") || skipped == nil {
		t.Fatal("showing another row's result")
	}
	back := press(m, "up")
	if msg := skipped(); msg != nil {
		t.Fatal("issued a canceled read")
	}
	run(back)
	cmd := press(m, "down")
	if extra := press(m, "enter"); extra != nil {
		t.Fatal("focus started a second read")
	}
	run(cmd)
	if reads.Load() != 3 || !strings.Contains(ansi.Strip(m.View()), "Verdict for t-22") || m.section != "issue" {
		t.Fatal(reads.Load(), m.View())
	}
}

func TestPreviewStaleRepliesAndRefresh(t *testing.T) {
	m := reviewInbox(t)
	updateInbox(m, m.Init()())
	first := m.pending
	press(m, "down")
	second := m.pending
	press(m, "up")
	current := m.pending
	i := m.s.Issues[0]
	updateInbox(m, loaded{first, detail{Issue: i, Result: "stale result"}, nil})
	updateInbox(m, loaded{second, detail{}, context.DeadlineExceeded})
	if m.pending != current || m.detailError != "" || m.notice != "" || strings.Contains(m.View(), "stale result") {
		t.Fatal("a stale result or error replaced the current selection")
	}
	updateInbox(m, loaded{current, detail{}, context.DeadlineExceeded})
	if !strings.Contains(m.View(), "Ctrl-R to retry") || m.pending != nil {
		t.Fatal(m.View())
	}
	if updateInbox(m, refresh{s: m.s}) == nil {
		t.Fatal("refresh did not retry failed read")
	}
	retry := m.pending
	newer := m.s
	updated := i
	updated.Target.Version = "v2"
	newer.Issues = []client.Issue{m.s.Issues[1], updated}
	if updateInbox(m, refresh{s: newer}) == nil || m.pending.target != updated.Target {
		t.Fatal("lost selection on reorder")
	}
	updateInbox(m, loaded{retry, detail{Issue: i, Result: "obsolete"}, nil})
	updateInbox(m, loaded{m.pending, detail{Issue: updated, Result: "fresh"}, nil})
	if got := m.View(); strings.Contains(got, "obsolete") || !strings.Contains(got, "fresh") {
		t.Fatal(got)
	}
	press(m, "/")
	if press(m, "rotation") == nil || m.selected != "tasks/t-22" || strings.Contains(m.View(), "fresh") {
		t.Fatal("filter kept old details")
	}
	press(m, "absent")
	if m.selected != "" || m.pending != nil || !strings.Contains(m.View(), "No matches") {
		t.Fatal(m.View())
	}
}

func TestInboxShowsTheReviewAndPagesInPlace(t *testing.T) {
	for _, size := range [][2]int{{38, 18}, {80, 24}, {110, 22}, {169, 36}, {252, 58}} {
		m := reviewInbox(t)
		m.w, m.h = size[0], size[1]
		i := m.s.Issues[0]
		m.detail = detail{Issue: i, Description: "Review " + i.PR.URL, Result: "**Private review of example/docs#21: \"Document consent\"**\n\n**Verdict:** First finding.\n\n" + strings.Repeat("Context for the finding.\n\n", 70) + "Final recommendation."}
		s := ansi.Strip(m.View())
		for _, want := range []string{"Document consent", "Explain key rotation", "Verdict: First finding.", "Space page", "#21"} {
			if !strings.Contains(s, want) {
				t.Fatalf("%v: missing %s\n%s", size, want, s)
			}
		}
		for _, hide := range []string{"GitHub · approval required", "Private review of", "t-21", "**Verdict", "Open task"} {
			if strings.Contains(s, hide) {
				t.Fatalf("repeated metadata %q\n%s", hide, s)
			}
		}
		if m.w >= 100 && (strings.Count(s, "abcdef12") != 1 || strings.Count(s, "2 checks failing") != 1 || strings.Count(s, "review required") != 1 || !strings.Contains(s, i.PR.URL)) {
			t.Fatal(s)
		}
		press(m, " ")
		if m.scroll <= 0 || m.section != "inbox" || m.selected != i.Target.Ref() {
			t.Fatal(m.scroll, m.section)
		}
		offset := m.scroll
		if cmd := press(m, "enter"); cmd != nil || m.scroll != offset || m.section != "issue" {
			t.Fatal("lost position on focus")
		}
		press(m, "esc")
		press(m, "G")
		end := strings.Join(strings.Fields(ansi.Strip(m.View())), " ")
		if !strings.Contains(end, "awaiting GitHub") {
			t.Fatal(m.View())
		}
		press(m, "g")
		if m.scroll != 0 {
			t.Fatal("home failed")
		}
		press(m, "pgdown")
		if press(m, "down") == nil || m.scroll != 0 || m.section != "inbox" || m.selected != "tasks/t-22" {
			t.Fatal("arrow did not reset preview")
		}
	}
}
