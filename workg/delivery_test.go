package main

import (
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
	"github.com/gjtorikian/workgraph/workg/client"
)

func TestRequestPRIsAnExplicitInstruction(t *testing.T) {
	for _, text := range []string{"make a PR", "Please create a pull request!", "  open   the Pr please. ", "MAKE PR"} {
		if !wantsPR(text) {
			t.Errorf("missed request %q", text)
		}
	}
	for _, text := range []string{"", "Don't make a PR", "I may want to make a PR", "Fix it and open a PR", "make a PR and merge it", "make a PR\nfor something else", "approve this PR", "please review this"} {
		if wantsPR(text) {
			t.Errorf("unexpected delivery %q", text)
		}
	}
}

func TestRequestPRDuringReviewKeepsRunAndDraft(t *testing.T) {
	old := cli
	defer func() { cli = old }()
	cli = &client.Client{Meta: client.Meta{Commands: []string{"follow-up", "deliver"}}}
	issue := client.Issue{
		Target: client.Target{ProjectID: "demo", IssueID: "demo-1", Version: "one"},
		Status: "in_progress", State: "reviewing", Actions: []string{"follow-up", "halt"},
		Current: client.Object{"state": "succeeded", "role": "implementer", "traceId": "run"},
	}
	m := model{
		section: "compose", editing: "follow-up", draft: "open the PR",
		bound: issue, s: client.Snapshot{Issues: []client.Issue{issue}},
	}
	m.selectFirst()
	if issue.Label() != "reviewing" || humanState(issue) == "succeeded" || len(badges(m.s, false)) != 1 {
		t.Fatalf("completed worker hid the ongoing review: %s", issue.Label())
	}
	if cmd := m.submit(); cmd != nil || m.busy || m.draft != "open the PR" || !strings.Contains(m.notice, "verified") {
		t.Fatalf("unexpected delivery while reviewing: %q, %q", m.draft, m.notice)
	}
}

func TestWorktreeAfterMerge(t *testing.T) {
	issue := client.Issue{Target: client.Target{ProjectID: "p", IssueID: "merged"}}
	d := detail{Issue: issue, WorktreeCleanup: &worktreeCleanup{State: "removed", Reason: "Removed after merge. Kept branch workgraph/merged."}}
	for _, text := range []string{d.text(), strings.Join((model{detail: d}).contextLines(issue, 80), "\n")} {
		if !strings.Contains(text, "Kept branch workgraph/merged") || strings.Contains(text, "Workspace") {
			t.Error(text)
		}
	}
	d.Workspace = "/checkout"
	d.WorktreeCleanup = &worktreeCleanup{State: "kept", Reason: "Ignored files present."}
	for _, text := range []string{d.text(), strings.Join((model{detail: d}).contextLines(issue, 80), "\n")} {
		if !strings.Contains(text, "Kept · Ignored files present.") || !strings.Contains(text, "/checkout") {
			t.Error(text)
		}
	}
}

func TestManualDeliveryMobile(t *testing.T) {
	old := cli
	defer func() { cli = old }()
	cli = &client.Client{Meta: client.Meta{HostID: "host", Commands: []string{"deliver", "follow-up"}}}
	target := client.Target{ProjectID: "tasks", IssueID: "t-123", Version: "one"}
	issue := client.Issue{Target: target, Task: &client.Task{Mode: "workflow", State: "verified"}, Attention: &client.Attention{Kind: "verified", ID: "attn"}, Actions: []string{"close", "follow-up", "deliver"}}
	d := detail{Issue: issue, Result: "Reviewed", Planning: "Skipped written plan · System One scored low priority 98%"}
	for _, s := range []string{"workg diff tasks/t-123", "workg deliver tasks/t-123", "System One"} {
		if !strings.Contains(d.text(), s) {
			t.Fatal(d.text())
		}
	}
	m := model{section: "inbox", w: 34, h: 13, s: client.Snapshot{HostID: "host", Issues: []client.Issue{issue}}}
	m.selectFirst()
	if len(badges(m.s, false)) == 0 {
		t.Fatal("no Activity for reviewed result")
	}
	update := func(msg tea.Msg) tea.Cmd {
		next, cmd := m.Update(msg)
		m = next.(model)
		for _, line := range strings.Split(m.View(), "\n") {
			if ansi.StringWidth(line) > m.w {
				t.Fatalf("mobile overflow %q", line)
			}
		}
		return cmd
	}
	key := func(s string) tea.Cmd { return update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(s)}) }
	enter := func() tea.Cmd { return update(tea.KeyMsg{Type: tea.KeyEnter}) }
	if key("v") == nil {
		t.Fatal("diff not requested")
	}
	update(diffPreview{data: localDiff{HostID: "host", Target: target, Diff: "+reviewed"}})
	if !strings.Contains(m.View(), "+reviewed") {
		t.Fatal(m.View())
	}
	key("f")
	key("make a PR")
	if enter() == nil || !m.busy {
		t.Fatal("no preview requested")
	}
	plan := deliveryPlan{HostID: "host", Stat: strings.Repeat("many-file-changes\n", 18), Action: obj{
		"kind": "deliver", "confirmed": true, "target": obj{"projectId": "tasks", "issueId": "t-123", "version": "one"},
		"tree": strings.Repeat("a", 40), "baseBranch": "main", "baseCommit": strings.Repeat("b", 40), "repository": "example/demo", "branch": "workgraph/abc", "title": "docs: Add notes",
		"commitMessage": "docs: Explain the release\n\nReaders need upgrade instructions.",
		"body":          "- Document the upgrade.\n- Explain the impact.\n- Link to support.",
	}}
	for _, field := range []string{"commitMessage", "title", "body"} {
		v := val(plan.Action, field)
		if !strings.Contains(plan.text(), v) {
			t.Fatal("missing preview field", field)
		}
		delete(plan.Action, field)
		if plan.matches(target) {
			t.Fatal("accepted incomplete draft without", field)
		}
		plan.Action[field] = v
	}
	update(deliveryPreview{plan: plan})
	if !strings.Contains(m.View(), "example/demo") || m.draft != "" || m.editing != "deliver" {
		t.Fatal(m.View())
	}
	// The preview has no text field. A typed word changes nothing.
	key("yes")
	if m.draft != "" || m.busy || strings.Contains(m.View(), "Type yes") || !strings.Contains(m.View(), "push and open PR") {
		t.Fatal(m.View())
	}
	update(tea.KeyMsg{Type: tea.KeyDown})
	if m.scroll != 1 {
		t.Fatal("down must reveal more files")
	}
	update(tea.KeyMsg{Type: tea.KeyEsc})
	if m.section != "diff" || m.busy {
		t.Fatal("cancel did not return to diff")
	}
	if key("d") == nil {
		t.Fatal("d did not request preview")
	}
	update(deliveryPreview{plan: plan})
	m.s.Issues[0].Target.Version = "changed"
	if enter() != nil || m.busy {
		t.Fatal("changed result accepted")
	}
	m.s.Issues[0].Target = target
	m.delivery.HostID = "wrong"
	if enter() != nil || m.busy {
		t.Fatal("wrong host accepted")
	}
	m.delivery = plan
	if enter() == nil || !m.busy {
		t.Fatal("Enter on the preview did not publish", m.View())
	}
}
