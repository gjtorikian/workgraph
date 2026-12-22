package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
	"github.com/gjtorikian/workgraph/workg/client"
)

const checkDraft = "/check (cd tools/links && npm run ci:lint)"

func draftCard(suggested string) client.Issue {
	return client.Issue{
		Target:  client.Target{ProjectID: "tasks", IssueID: "t-1", Version: "v1"},
		Title:   "fix the lint errors",
		Status:  "blocked",
		State:   "escalated",
		Actions: []string{"answer", "close"},
		Task:    &client.Task{State: "decision", Mode: "workflow"},
		Attention: &client.Attention{
			ID: "a1", Kind: "decision", Decision: "d1",
			Summary:   "No check detected for app. Draft from your request: tools/links (ci:lint).",
			Suggested: suggested,
		},
	}
}

// The host drafts the answer. The operator sends it. One Enter is the approval.
func TestInboxOffersTheDraftAndSendsItOnEnter(t *testing.T) {
	card := draftCard(checkDraft)
	var sent atomic.Value
	connectTestHost(t, httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Method + " " + r.URL.Path {
		case "GET /api/v1/meta":
			json.NewEncoder(w).Encode(client.Meta{HostID: "local", APIMajor: 1, Commands: []string{"run", "answer"}})
		case "POST /api/v1/commands":
			var req obj
			if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
				t.Error(err)
			}
			sent.Store(req)
			json.NewEncoder(w).Encode(obj{"hostId": "local", "commandId": req["commandId"], "state": "applied", "summary": "Task queued", "results": []obj{}, "warnings": []string{}})
		default:
			t.Errorf("unexpected request %s %s", r.Method, r.URL)
			http.NotFound(w, r)
		}
	})))
	m := &model{section: "inbox", s: client.Snapshot{HostID: "local", Issues: []client.Issue{card}}, w: 80, h: 24}
	m.selectFirst()

	press(m, "enter")
	if view := ansi.Strip(m.View()); !strings.Contains(view, "Draft answer") || !strings.Contains(view, "npm run ci:lint") {
		t.Fatal(view)
	}
	press(m, "a")
	if m.editing != "answer" || m.draft != checkDraft || m.draftCursor != len([]rune(checkDraft)) {
		t.Fatal(m.editing, m.draft, m.draftCursor)
	}
	if view := ansi.Strip(m.View()); !strings.Contains(view, "accept draft") || !strings.Contains(view, "↵ Accept draft") || strings.Contains(view, "↵ Send") {
		t.Fatal(view)
	}
	if sent.Load() != nil {
		t.Fatal("sent the draft before the operator accepted it")
	}
	cmd := press(m, "enter")
	if cmd == nil {
		t.Fatal(m.notice)
	}
	cmd()
	req, _ := sent.Load().(obj)
	action, _ := req["action"].(obj)
	if action["kind"] != "answer" || action["decisionId"] != "d1" || action["instructions"] != checkDraft {
		t.Fatal(req)
	}
}

func TestOperatorCanReplaceTheDraft(t *testing.T) {
	old := cli
	t.Cleanup(func() { cli = old })
	cli = &client.Client{Meta: client.Meta{HostID: "local", Commands: []string{"run", "answer"}}}
	m := &model{section: "inbox", s: client.Snapshot{HostID: "local", Issues: []client.Issue{draftCard(checkDraft)}}, w: 80, h: 24}
	m.selectFirst()
	press(m, "a")
	next, _ := m.Update(tea.KeyMsg{Type: tea.KeyCtrlU})
	*m = next.(model)
	if m.draft != "" {
		t.Fatal(m.draft)
	}
	press(m, "/check make lint")
	if view := ansi.Strip(m.View()); m.draft != "/check make lint" || strings.Contains(view, "ccept draft") || !strings.Contains(view, "↵ Send") {
		t.Fatal(m.draft, view)
	}
}

func TestDraftAnswerIsOneCleanLineForDecisionsOnly(t *testing.T) {
	if got := draftAnswer(draftCard("  /check make\x1b[2J lint\n&& true\u202e ")); got != "/check make lint && true" {
		t.Fatalf("%q", got)
	}
	verified := draftCard(checkDraft)
	verified.Attention.Kind = "verified"
	if draftAnswer(verified) != "" || draftAnswer(client.Issue{}) != "" {
		t.Fatal("offered a draft without a decision")
	}
	// An older host sends no draft. The answer field starts empty.
	old := cli
	t.Cleanup(func() { cli = old })
	cli = &client.Client{Meta: client.Meta{HostID: "local", Commands: []string{"run", "answer"}}}
	m := &model{section: "inbox", s: client.Snapshot{HostID: "local", Issues: []client.Issue{draftCard("")}}, w: 80, h: 24}
	m.selectFirst()
	press(m, "a")
	if view := ansi.Strip(m.View()); m.editing != "answer" || m.draft != "" || strings.Contains(view, "ccept draft") {
		t.Fatal(m.draft, view)
	}
}

// A direct request to change a PR has an edit source with no review. The card
// must not point to a review that does not exist, and it still offers the push.
func TestDirectPullTaskShowsItsHeadAndOffersThePush(t *testing.T) {
	old := cli
	t.Cleanup(func() { cli = old })
	cli = &client.Client{Meta: client.Meta{HostID: "local", Commands: []string{"run", "follow-up"}, Capabilities: []string{"pr-push", "review-edit-push"}}}
	head := strings.Repeat("a", 40)
	card := client.Issue{
		Target:    client.Target{ProjectID: "tasks", IssueID: "t-2", Version: "v1"},
		Title:     "fix the lint errors on https://github.com/example/app/pull/7",
		Status:    "open",
		State:     "ready",
		Actions:   []string{"follow-up", "close"},
		Task:      &client.Task{State: "verified", Mode: "workflow", EditSource: &client.EditSource{Head: head}},
		PR:        &client.PR{URL: "https://github.com/example/app/pull/7", Head: head, State: "OPEN"},
		Attention: &client.Attention{ID: "a2", Kind: "verified", Summary: "Checked and reviewed locally."},
	}
	text := detail{Issue: card}.text()
	if !strings.Contains(text, "Started from the PR head  ·  aaaaaaaa") || strings.Contains(text, "Original review") {
		t.Fatal(text)
	}
	if !strings.Contains(text, "Update PR  workg push tasks/t-2") {
		t.Fatal(text)
	}
	m := &model{section: "inbox", s: client.Snapshot{HostID: "local", Issues: []client.Issue{card}}, w: 80, h: 24}
	m.selectFirst()
	if linked, label := m.linkedCard(card); label != "" || linked.Task != nil {
		t.Fatal(label)
	}
	m.section = "issue"
	if kind, prompt := m.prompt(); kind != "follow-up" || !strings.Contains(prompt, "push") {
		t.Fatal(kind, prompt)
	}
}

// The archive keeps the history and the checkout. The Inbox sends it with no
// second question.
func TestArchiveSendsWithNoConfirmation(t *testing.T) {
	var sent atomic.Value
	connectTestHost(t, httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Method + " " + r.URL.Path {
		case "GET /api/v1/meta":
			json.NewEncoder(w).Encode(client.Meta{HostID: "local", APIMajor: 1, Commands: []string{"run", "answer", "close"}})
		case "POST /api/v1/commands":
			var req obj
			if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
				t.Error(err)
			}
			sent.Store(req)
			json.NewEncoder(w).Encode(obj{"hostId": "local", "commandId": req["commandId"], "state": "applied", "summary": "Task archived", "results": []obj{}, "warnings": []string{}})
		default:
			t.Errorf("unexpected request %s %s", r.Method, r.URL)
			http.NotFound(w, r)
		}
	})))
	verified := draftCard("")
	verified.Attention.Kind = "verified"
	for _, card := range []client.Issue{draftCard(checkDraft), verified} {
		sent = atomic.Value{}
		m := &model{section: "inbox", s: client.Snapshot{HostID: "local", Issues: []client.Issue{card}}, w: 80, h: 24}
		m.selectFirst()
		press(m, "?")
		if view := ansi.Strip(m.View()); m.section != "palette" || !strings.Contains(view, "rchive") || strings.Contains(view, "rchive…") || strings.Contains(view, "Archive result…") {
			t.Fatal(view)
		}
		for n := 0; m.actions[m.choice] != "close"; n++ {
			if n > len(m.actions) {
				t.Fatal(m.actions)
			}
			press(m, "j")
		}
		cmd := press(m, "enter")
		if cmd == nil || !m.busy || m.section != "inbox" || m.editing != "" {
			t.Fatal(m.notice, m.section, m.editing)
		}
		if view := ansi.Strip(m.View()); strings.Contains(view, "Type yes") {
			t.Fatal(view)
		}
		next, _ := m.Update(cmd())
		*m = next.(model)
		req, _ := sent.Load().(obj)
		action, _ := req["action"].(obj)
		target, _ := action["target"].(obj)
		if action["kind"] != "close" || target["issueId"] != "t-1" || target["version"] != "v1" || len(action) != 2 {
			t.Fatal(req)
		}
		if m.busy || !strings.Contains(m.notice, "Task archived") {
			t.Fatal(m.notice)
		}
	}
}

// The operator chooses an action by its name. No action asks for a typed word
// before it goes to the host.
func TestActionsSendWithNoSecondQuestion(t *testing.T) {
	head := strings.Repeat("a", 40)
	pull := "https://github.com/example/demo/pull/7"
	var sent atomic.Value
	connectTestHost(t, httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Method + " " + r.URL.Path {
		case "GET /api/v1/meta":
			json.NewEncoder(w).Encode(client.Meta{HostID: "local", APIMajor: 1, Commands: []string{"run", "review-again", "merge", "delete", "halt", "resume", "approve-plan"}})
		case "POST /api/v1/follow-up-plans":
			var req obj
			json.NewDecoder(r.Body).Decode(&req)
			json.NewEncoder(w).Encode(obj{"hostId": "local", "target": req["target"], "intent": "merge"})
		case "GET /api/v1/review-targets":
			json.NewEncoder(w).Encode([]obj{{"url": pull, "headSha": head}})
		case "POST /api/v1/commands":
			var req obj
			if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
				t.Error(err)
			}
			sent.Store(req)
			json.NewEncoder(w).Encode(obj{"hostId": "local", "commandId": req["commandId"], "state": "applied", "summary": "Done", "results": []obj{}, "warnings": []string{}})
		default:
			t.Errorf("unexpected request %s %s", r.Method, r.URL)
			http.NotFound(w, r)
		}
	})))
	card := client.Issue{
		Target: client.Target{ProjectID: "tasks", IssueID: "t-1", Version: "v1"},
		Title:  "Review " + pull, Status: "open", State: "ready",
		Task:      &client.Task{State: "delivered", Mode: "inspect"},
		PR:        &client.PR{URL: pull, Head: head, State: "OPEN", Changed: true},
		Attention: &client.Attention{ID: "a1", Kind: "plan", Plan: "plan-1"},
		Actions:   []string{"follow-up", "review-again", "merge", "approve-plan", "resume", "halt", "delete", "close"},
	}
	for kind, want := range map[string]obj{
		"review-again": {"kind": "review-again", "url": pull, "headSha": head, "projectId": "tasks"},
		"merge":        {"kind": "merge", "headSha": head, "confirmed": true},
		"approve-plan": {"kind": "approve-plan", "planId": "plan-1"},
		"resume":       {"kind": "resume"},
		"halt":         {"kind": "halt"},
		"delete":       {"kind": "delete", "confirmed": true},
	} {
		sent = atomic.Value{}
		m := &model{section: "inbox", s: client.Snapshot{HostID: "local", Issues: []client.Issue{card}}, w: 80, h: 24}
		m.selectFirst()
		press(m, "?")
		if !slices.Contains(m.actions, kind) {
			// The Inbox keeps the stop and the delete under More options.
			for m.actions[m.choice] != "more" {
				press(m, "j")
			}
			press(m, "enter")
		}
		for n := 0; m.actions[m.choice] != kind; n++ {
			if n > len(m.actions) {
				t.Fatal(kind, m.actions)
			}
			press(m, "j")
		}
		if view := ansi.Strip(m.View()); strings.Contains(view, m.menuName(kind)+"…") {
			t.Fatal(view)
		}
		cmd := press(m, "enter")
		if cmd == nil || !m.busy || m.section != "inbox" || m.editing != "" {
			t.Fatal(kind, m.notice, m.section, m.editing)
		}
		if view := ansi.Strip(m.View()); strings.Contains(view, "Type yes") || strings.Contains(view, "confirm") {
			t.Fatal(view)
		}
		// A second key cannot send the action again while the first one runs.
		if press(m, "enter") != nil {
			t.Fatal(kind, "sent twice")
		}
		next, _ := m.Update(cmd())
		*m = next.(model)
		req, _ := sent.Load().(obj)
		action, _ := req["action"].(obj)
		target, _ := action["target"].(obj)
		if target["issueId"] != "t-1" || target["version"] != "v1" || len(action) != len(want)+1 {
			t.Fatal(kind, req)
		}
		for name, value := range want {
			if action[name] != value {
				t.Fatal(kind, name, req)
			}
		}
		if m.busy || !strings.Contains(m.notice, "Done") {
			t.Fatal(kind, m.notice)
		}
	}
	// An action that needs words still opens its field.
	m := &model{section: "inbox", s: client.Snapshot{HostID: "local", Issues: []client.Issue{card}}, w: 80, h: 24}
	m.selectFirst()
	if cmd := m.action("follow-up"); cmd != nil || m.busy || m.section != "compose" || m.editing != "follow-up" {
		t.Fatal(m.section, m.editing)
	}
	// The planner may suggest a merge but only the explicit action can send it.
	project := card
	project.Task, project.Target.ProjectID = nil, "demo"
	project.PR = &client.PR{URL: pull, Head: head, State: "OPEN"}
	sent = atomic.Value{}
	m = &model{section: "inbox", s: client.Snapshot{HostID: "local", Issues: []client.Issue{project}}, w: 80, h: 24}
	m.selectFirst()
	press(m, "f")
	if m.section != "compose" || !m.feedback {
		t.Fatal(m.section, m.editing, m.feedback)
	}
	press(m, "merge")
	cmd := press(m, "enter")
	if cmd == nil || !m.busy {
		t.Fatal(m.View())
	}
	if updateInbox(m, cmd()) != nil || m.busy || sent.Load() != nil || !strings.Contains(m.notice, "confirm the merge") || m.draft != "merge" {
		t.Fatal(m.View())
	}
	// A merge needs the commit of a review.
	m = &model{section: "inbox", s: client.Snapshot{HostID: "local", Issues: []client.Issue{card}}, w: 80, h: 24}
	m.s.Issues[0].PR = nil
	m.selectFirst()
	if cmd := m.action("merge"); cmd != nil || m.busy || !strings.Contains(m.notice, "Review the latest commit") {
		t.Fatal(m.notice)
	}
}

func TestFieldHasTheWordKeysOfAShellPrompt(t *testing.T) {
	const text = "review all the PRs in https://github.com/example/demo/pulls (except 189 and 236) as separate tasks"
	key := func(kind tea.KeyType) tea.KeyMsg { return tea.KeyMsg{Type: kind} }
	alt := func(kind tea.KeyType) tea.KeyMsg { return tea.KeyMsg{Type: kind, Alt: true} }
	esc := func(r rune) tea.KeyMsg { return tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{r}, Alt: true} }
	at := func(m model) string {
		r := []rune(m.draft)
		return string(r[:m.draftCursor]) + "|" + string(r[m.draftCursor:])
	}
	m := model{section: "compose", editing: "run", draft: text, draftCursor: len([]rune(text))}
	for _, step := range []struct {
		name string
		key  tea.KeyMsg
		want string
	}{
		// Each terminal form of Option-Left moves one word, and types no letter.
		{"Option-Left as an Alt arrow", alt(tea.KeyLeft), "review all the PRs in https://github.com/example/demo/pulls (except 189 and 236) as separate |tasks"},
		{"Option-Left as Esc b", esc('b'), "review all the PRs in https://github.com/example/demo/pulls (except 189 and 236) as |separate tasks"},
		{"Ctrl-Left", key(tea.KeyCtrlLeft), "review all the PRs in https://github.com/example/demo/pulls (except 189 and 236) |as separate tasks"},
		{"word left across punctuation", esc('B'), "review all the PRs in https://github.com/example/demo/pulls (except 189 and |236) as separate tasks"},
		{"Option-Right as an Alt arrow", alt(tea.KeyRight), "review all the PRs in https://github.com/example/demo/pulls (except 189 and 236|) as separate tasks"},
		{"Option-Right as Esc f", esc('f'), "review all the PRs in https://github.com/example/demo/pulls (except 189 and 236) as| separate tasks"},
		{"Ctrl-Right", key(tea.KeyCtrlRight), "review all the PRs in https://github.com/example/demo/pulls (except 189 and 236) as separate| tasks"},
		{"Option-Backspace removes one word", alt(tea.KeyBackspace), "review all the PRs in https://github.com/example/demo/pulls (except 189 and 236) as | tasks"},
		{"Esc d removes the next word", esc('d'), "review all the PRs in https://github.com/example/demo/pulls (except 189 and 236) as |"},
		{"Ctrl-W removes text back to a space", key(tea.KeyCtrlW), "review all the PRs in https://github.com/example/demo/pulls (except 189 and 236) |"},
		{"Ctrl-W keeps a link as one word", key(tea.KeyCtrlW), "review all the PRs in https://github.com/example/demo/pulls (except 189 and |"},
		{"a different Alt key types nothing", esc('x'), "review all the PRs in https://github.com/example/demo/pulls (except 189 and |"},
		{"Ctrl-A", key(tea.KeyCtrlA), "|review all the PRs in https://github.com/example/demo/pulls (except 189 and "},
		{"Ctrl-F", key(tea.KeyCtrlF), "r|eview all the PRs in https://github.com/example/demo/pulls (except 189 and "},
		{"Ctrl-D removes the next character", key(tea.KeyCtrlD), "r|view all the PRs in https://github.com/example/demo/pulls (except 189 and "},
		{"Ctrl-B", key(tea.KeyCtrlB), "|rview all the PRs in https://github.com/example/demo/pulls (except 189 and "},
		{"Option-Delete removes the next word", alt(tea.KeyDelete), "| all the PRs in https://github.com/example/demo/pulls (except 189 and "},
		{"Ctrl-K removes the rest of the line", key(tea.KeyCtrlK), "|"},
	} {
		m.edit(step.key)
		if got := at(m); got != step.want {
			t.Fatalf("%s:\n got %q\nwant %q", step.name, got, step.want)
		}
	}
	// Ctrl-K stops at a line break, then removes the break.
	m.draft, m.draftCursor = "one\ntwo", 1
	m.edit(key(tea.KeyCtrlK))
	if at(m) != "o|\ntwo" {
		t.Fatal(at(m))
	}
	m.edit(key(tea.KeyCtrlK))
	if at(m) != "o|two" {
		t.Fatal(at(m))
	}
	// A typed letter with no Alt is text.
	m.edit(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("b")})
	if at(m) != "ob|two" {
		t.Fatal(at(m))
	}
}
