package main

import (
	"os/exec"
	"path/filepath"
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
	// The action runs at once, so its name has no ellipsis.
	if m.menuName("review-again") != "Review latest commit" {
		t.Fatal("missing action")
	}
}

func TestBatchForAPullListAcceptsOnlyThatRepository(t *testing.T) {
	list := "https://github.com/example/platform/pulls"
	text := "can you add a task for each PR in " + list + " and review each for correctness?"
	batch := func(description string, urls ...string) taskPlans {
		var items []any
		for _, url := range urls {
			items = append(items, obj{"url": url, "headSha": strings.Repeat("a", 40), "title": "Limits"})
		}
		return taskPlans{HostID: "local", Choices: []taskChoice{{Label: "Review", Action: obj{"kind": "review-batch", "description": description, "items": items}}}}
	}
	// The request names the repository. The host supplies the PRs, and a
	// repository can have one open PR.
	for _, urls := range [][]string{{githubPR}, {githubPR, githubPR + "1"}} {
		if err := validateBatch(batch(text, urls...), text, false); err != nil {
			t.Fatal(err)
		}
	}
	for name, p := range map[string]taskPlans{
		"other repository":     batch(text, "https://github.com/example/api/pull/3"),
		"repository as prefix": batch(text, "https://github.com/example/platform-api/pull/3"),
		"changed request":      batch("review "+list, githubPR),
		"no items":             batch(text),
	} {
		if err := validateBatch(p, text, false); err == nil {
			t.Fatalf("accepted %s", name)
		}
	}
	// One item is a batch only for a PR list.
	single := "review " + githubPR
	if err := validateBatch(batch(single, githubPR), single, false); err == nil {
		t.Fatal("accepted a batch of one explicit link")
	}
	for text, want := range map[string]string{
		"Review HTTPS://GitHub.com/Example/Platform/pulls.":            "example/platform",
		"review <" + list + ">":                                        "example/platform",
		"review " + list + " and " + githubPR:                          "",
		"review " + list + " and https://github.com/example/api/pulls": "",
		"review https://github.com/example/platform/pullsome":          "",
		"review the open PRs":                                          "",
	} {
		if got := listRepository(text); got != want {
			t.Fatalf("%q: repository %q, expected %q", text, got, want)
		}
	}
	if !listURL.MatchString(list) || !listURL.MatchString(list+"/") || listURL.MatchString(list+"?q=is%3Aopen") || listURL.MatchString(githubPR) {
		t.Fatal("PR list link")
	}
	// The short form: the request names the repository with no link.
	for _, short := range []string{
		"review every open PR that is not a release PR in example/platform separately",
		"Review all Example/Platform PRs.",
		"review the open PRs of <example/platform>",
		"review example/platform's open pull requests",
	} {
		for _, urls := range [][]string{{githubPR}, {githubPR, githubPR + "1"}} {
			if err := validateBatch(batch(short, urls...), short, false); err != nil {
				t.Fatalf("%q: %v", short, err)
			}
		}
	}
	short := "review every open PR in example/platform"
	for name, p := range map[string]taskPlans{
		"other repository":      batch(short, "https://github.com/example/api/pull/3"),
		"repository as prefix":  batch(short, "https://github.com/example/platform-api/pull/3"),
		"second repository":     batch(short, githubPR, "https://github.com/example/api/pull/3"),
		"changed request":       batch("review all PRs in example/platform", githubPR),
		"no items":              batch(short),
		"name as a part":        batch("review every open PR in example/platformer", githubPR),
		"name inside a path":    batch("review every open PR in src/example/platform", githubPR),
		"name with other owner": batch("review every open PR in my-example/platform", githubPR),
	} {
		text := val(p.Choices[0].Action, "description")
		if name == "changed request" {
			text = short
		}
		if err := validateBatch(p, text, false); err == nil {
			t.Fatalf("accepted %s", name)
		}
	}
}

func TestReviewBatchForCheckoutChecksOrigin(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	repo := filepath.Join(home, "workos", "cli")
	if out, err := exec.Command("git", "init", "-q", repo).CombinedOutput(); err != nil {
		t.Fatalf("init: %v %s", err, out)
	}
	git := func(origin string) {
		t.Helper()
		if out, err := exec.Command("git", "-C", repo, "config", "remote.origin.url", origin).CombinedOutput(); err != nil {
			t.Fatalf("origin: %v %s", err, out)
		}
	}
	p := sampleBatch()
	a := p.Choices[0].Action
	const request = "review all open PRs in ~/workos/cli as separate cards"
	a["description"] = request
	if validateBatch(p, request, false) == nil {
		t.Fatal("accepted a checkout with no origin")
	}
	git("git@github.com:example/platform.git")
	for _, text := range []string{request, "review every PR in " + repo + ".", "review the PRs in \"~/workos/cli\""} {
		a["description"] = text
		if err := validateBatch(p, text, false); err != nil {
			t.Fatalf("%q: %v", text, err)
		}
	}
	a["description"] = request
	items := a["items"].([]any)
	items[1].(obj)["url"] = "https://github.com/example/other/pull/2"
	if validateBatch(p, request, false) == nil {
		t.Fatal("accepted a second repository")
	}
	a["items"] = items[:1]
	if err := validateBatch(p, request, false); err != nil {
		t.Fatal(err)
	}
	git("https://github.com/workos/cli.git")
	if validateBatch(p, request, false) == nil {
		t.Fatal("accepted a batch for the previous origin")
	}
}

func TestReviewOfAPullListNeedsACurrentHost(t *testing.T) {
	list := "https://github.com/example/platform/pulls"
	p := taskPlans{HostID: "local", Choices: []taskChoice{{Label: "Review 1 pull request privately", Location: "0 dependencies", Action: obj{
		"kind": "review-batch", "description": "review " + list, "items": []any{
			obj{"url": githubPR, "headSha": strings.Repeat("a", 40), "title": "Limits"},
		}}}}}
	calls := planHost(t, p)
	if err := reviewList(list); err == nil || !strings.Contains(err.Error(), "Update workgraphd") || calls.Load() != 0 {
		t.Fatalf("an older host got a request: %v", err)
	}
	cli.Meta.Capabilities = append(cli.Meta.Capabilities, "review-batches", "review-lists")
	opt.preview = true
	t.Cleanup(func() { opt.preview = false })
	if err := reviewList(list); err != nil || calls.Load() != 1 {
		t.Fatalf("preview of a PR list: %v after %d calls", err, calls.Load())
	}
}
