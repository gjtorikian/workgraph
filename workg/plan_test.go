package main

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
	"github.com/gjtorikian/workgraph/workg/client"
)

func plannedTask(t *testing.T) *model {
	t.Helper()
	m := phone(t)
	i := client.Issue{Target: client.Target{ProjectID: "p", IssueID: "task-1", Version: "1"}, Title: "Fix CI", Status: "in_progress", State: "working", Actions: []string{"follow-up"},
		Current: obj{"role": "implementer", "state": "quiet", "lastActivityAt": "2026-03-02T12:15:45Z", "summary": "tool: bash (36 calls)"}}
	p, err := json.Marshal(obj{"workflowRunId": "secret-run-id", "executionId": "opaque-id", "summary": "2 steps: Fix CI…[truncated]",
		"description": "Make the checks pass.", "steps": []obj{
			{"description": "Reproduce on 1.88.0. Follow the CI script.", "rationale": "Test the same compiler.", "targets": []string{"ci.yml"}},
			{"description": "Update dependencies. " + strings.Repeat("Details. ", 21) + "…[truncated]", "targets": []string{"Cargo.lock"}}},
		"risks": []string{"Minimum supported version"}, "acceptanceCriteria": "All checks pass."})
	if err != nil {
		t.Fatal(err)
	}
	m.s.Issues = []client.Issue{i}
	m.selected = i.Target.Ref()
	m.detail = detail{Issue: i, Plan: string(p), Planning: "Plan first",
		Description: "## Current follow-up request\n\nGet the pull request green and merge it.\n\nContinue from the existing work. The request above is the task for this run.\n\nKeep changes local for checks and independent review. Do not push, publish a PR, approve, merge or post comments. The operator handles delivery separately.\n\n## Original issue\n\n" + strings.Repeat("Release notes.\n\n", 25) + "Final paragraph.",
		Review:      strings.Repeat("Older review.\n\n", 12), Workspace: "/tmp/checkout", Executions: []obj{i.Current}}
	m.section = "issue"
	return m
}
func TestActivityHintExplainsMissingAndQuietReports(t *testing.T) {
	i := client.Issue{Status: "in_progress", State: "working", Current: obj{"state": "unknown"}}
	if humanState(i) != "no worker report" || !strings.Contains(activityHint(i), "Check Runs") {
		t.Fatal(humanState(i), activityHint(i))
	}
	i.Current["state"] = "quiet"
	if humanState(i) != "quiet 90s+" || !strings.Contains(activityHint(i), "90 seconds") {
		t.Fatal(humanState(i), activityHint(i))
	}
	i.State = "done"
	if activityHint(i) != "" {
		t.Fatal("old activity should stay in history")
	}
}

func TestPlanAndRequestReaders(t *testing.T) {
	m := plannedTask(t)
	m.w, m.h = 142, 36
	before := ansi.Strip(m.View())
	for _, want := range []string{"Get the pull request green and merge it.", "Local work only", "p Plan · 2 steps", "o Full context", "last update", "may still be running", "36 calls"} {
		if !strings.Contains(before, want) {
			t.Fatalf("missing %q\n%s", want, before)
		}
	}
	for _, hide := range []string{"opaque-id", "workflowRunId", "Release notes.", "Older review.", "Plan first", "Continue from", "[truncated]", "/tmp/checkout"} {
		if strings.Contains(before, hide) {
			t.Fatal(before)
		}
	}
	i := m.detail.Issue
	saved := m.detail.Plan
	m.w, m.h = 38, 15
	press(m, "j")
	pos := m.scroll
	if cmd := press(m, "p"); cmd != nil || m.section != "plan" || m.scroll != 0 {
		t.Fatal(m.section)
	}
	fits(t, *m)
	all := ansi.Strip(strings.Join(m.backgroundLines(i, 120), "\n"))
	for _, want := range []string{"1. Reproduce on 1.88.0.", "2. Update dependencies.", "Test the same compiler.", "ci.yml", "Proposed acceptance criteria", "All checks pass.", "Risks", "Minimum supported version", "Cargo.lock", "shortened"} {
		if !strings.Contains(all, want) {
			t.Fatalf("missing %q\n%s", want, all)
		}
	}
	for _, body := range []string{all, m.detail.text()} {
		if strings.Contains(body, "secret-run-id") || strings.Contains(body, "[truncated]") {
			t.Fatal(body)
		}
	}
	press(m, "G")
	if !strings.Contains(m.View(), "Cargo.lock") {
		t.Fatal(m.View())
	}
	press(m, "esc")
	if m.section != "issue" || m.scroll != pos {
		t.Fatal("lost scroll position")
	}
	press(m, "o")
	fits(t, *m)
	context := ansi.Strip(strings.Join(m.backgroundLines(i, 100), "\n"))
	for _, want := range []string{"Older review.", "Original issue", "Release notes.", "/tmp/checkout"} {
		if !strings.Contains(context, want) {
			t.Fatal(context)
		}
	}
	press(m, "G")
	if !strings.Contains(m.View(), "Final paragraph.") {
		t.Fatal(m.View())
	}
	press(m, "o")
	if m.section != "issue" || m.detail.Plan != saved || m.detail.Issue.Target != i.Target {
		t.Fatal("reader changed the saved task")
	}
	press(m, "tab")
	press(m, "p")
	press(m, "o")
	if m.draft != "po" || m.section != "compose" {
		t.Fatal("reader stole input")
	}
}

func TestPlanReplyDispatch(t *testing.T) {
	for _, text := range []string{"approve", "APPROVED!", "plan looks good, go for it", "yes"} {
		m := plannedTask(t)
		i := &m.s.Issues[0]
		i.Attention = &client.Attention{Kind: "plan", Plan: "approved-id"}
		i.Actions = []string{"approve-plan", "reject-plan"}
		m.section = "issue"
		if _, hint := m.prompt(); !strings.Contains(hint, "approve") {
			t.Fatal(hint)
		}
		m.action("reject-plan")
		m.draft = text
		if cmd := m.submit(); cmd == nil || !strings.Contains(m.notice, "approve-plan") {
			t.Fatalf("%q: %s", text, m.notice)
		}
	}
	for _, text := range []string{"do not approve", "approve?", "please add tests", "approve if CI passes", "yes, except step 3"} {
		if approvesPlan(text) {
			t.Fatal(text)
		}
	}
}

func TestPlanApprovalAndOldPlans(t *testing.T) {
	m := plannedTask(t)
	i := m.s.Issues[0]
	i.Attention = &client.Attention{Kind: "plan", Plan: "plan-hash", Summary: "Review before proceeding"}
	i.Actions = []string{"approve-plan", "reject-plan"}
	i.Current = obj{"role": "planner", "state": "succeeded", "summary": "Planning worker finished: success — " + m.detail.Plan}
	lines := ansi.Strip(strings.Join(m.contextLines(i, 140), "\n"))
	if strings.Contains(lines, "opaque-id") || !strings.Contains(lines, "Plan for approval") || !strings.Contains(lines, "Cargo.lock") || !strings.Contains(lines, "Review before proceeding") {
		t.Fatal(lines)
	}
	if got := planText("1. Review existing tests\n2. Run the suite"); !strings.Contains(got, "Review existing tests") {
		t.Fatal(got)
	}
	if got := planText("{\"workflowRunId\":\"opaque-id\","); strings.Contains(got, "opaque-id") || !strings.Contains(got, "unreadable") {
		t.Fatal(got)
	}
	press(m, "p")
	m.s.Issues[0].Target.Version = "2"
	if view := m.View(); strings.Contains(view, "Reproduce on") || strings.Contains(view, "2 steps") {
		t.Fatal("different version displayed the old plan")
	}
}

func TestQuietIsAboutUpdatesAndSkippedPlanRemainsAvailable(t *testing.T) {
	m := plannedTask(t)
	i := m.detail.Issue
	i.Current["state"] = "working"
	m.detail.Planning = "Skipped written plan · System One scored low priority 98%"
	m.detail.Description, m.detail.Plan, m.detail.Workspace, m.detail.Review = "", "", "", ""
	main := ansi.Strip(strings.Join(m.contextLines(i, 120), "\n"))
	if strings.Contains(main, "may still be running") || strings.Contains(main, "p Plan") || !strings.Contains(main, "o Full context") {
		t.Fatal(main)
	}
	press(m, "o")
	if m.section != "request" || !strings.Contains(strings.Join(m.backgroundLines(i, 120), "\n"), m.detail.Planning) {
		t.Fatal("planning decision missing from full context")
	}
}

func TestShowSkipsOnlyTheMatchingPlannerPreview(t *testing.T) {
	d := plannedTask(t).detail
	d.Executions = []obj{{"runId": "run-a", "executionId": "exec-a", "role": "planner"}}
	d.Timeline = []obj{
		{"runId": "run-a", "executionId": "exec-a", "summary": "run-completed {planner-preview…"},
		{"runId": "run-b", "executionId": "exec-a", "summary": "run-completed {other-run…"},
		{"runId": "run-a", "executionId": "exec-b", "summary": "run-completed {other-worker…"},
	}
	shown := d.text()
	if strings.Contains(shown, "planner-preview") || !strings.Contains(shown, "planning finished") ||
		!strings.Contains(shown, "other-run") || !strings.Contains(shown, "other-worker") || !strings.Contains(shown, "Reproduce on") {
		t.Fatal(shown)
	}
	if !strings.Contains(val(d.Timeline[0], "summary"), "planner-preview") {
		t.Fatal("changed the raw timeline")
	}
}

func TestQuestionHasPriorityOverPreviousReview(t *testing.T) {
	m := decisionReader(t, "Check the Ruby version.\n\nWhich setup should I use?")
	m.detail.Description = "Run the entire test suite."
	m.detail.Review = strings.Repeat("Previous findings. ", 200)
	m.detail.Result = "Report from an earlier attempt."
	m.detail.Workspace = "/tmp/test-repo"
	press(m, "enter")
	i := m.s.Issues[0]
	if i.Attention.Kind != "decision" {
		t.Fatal("expected a pending decision")
	}
	for _, w := range []int{38, 168} {
		body := ansi.Strip(strings.Join(m.contextLines(i, w), "\n"))
		if !strings.Contains(body, "Which setup should I use?") || !strings.Contains(body, "o Full context") || strings.Count(body, "Ruby version") != 1 {
			t.Fatalf("question or context key missing\n%s", body)
		}
		press(m, "o")
		full := ansi.Strip(strings.Join(m.backgroundLines(i, w), "\n"))
		for _, val := range []string{"Previous findings.", "Report from an earlier attempt.", "/tmp/test-repo", "Run the entire test suite."} {
			if strings.Contains(body, val) || !strings.Contains(full, val) {
				t.Fatalf("expected %q only in full context", val)
			}
		}
		press(m, "esc")
	}
	press(m, "tab")
	if m.section != "compose" || m.editing != "answer" {
		t.Fatal("answer input did not reopen after reading context")
	}
}

func TestPlanRetainsClippedStepsAndEscapedInput(t *testing.T) {
	plan, _ := json.Marshal(obj{"steps": []obj{{"description": strings.Repeat("long ", 26) + "last detail\u001b]52;c;hidden\u0007"}}, "foldedSteps": 3})
	text := planText(string(plan))
	if strings.Contains(text, "\x1b") || !strings.Contains(text, "last detail") || !strings.Contains(text, "3 additional steps") {
		t.Fatal(text)
	}
}
