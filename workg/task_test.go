package main

import (
	"encoding/json"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
	"github.com/gjtorikian/workgraph/workg/client"
	"strings"
	"testing"
)

func TestTaskFromEmptyInbox(t *testing.T) {
	old := cli
	defer func() { cli = old }()
	cli = &client.Client{Meta: client.Meta{HostID: "local", Commands: []string{"run"}}}
	m := model{section: "inbox", w: 37, h: 16}
	update := func(msg tea.Msg) tea.Cmd {
		next, cmd := m.Update(msg)
		m = next.(model)
		for _, line := range strings.Split(m.View(), "\n") {
			if ansi.StringWidth(line) > m.w {
				t.Fatal("overflow", line)
			}
		}
		return cmd
	}
	key := func(s string) tea.Cmd { return update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(s)}) }
	key("n")
	key("Compare clients")
	if !strings.Contains(m.View(), "Compare clients") {
		t.Fatal(m.View())
	}
	if update(tea.KeyMsg{Type: tea.KeyEnter}) == nil || !m.busy {
		t.Fatal("No preview")
	}
	update(planned{lookup: m.lookup, plans: taskPlans{Choices: []taskChoice{{Location: "/first"}, {Location: "/second"}}}})
	update(tea.KeyMsg{Type: tea.KeyRight})
	if !strings.Contains(m.View(), "/second") {
		t.Fatal(m.View())
	}
	if update(tea.KeyMsg{Type: tea.KeyEsc}) != nil || m.draft != "Compare clients" || m.taskChoices != nil {
		t.Fatal("Cancel lost the draft")
	}
	update(tea.KeyMsg{Type: tea.KeyEsc})
	if m.section != "inbox" {
		t.Fatal("Did not return to inbox")
	}
	cli.Meta.Commands = nil
	key("n")
	if m.section != "inbox" {
		t.Fatal("Observer task entry")
	}
}
func TestTaskResultAndRexScratch(t *testing.T) {
	var env obj
	json.Unmarshal([]byte(`{"action":{"kind":"run","paths":{}}}`), &env)
	normalizeTaskEnvelope(env)
	raw, _ := json.Marshal(env)
	if !strings.Contains(string(raw), `"paths":[]`) {
		t.Fatal(string(raw))
	}
	d := detail{Issue: client.Issue{Task: &client.Task{State: "delivered"}, Target: client.Target{ProjectID: "tasks", IssueID: "t-123"}}, Workspace: "/example", Result: "New response", Turns: []obj{{"input": "Start", "output": "Old response"}, {"input": "Again", "output": "New response"}}}
	text := d.text()
	if !strings.Contains(text, "tasks/t-123") || strings.Count(text, "New response") != 1 || strings.Index(text, "New response") >= strings.Index(text, "Old response") {
		t.Fatal(text)
	}
}
func TestSubscriptionAliases(t *testing.T) {
	root := rootCommand()
	for _, path := range []string{"workspaces", "workspaces add", "workspaces remove"} {
		found, _, err := root.Find(strings.Fields(path))
		if err != nil || found.CommandPath() != "workg "+path {
			t.Fatalf("%s: %v %v", path, found, err)
		}
	}
	for input, want := range map[string]string{"subscriptions": "subscriptions", "projects": "subscriptions", "projects add": "add", "projects remove": "remove", "subscribe": "subscribe", "unsubscribe": "unsubscribe", "run": "run"} {
		cmd, _, err := root.Find(strings.Fields(input))
		if err != nil || cmd.Name() != want {
			t.Fatalf("%s: %v %v", input, cmd, err)
		}
	}
}

func TestSingleReviewFilesTabKeepsExactPR(t *testing.T) {
	plan := slackPlan()
	plan.Via = ""

	// The short reference OWNER/REPO#N names the same PR as the link.
	for _, request := range []string{"please check " + githubPR + " for example/platform", githubPR, "review " + githubPR, "can you review " + githubPR + "/changes ?", "Please review " + githubPR + "/files?", "example/platform#17", "Review example/platform#17", "review Example/Platform #17.", "can you review example/platform#17?"} {
		plan.ReviewRequest = request
		planHost(t, plan)
		if _, err := resolveTask(obj{"hostId": "local", "description": request}); err != nil {
			t.Errorf("%q: %v", request, err)
		}
	}
	// Validate target identity even when the host echoes the correct text.
	for _, request := range []string{"review " + githubPR + "9/changes?", "review " + githubPR + " and " + githubPR + "1", "review example/platform#179", "review example/api#17", "review #17"} {
		plan.ReviewRequest = request
		planHost(t, plan)
		if _, err := resolveTask(obj{"hostId": "local", "description": request}); err == nil {
			t.Errorf("unexpected review for %q", request)
		}
	}
}
