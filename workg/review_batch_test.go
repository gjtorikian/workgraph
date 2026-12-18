package main

import (
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
	"github.com/gjtorikian/workgraph/workg/client"
)

func sampleBatch() taskPlans {
	return taskPlans{HostID: "local", Choices: []taskChoice{{Label: "Review 2 pull requests privately", Location: "1 dependency · up to 2 at a time · no GitHub posts", Action: obj{
		"kind": "review-batch", "description": "review " + githubPR + "\n" + githubPR + "1", "items": []any{
			obj{"url": githubPR, "headSha": strings.Repeat("a", 40), "title": "Limits"},
			obj{"url": githubPR + "1", "headSha": strings.Repeat("b", 40), "title": "Scopes", "after": githubPR},
		}}}}}
}

func TestReviewBatchPreviewOnPhoneAndSlack(t *testing.T) {
	p := sampleBatch()
	calls := planHost(t, p)
	cli.Meta.Capabilities = append(cli.Meta.Capabilities, "review-batches")
	text := val(p.Choices[0].Action, "description")
	m := model{section: "compose", editing: "run", draft: text, w: 38, h: 23}
	next, _ := m.Update(m.submit()())
	m = next.(model)
	view := ansi.Strip(m.View())
	for _, value := range []string{"example/platform#17", "example/platform#171", "after example/platform#17", "Limits", "Scopes", "start reviews"} {
		if !strings.Contains(view, value) {
			t.Fatalf("missing %q from preview\n%s", value, view)
		}
	}
	next, cmd := m.Update(tea.KeyMsg{Type: tea.KeyEsc})
	if cmd != nil || calls.Load() != 1 || next.(model).draft != text {
		t.Fatal("cancel should preserve the input and start no work")
	}
	p.Via = "slack"
	if err := validateBatch(p, slackLink, true); err != nil {
		t.Fatal(err)
	}
	p.Choices[0].Action["description"] = text + "\nPrivate text from Slack"
	if err := validateBatch(p, slackLink, true); err == nil {
		t.Fatal("accepted extra Slack message content")
	}
}

func TestBatchRejectsChangedTargets(t *testing.T) {
	for name, change := range map[string]func(obj){
		"short head":       func(i obj) { i["headSha"] = "old" },
		"unrelated parent": func(i obj) { i["after"] = githubPR + "42" },
		"different URL":    func(i obj) { i["url"] = githubPR + "2" },
		"duplicate":        func(i obj) { i["url"] = githubPR },
	} {
		t.Run(name, func(t *testing.T) {
			p := sampleBatch()
			a := p.Choices[0].Action
			change(a["items"].([]any)[1].(obj))
			if err := validateBatch(p, val(a, "description"), false); err == nil {
				t.Fatal("accepted changed batch")
			}
		})
	}
}

func TestHostQueueExplainsResourcePressure(t *testing.T) {
	cpu, memory := 42, 83
	c := &client.TaskCapacity{Maximum: 11, Running: 3, Budget: 80, Resume: 70, CPU: &cpu, Memory: &memory, PausedFor: []string{"memory"}}
	i := client.Issue{Task: &client.Task{Mode: "standalone", State: "queued", QueuePosition: 2,
		QueueReason: "Waiting for memory use to fall to 70%", RunningTasks: []string{"t-one", githubPR}}}
	got := strings.Join(taskCapacityLines(c, []client.Issue{i, {}, {Task: &client.Task{State: "working"}}}), "\n")
	for _, want := range []string{"3/11 running · 1 queued", "CPU 42% · memory 83% · target 80%", "waiting for memory to fall to 70%"} {
		if !strings.Contains(got, want) {
			t.Fatalf("expected %q in %q", want, got)
		}
	}
	got = strings.Join(taskCapacityLines(c, nil), "\n")
	if strings.Contains(got, "tasks waiting") || !strings.Contains(got, "0 queued") || !strings.Contains(got, "New starts paused") {
		t.Fatal(got)
	}
	got = strings.Join(queueLines(i), "\n")
	for _, want := range []string{"Standalone task · queue position 2", "Waiting for memory use to fall to 70%", "Running now · t-one, example/platform#17"} {
		if !strings.Contains(got, want) {
			t.Fatalf("expected %q in %q", want, got)
		}
	}
	if taskCapacityLines(nil, nil) != nil || queueLines(client.Issue{}) != nil {
		t.Fatal("unexpected output for older host")
	}
}

func TestMovedReviewRetryShowsTheExactCommand(t *testing.T) {
	i := client.Issue{
		Target:  client.Target{ProjectID: "tasks", IssueID: "t-1"},
		Task:    &client.Task{State: "failed"},
		Actions: []string{"follow-up", "review-again"},
	}
	if err := unavailableAction(i, "resume"); !strings.Contains(err.Error(), "workg review tasks/t-1 --again") {
		t.Fatal(err)
	}
	if err := unavailableAction(i, "push"); strings.Contains(err.Error(), "--again") {
		t.Fatal(err)
	}
}

func TestQueuedReviewShowsBlockerThenPositionAndKeepsQuestionsPrivate(t *testing.T) {
	i := client.Issue{Target: client.Target{ProjectID: "tasks", IssueID: "t-1", Version: "v1"}, Title: "Review", Task: &client.Task{Mode: "inspect", State: "queued", WaitingFor: []string{githubPR}}, PR: &client.PR{URL: githubPR + "1", State: "OPEN", Changed: true, Head: strings.Repeat("a", 40)}, Actions: []string{"halt"}}
	if got := humanState(i); got != "waiting for example/platform#17" {
		t.Fatal(got)
	}
	i.Task.WaitingFor = nil
	i.Task.QueuePosition = 2
	if got := humanState(i); got != "queued #2" {
		t.Fatal(got)
	}
	i.Task.State = "delivered"
	i.Task.QueuePosition = 0
	i.Actions = []string{"follow-up", "review-again"}
	m := model{s: client.Snapshot{Issues: []client.Issue{i}}, section: "issue", selected: i.Target.Ref(), bound: i}
	if k, _ := m.prompt(); k != "follow-up" || canSuggest(i) || strings.Contains(m.menuName(k), "edits") {
		t.Fatalf("unexpected follow up %s", k)
	}
	if m.menuName("review-again") != "Review latest commit…" {
		t.Fatal("missing action")
	}
}
