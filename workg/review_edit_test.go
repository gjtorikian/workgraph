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

func editableInbox(t *testing.T, last string) (*model, *atomic.Int32, *atomic.Int32) {
	t.Helper()
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	m := reviewInbox(t)
	i := &m.s.Issues[0]
	i.PR.Head = strings.Repeat("a", 40)
	i.Task.ReviewContext.Commit = i.PR.Head
	i.Actions = []string{"follow-up", "review-again", "review-edits"}
	original := "Review " + i.PR.URL
	m.detail = detail{Issue: *i, Description: original, Turns: []obj{{"input": original, "headSha": i.PR.Head, "output": "Review findings"}}, Result: "Review findings"}
	if last != "" {
		m.detail.Turns = append(m.detail.Turns, obj{"input": last, "headSha": i.PR.Head, "output": "Proposed patch", "editRequest": true})
		m.detail.Result = "Proposed patch"
	}
	target, url, head := i.Target, i.PR.URL, i.PR.Head
	d := m.detail
	snapshot := client.Snapshot{HostID: "local", Issues: []client.Issue{*i}}
	var previews, sends atomic.Int32
	connectTestHost(t, httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		enc := json.NewEncoder(w)
		if r.Method == "GET" && r.URL.Path == "/api/v1/meta" {
			enc.Encode(client.Meta{HostID: "local", APIMajor: 1, Commands: []string{"run", "review-edits", "follow-up"}})
			return
		}
		if r.Method == "GET" && r.URL.Path == "/api/v1/work" {
			enc.Encode(snapshot)
			return
		}
		if r.Method == "GET" && r.URL.Path == "/api/v1"+target.Path() {
			enc.Encode(d)
			return
		}
		var req obj
		if r.Method != "POST" || json.NewDecoder(r.Body).Decode(&req) != nil || req["hostId"] != "local" {
			t.Errorf("unexpected request %s %s", r.Method, r.URL)
			http.NotFound(w, r)
			return
		}
		switch r.URL.Path {
		case "/api/v1/follow-up-plans":
			intent := "work"
			switch req["instructions"] {
			case "can you push the suggested changes", "verify it, fix if needed and push":
				intent = "edit-push"
			case "how do I fix this?", "why did the check fail?":
				intent = "question"
			case "what would posting this look like?":
				intent = "draft-comment"
			case "the plan changed":
				target := target
				target.Version = "different"
				enc.Encode(followPlan{HostID: "local", Target: target, Intent: "work"})
				return
			case "bad answer":
				intent = "unknown"
			}
			enc.Encode(followPlan{HostID: "local", Target: target, Intent: intent})
		case "/api/v1/task-plans":
			previews.Add(1)
			source, _ := req["reviewTarget"].(obj)
			if len(req) != 3 || source["version"] != target.Version || source["issueId"] != target.IssueID || source["projectId"] != target.ProjectID || req["description"] == "" {
				t.Errorf("unexpected preview %v", req)
			}
			enc.Encode(taskPlans{HostID: "local", Choices: []taskChoice{{Location: "/source", Action: obj{"kind": "review-edits", "target": target, "headSha": head, "url": url, "instructions": req["description"], "workspaceVersion": "pinned"}}}})
		case "/api/v1/commands":
			sends.Add(1)
			a, _ := req["action"].(obj)
			switch a["kind"] {
			case "review-edits":
				if a["workspaceVersion"] != "pinned" || a["headSha"] != head || a["url"] != url {
					t.Errorf("unbound edit %v", req)
				}
				switch a["instructions"] {
				case "can you push the suggested changes":
					if a["pushReviewedHead"] != head {
						t.Errorf("missing push target %v", a)
					}
				case "fix that e2e test", "Handle all the MEDIUM/LOW work", "make the edits locally", "ok make the edits", "verify it, fix if needed and push":
					if a["pushReviewedHead"] != nil || a["operation"] != nil {
						t.Errorf("unexpected push target %v", a)
					}
				default:
					t.Errorf("unexpected instructions %v", a)
				}
			case "follow-up":
				if len(a) != 3 || a["instructions"] == "" {
					t.Errorf("bad question %v", a)
				}
			default:
				t.Errorf("unexpected command %v", req)
			}
			enc.Encode(obj{"hostId": "local", "commandId": req["commandId"], "state": "applied", "summary": "Queued", "results": []any{obj{"projectId": "tasks", "issueId": "t-new", "outcome": "queued"}}})
		default:
			t.Errorf("unexpected endpoint %s", r.URL)
			http.NotFound(w, r)
		}
	})))
	return m, &previews, &sends
}

func TestPushFromReviewReply(t *testing.T) {
	for _, request := range []string{"ok make the edits", "can you push the suggested changes", "make the edits locally"} {
		t.Run(request, func(t *testing.T) {
			m, previews, sends := editableInbox(t, "")
			cli.Meta.Capabilities = []string{"review-edit-push"}
			m.s.Issues[0].PR.HeadRepository = "author/fork"
			m.s.Issues[0].PR.HeadBranch = "fix/lists"
			press(m, "enter")
			press(m, "tab")
			press(m, request)
			if !strings.Contains(m.View(), "Interpret reply") {
				t.Fatal(m.View())
			}
			cmd := press(m, "enter")
			if cmd == nil {
				t.Fatal(m.View())
			}
			send := updateInbox(m, cmd())
			if request == "can you push the suggested changes" {
				if send != nil || m.busy || sends.Load() != 0 || m.editChoice == nil || !strings.Contains(m.View(), "Edit and push to author/fork:fix/lists") {
					t.Fatal(m.View())
				}
				send = press(m, "enter")
			}
			if send == nil || !m.busy || previews.Load() != 1 || sends.Load() != 0 {
				t.Fatal(m.View())
			}
			updateInbox(m, send())
			if sends.Load() != 1 || m.queuedRef != "tasks/t-new" {
				t.Fatal(m.View())
			}
		})
	}
}

func TestLocalPreviewNeverGrantsPushFromSavedText(t *testing.T) {
	m, _, sends := editableInbox(t, "ok make the edits")
	cli.Meta.Capabilities = []string{"review-edit-push"}
	updateInbox(m, press(m, "e")())
	if m.editChoice == nil || m.editChoice.Action["pushReviewedHead"] != nil || sends.Load() != 0 {
		t.Fatal(m.View())
	}
	m.editChoice.Action["pushReviewedHead"] = m.bound.PR.Head
	if press(m, "enter") != nil || m.busy {
		t.Fatal("accepted a push from a local preview")
	}
}

func TestLocalEditsFromSavedReview(t *testing.T) {
	m, previews, sends := editableInbox(t, "fix that e2e test")
	if !slices.Contains(m.menu(m.detail.Issue, true, false), "review-edits") || !strings.Contains(m.View(), "e Local edits") {
		t.Fatal(m.View())
	}
	m.w, m.h = 38, 18
	press(m, "enter")
	if s := ansi.Strip(m.View()); !strings.Contains(s, "Tab Ask") || !strings.Contains(s, "e Local edits") {
		t.Fatal(s)
	}
	press(m, "esc")
	cmd := press(m, "e")
	if cmd == nil || !m.busy || m.editChoice != nil || m.draft != "fix that e2e test" {
		t.Fatal(m.View())
	}
	updateInbox(m, cmd())
	if previews.Load() != 1 || sends.Load() != 0 || m.editChoice == nil {
		t.Fatal(m.View())
	}
	fits(t, *m)
	for _, width := range []int{38, 160} {
		m.w, m.h = width, 18
		s := strings.Join(strings.Fields(ansi.Strip(m.View())), " ")
		for _, want := range []string{"Start local edits?", "aaaaaaaa", "fix that e2e test", "/source", "No push or PR.", "Esc edit", "start edits"} {
			if !strings.Contains(s, want) {
				t.Fatalf("missing %s in %s", want, m.View())
			}
		}
	}
	if cmd := updateInbox(m, tea.KeyMsg{Type: tea.KeyEnter, Paste: true}); cmd != nil || m.busy {
		t.Fatal("pasted Enter submitted edits")
	}
	press(m, "esc")
	if !m.inline() || m.draft != "fix that e2e test" {
		t.Fatal(m.View())
	}
	press(m, "esc")
	if m.section != "inbox" || m.draft != "" || sends.Load() != 0 {
		t.Fatal(m.View())
	}
	updateInbox(m, press(m, "e")())
	updateInbox(m, press(m, "enter")())
	if previews.Load() != 2 || sends.Load() != 1 || m.queuedRef != "tasks/t-new" || m.section != "inbox" {
		t.Fatal(m.View())
	}
	m.s.Issues = append(m.s.Issues, client.Issue{Target: client.Target{ProjectID: "tasks", IssueID: "t-new", Version: "v1"}, State: "working", Status: "in_progress", Task: &client.Task{Mode: "workflow", State: "working"}, Title: "Edit test"})
	updateInbox(m, refresh{s: m.s})
	if m.selected != "tasks/t-new" || m.queuedRef != "" || strings.Contains(m.notice, "queued") {
		t.Fatal(m.selected, m.notice)
	}
}

func TestScopedEditFromReviewReply(t *testing.T) {
	m, previews, sends := editableInbox(t, "")
	const request = "Handle all the MEDIUM/LOW work"
	press(m, "enter")
	press(m, "tab")
	press(m, request)
	if !strings.Contains(m.View(), "Interpret reply") {
		t.Fatal(m.View())
	}
	if cmd := updateInbox(m, tea.KeyMsg{Type: tea.KeyEnter, Paste: true}); cmd != nil || m.busy {
		t.Fatal("pasted Enter started a review edit")
	}
	preflight := press(m, "enter")
	if preflight == nil || !m.busy || press(m, "enter") != nil {
		t.Fatal("Enter should start one preflight")
	}
	start := updateInbox(m, preflight())
	if previews.Load() != 1 || sends.Load() != 0 || m.editChoice != nil || !m.busy || start == nil || press(m, "enter") != nil {
		t.Fatal(m.View())
	}
	updateInbox(m, start())
	if sends.Load() != 1 || m.queuedRef != "tasks/t-new" {
		t.Fatal(m.View())
	}
}

func TestDirectLocalEditAbortsIfPRMoves(t *testing.T) {
	m, _, sends := editableInbox(t, "")
	press(m, "enter")
	press(m, "tab")
	press(m, "Handle all the MEDIUM/LOW work")
	ready := press(m, "enter")()
	m.s.Issues[0].PR.Changed = true
	if cmd := updateInbox(m, ready); cmd != nil || m.busy || m.editChoice != nil || sends.Load() != 0 || !strings.Contains(m.notice, "changed") {
		t.Fatal(m.View())
	}
}

func TestDuplicateEditSelectsExistingDecision(t *testing.T) {
	m, _, _ := editableInbox(t, "")
	m.bound = m.s.Issues[0]
	m.section, m.editing, m.busy = "compose", "review-edits", true
	updateInbox(m, sent{r: obj{"state": "applied", "summary": "Already requested.", "results": []any{obj{"projectId": "tasks", "issueId": "t-existing", "outcome": "existing"}}}})
	if m.queuedRef != "tasks/t-existing" || strings.Contains(m.notice, "queued") {
		t.Fatal(m.queuedRef, m.notice)
	}
	m.s.Issues = append(m.s.Issues, client.Issue{Target: client.Target{ProjectID: "tasks", IssueID: "t-existing", Version: "v1"}, Status: "blocked", Task: &client.Task{Mode: "workflow", State: "decision"}})
	updateInbox(m, refresh{s: m.s})
	if m.selected != "tasks/t-existing" || m.queuedRef != "" {
		t.Fatal(m.selected, m.queuedRef)
	}
}

func TestReviewRepliesSeparateEditsFromQuestionsAndDrafts(t *testing.T) {
	for _, request := range []string{"how do I fix this?", "what would posting this look like?", "the plan changed", "bad answer"} {
		m, previews, sends := editableInbox(t, "")
		press(m, "enter")
		press(m, "tab")
		press(m, request)
		cmd := updateInbox(m, press(m, "enter")())
		if previews.Load() != 0 || sends.Load() != 0 || m.editChoice != nil {
			t.Fatal(m.View())
		}
		if request == "how do I fix this?" || request == "what would posting this look like?" {
			if cmd == nil {
				t.Fatal(m.View())
			}
			updateInbox(m, cmd())
			if sends.Load() != 1 {
				t.Fatal(m.View())
			}
		} else if cmd != nil || m.busy || m.draft != request || m.notice == "" {
			t.Fatal("planner error changed the card", m.View())
		}
	}
}

func TestReviewEditPreviewInvalidatedOnChange(t *testing.T) {
	m, _, sends := editableInbox(t, "fix that e2e test")
	m.detail.Turns[1]["editRequest"] = false
	if priorEditRequest(m.detail.Issue, m.detail) != "" {
		t.Fatal("unclassified history was reused as edits")
	}
	m.detail.Turns[1]["editRequest"] = true
	m.detail.Turns[1]["headSha"] = strings.Repeat("b", 40)
	if priorEditRequest(m.detail.Issue, m.detail) != "" {
		t.Fatal("used feedback on another commit")
	}
	m.detail.Turns[1]["headSha"] = m.detail.Issue.PR.Head
	preview := press(m, "e")()
	m.s.Issues[0].PR.Changed = true
	updateInbox(m, preview)
	if m.busy || m.editChoice != nil || !strings.Contains(m.notice, "changed") {
		t.Fatal(m.View())
	}
	m.s.Issues[0].PR.Changed = false
	updateInbox(m, press(m, "enter")())
	if m.editChoice == nil {
		t.Fatal(m.View())
	}
	m.s.Issues[0].Target.Version = "v2"
	updateInbox(m, refresh{s: m.s})
	if m.editChoice != nil || m.draft != "fix that e2e test" || press(m, "enter") != nil || sends.Load() != 0 {
		t.Fatal(m.View())
	}
}

func TestReviewEditsUnavailableOnPatchOnlyOrOlderHosts(t *testing.T) {
	m, previews, sends := editableInbox(t, "")
	i := m.s.Issues[0]
	// The review can have read the PR base. The host fetches the head for
	// the edit, so the operator does not have to.
	i.Task.ReviewContext.Kind = "base"
	if !canEditReview(i) || editUnavailable(i) == "Fetch the PR head in the named checkout and start a new review." {
		t.Fatal("a review of the PR base must allow edits")
	}
	context := i.Task.ReviewContext
	i.Task.ReviewContext = nil
	if canEditReview(i) || !strings.Contains(editUnavailable(i), "Start a new review") {
		t.Fatal("no source commit")
	}
	i.Task.ReviewContext = context
	i.Task.ReviewContext.Kind = "head"
	i.Task.Paths = nil
	if canEditReview(i) {
		t.Fatal("patch only")
	}
	i.Task.Paths = []string{"/source"}
	cli.Meta.Commands = []string{"follow-up"}
	if hasLocalEdits(i) {
		t.Fatal("host lacks preview")
	}
	press(m, "enter")
	press(m, "tab")
	press(m, "fix that e2e test")
	if cmd := updateInbox(m, press(m, "enter")()); cmd != nil || previews.Load() != 0 || sends.Load() != 0 || !strings.Contains(m.notice, "Read-only") {
		t.Fatal(m.View())
	}
}

func TestRunningTaskPreviewReplacesRawFileDump(t *testing.T) {
	m, _, _ := editableInbox(t, "fix that e2e test")
	i := &m.s.Issues[0]
	i.Task.State = "working"
	i.Status, i.State, i.Attention, i.Actions = "in_progress", "working", nil, []string{"halt"}
	m.s.AsOf = "2026-12-16T16:16:41Z"
	i.Current = obj{"role": "agent", "state": "working", "summary": strings.Repeat("493: const getSnippetsFromChild ", 200), "startedAt": "2026-12-16T16:15:31Z", "lastActivityAt": "2026-12-16T16:16:38Z", "toolCalls": float64(34), "lastTool": "repo_read"}
	m.detail.Issue = *i
	s := ansi.Strip(m.View())
	for _, want := range []string{"Current request", "fix that e2e test", "Read-only review", "3s ago", "repo_read", "34 calls", "cannot edit files"} {
		if !strings.Contains(s, want) {
			t.Fatalf("%s missing from %s", want, s)
		}
	}
	if strings.Contains(s, "getSnippetsFromChild") || strings.Contains(s, "Proposed patch") {
		t.Fatal(s)
	}
}

func TestFixUsesSameReviewPreviewInShell(t *testing.T) {
	m, previews, sends := editableInbox(t, "fix that e2e test")
	saved := opt
	t.Cleanup(func() { opt = saved })
	opt.json, opt.preview = true, true
	ref := m.selected
	if err := write("fix", []string{ref}); err != nil || sends.Load() != 0 || previews.Load() != 1 {
		t.Fatal(err)
	}
	if err := write("fix", []string{ref, "fix some other test"}); err != nil || sends.Load() != 0 || previews.Load() != 2 {
		t.Fatal(err)
	}
	if err := write("follow", []string{ref, "Handle all the MEDIUM/LOW work"}); err != nil || sends.Load() != 0 || previews.Load() != 3 {
		t.Fatal(err)
	}
	if err := write("follow", []string{ref, "why did the check fail?"}); err != nil || sends.Load() != 0 || previews.Load() != 3 {
		t.Fatal(err)
	}
	// A command starts the work with no question, in a script too.
	opt.preview = false
	if err := write("follow", []string{ref, "fix that e2e test"}); err != nil || sends.Load() != 1 || previews.Load() != 4 {
		t.Fatal(err)
	}
	if err := write("fix", []string{ref}); err != nil || sends.Load() != 2 || previews.Load() != 5 {
		t.Fatal(err)
	}
	if err := write("follow", []string{ref, "verify it, fix if needed and push"}); err != nil || sends.Load() != 3 || previews.Load() != 6 {
		t.Fatal(err)
	}
}

func TestReviewEditsFollowPendingSelection(t *testing.T) {
	m, previews, sends := editableInbox(t, "fix that e2e test")
	m.detail = detail{}
	cmd := updateInbox(m, m.Init()())
	if press(m, "e") != nil || !m.busy || m.editPrefill == nil {
		t.Fatal("expected to reuse the pending read")
	}
	cmd = updateInbox(m, cmd())
	if cmd == nil || m.draft != "fix that e2e test" {
		t.Fatal(m.View())
	}
	updateInbox(m, cmd())
	if m.editChoice == nil || previews.Load() != 1 || sends.Load() != 0 {
		t.Fatal(m.View())
	}
}

func TestReviewEditsPageLongRequestOnPhone(t *testing.T) {
	m, _, sends := editableInbox(t, "fix "+strings.Repeat("test details ", 68))
	m.w, m.h = 38, 18
	updateInbox(m, press(m, "e")())
	if !strings.Contains(m.View(), "Space page") {
		t.Fatal(m.View())
	}
	press(m, "G")
	if !strings.Contains(ansi.Strip(m.View()), "No push or PR.") || m.scroll == 0 {
		t.Fatal(m.View())
	}
	press(m, "esc")
	if m.scroll != 0 || m.editChoice != nil || sends.Load() != 0 {
		t.Fatal(m.View())
	}
}

func TestProjectReviewOffersLocalWorkOrReadOnlyReply(t *testing.T) {
	for _, key := range []string{"tab", "f", "e"} {
		m := reviewInbox(t)
		i := &m.s.Issues[0]
		i.Target.ProjectID = "docs"
		i.Task = nil
		i.Actions = []string{"follow-up", "review", "review-again"}
		m.selected = i.Target.Ref()
		m.detail = detail{Issue: *i, Review: "Fix typo"}
		if key == "tab" {
			press(m, "enter")
		}
		press(m, key)
		press(m, "fix the test")
		if key != "e" {
			if !m.feedback || !strings.Contains(m.View(), "Interpret reply") || press(m, "enter") == nil || !m.busy || m.editChoice != nil {
				t.Fatal(m.View())
			}
			continue
		}
		if !strings.Contains(m.View(), "Preview edits") {
			t.Fatal(m.View())
		}
		if cmd := press(m, "enter"); cmd != nil || m.editChoice == nil || m.busy || !strings.Contains(m.View(), "Project worktree") || !m.validEdit(*i) {
			t.Fatal(m.View())
		}
		if m.editChoice.Action["kind"] != "follow-up" || m.editChoice.Action["target"] != i.Target || m.editChoice.Action["instructions"] != "fix the test" {
			t.Fatal(m.editChoice)
		}
		press(m, "esc")
		if m.draft != "fix the test" || !m.inline() {
			t.Fatal(m.View())
		}
	}
}

func TestReviewFollowupReceiptClearsAsSoonAsItsRevisionAppears(t *testing.T) {
	m, _, _ := editableInbox(t, "")
	m.bound = m.s.Issues[0]
	m.section, m.editing, m.busy = "compose", "follow-up", true
	updateInbox(m, sent{r: obj{"state": "applied", "summary": "Task queued", "results": []any{obj{"projectId": "tasks", "issueId": m.bound.Target.IssueID, "outcome": "queued"}}}})
	updateInbox(m, refresh{s: m.s})
	if m.queuedRef != m.selected || !strings.Contains(m.notice, "queued") {
		t.Fatal("receipt disappeared while preview was stale")
	}
	i := &m.s.Issues[0]
	i.Target.Version = "v2"
	i.Task.State = "working"
	i.Status, i.State, i.Attention, i.Actions = "in_progress", "working", nil, []string{"halt"}
	i.Current = obj{"state": "queued"}
	updateInbox(m, refresh{s: m.s})
	text := ansi.Strip(m.View())
	if m.notice != "" || m.queuedRef != "" || strings.Contains(text, "Task queued") || !strings.Contains(text, "Fetching the PR") || humanState(*i) != "fetching PR" {
		t.Fatal(text)
	}
}

func TestReviewAndItsEditsStayLinkedByIDAndHead(t *testing.T) {
	m, previews, sends := editableInbox(t, "address those findings")
	review := m.s.Issues[0]
	edit := func(id string) client.Issue {
		return client.Issue{
			Title: "Edited guide", Target: client.Target{ProjectID: "tasks", IssueID: id, Version: "v1"},
			Task:      &client.Task{State: "verified", Mode: "workflow", EditSource: &client.EditSource{IssueID: review.Target.IssueID, Head: review.PR.Head}},
			Attention: &client.Attention{Kind: "verified"}, Status: "open", State: "ready",
		}
	}
	first := edit("t-first")
	closed := edit("t-closed")
	closed.Status = "closed"
	other := edit("t-another")
	other.Task.EditSource.IssueID = "t-unrelated"
	old := edit("t-archival")
	old.Task.EditSource.Head = strings.Repeat("f", 40)
	m.s.Issues = append(m.s.Issues, other, old, closed, first)
	if body := ansi.Strip(strings.Join(m.issueBody(review, 38), "\n")); !strings.Contains(body, "excludes local edits") {
		t.Fatal(body)
	}
	if body := ansi.Strip(strings.Join(m.issueBody(review, 25), "\n")); !strings.Contains(body, "PR review only") {
		t.Fatal(body)
	}
	for _, w := range []int{38, 98, 176} {
		m.w, m.h = w, 21
		view := ansi.Strip(m.View())
		if !strings.Contains(view, "e View edits") || !strings.Contains(view, "verified locally") {
			t.Fatal(view)
		}
		fits(t, *m)
	}
	if cmd := press(m, "e"); cmd == nil || m.selected != first.Target.Ref() || m.section != "issue" || m.busy || m.editChoice != nil {
		t.Fatal(m.View())
	}
	if !strings.Contains(ansi.Strip(m.View()), "e Original review") {
		t.Fatal(m.View())
	}
	if text := (detail{Issue: first}).text(); !strings.Contains(text, "workg show "+review.Target.Ref()) {
		t.Fatal(text)
	}
	press(m, "e")
	if m.selected != review.Target.Ref() || previews.Load() != 0 || sends.Load() != 0 {
		t.Fatal(m.View())
	}
	if _, label := m.linkedCard(old); label != "" {
		t.Fatal("linked old edit to a new review")
	}
	m.s.Issues = append(m.s.Issues, edit("t-second"))
	press(m, "e")
	press(m, "e")
	if m.selected != "tasks/t-second" {
		t.Fatal(m.View())
	}
	press(m, "e")
	if m.selected != review.Target.Ref() {
		t.Fatal(m.View())
	}
	m.s.Issues[0].PR.Head = strings.Repeat("b", 40)
	if _, label := m.linkedCard(m.s.Issues[0]); label != "" {
		t.Fatal("reused edits from a different head")
	}
	if m.pending != nil {
		m.pending.cancel()
	}
}

func TestSavedDiffKeepsArchivedEditsDistinctFromRequests(t *testing.T) {
	m, previews, sends := editableInbox(t, "address those findings")
	review := m.s.Issues[0]
	makeEdit := func(id, head, state string) client.Issue {
		return client.Issue{
			Title: "Edit sample docs", Status: "closed", State: "done",
			Target:  client.Target{ProjectID: "tasks", IssueID: id, Version: "v3"},
			Task:    &client.Task{State: state, Mode: "workflow", EditSource: &client.EditSource{IssueID: review.Target.IssueID, Head: head}},
			Actions: []string{"follow-up"},
		}
	}
	archived := makeEdit("t-original", review.PR.Head, "verified")
	halts := makeEdit("t-extra", review.PR.Head, "halted")
	other := makeEdit("t-other", review.PR.Head, "verified")
	other.Task.EditSource.IssueID = "t-unrelated"
	m.s.Issues = append(m.s.Issues, makeEdit("t-old", strings.Repeat("8", 40), "verified"), halts, other)
	if _, ok := m.savedEdit(review); ok {
		t.Fatal("stopped or unrelated edit chosen")
	}
	if body := ansi.Strip(strings.Join(m.issueBody(review, 38), "\n")); strings.Contains(body, "excludes local edits") {
		t.Fatal(body)
	}
	m.s.Issues = append(m.s.Issues, archived)
	if saved, ok := m.savedEdit(review); !ok || saved.Target != archived.Target {
		t.Fatal(saved)
	}
	if body := ansi.Strip(strings.Join(m.issueBody(review, 38), "\n")); !strings.Contains(body, "excludes local edits") || !strings.Contains(body, "Proposed patch") {
		t.Fatal(body)
	}
	if _, label := m.linkedCard(review); label != "" {
		t.Fatal("archived edits appeared as active work")
	}
	m.w, m.h = 38, 21
	if screen := ansi.Strip(m.View()); !strings.Contains(screen, "v  Saved diff in Archive") || !strings.Contains(screen, "t-original") || !strings.Contains(screen, "e Saved edit") {
		t.Fatal(screen)
	}
	fits(t, *m)
	if !slices.Contains(m.menu(review, true, false), "review-edits") {
		t.Fatal("missing explicit new edit action")
	}
	// The old instruction is already fulfilled. Starting over via the
	// menu must require the operator to provide a new instruction.
	fresh := *m
	if cmd := fresh.action("review-edits"); cmd != nil || fresh.editing != "review-edits" || fresh.draft != "" || fresh.busy {
		t.Fatal(fresh.View())
	}
	for _, section := range []string{"issue", "inbox"} {
		view := *m
		view.section, view.archive, view.query = section, false, review.Target.IssueID
		if !strings.Contains(ansi.Strip(view.View()), "e Saved edit") {
			t.Fatal(view.View())
		}
		if cmd := press(&view, "e"); cmd == nil || !view.archive || view.selected != archived.Target.Ref() || view.editing != "" || view.busy || view.query != "" {
			t.Fatal(view.View())
		}
		press(&view, "e")
		if view.selected != review.Target.Ref() || previews.Load() != 0 || sends.Load() != 0 {
			t.Fatal(view.View())
		}
		if view.pending != nil {
			view.pending.cancel()
		}
	}
	second := makeEdit("t-second", review.PR.Head, "verified")
	m.s.Issues = append(m.s.Issues, second)
	if _, ok := m.savedEdit(review); ok {
		t.Fatal("ambiguous diff chosen")
	}
	second.Status, second.State, second.Task.State = "in_progress", "working", "working"
	m.s.Issues[len(m.s.Issues)-1] = second
	if _, ok := m.savedEdit(review); ok {
		t.Fatal("archived edits displaced current work")
	}
	m.s.Issues = m.s.Issues[:len(m.s.Issues)-1]
	m.s.Issues[0].PR.Changed = true
	if _, ok := m.savedEdit(review); ok {
		t.Fatal("obsolete local diff offered for a newer GitHub commit")
	}
	m.s.Issues[0].PR.Changed = false
	if cmd := press(m, "v"); cmd == nil || !m.archive || m.selected != archived.Target.Ref() || !m.busy {
		t.Fatal(m.View())
	}
	updateInbox(m, diffPreview{data: localDiff{Target: archived.Target, Diff: "+verified patch"}})
	if screen := ansi.Strip(m.View()); m.section != "diff" || !strings.Contains(screen, "+verified patch") || strings.Contains(screen, "make PR") {
		t.Fatal(screen)
	}
	press(m, "esc")
	press(m, "e")
	if m.selected != review.Target.Ref() || previews.Load() != 0 || sends.Load() != 0 {
		t.Fatal(m.View())
	}
	if m.pending != nil {
		m.pending.cancel()
	}
}

func TestInspectedPullReferencePreview(t *testing.T) {
	m, _, _ := editableInbox(t, "")
	i := m.detail.Issue
	i.Task.ReviewContext = nil
	i.Task.InspectedPull = true
	m.bound = i
	m.draft = "fix these, check ~/other and push"
	c, err := reviewEditChoice(i, m.draft)
	if err != nil {
		t.Fatal(err)
	}
	ref := obj{"path": "~/other", "commit": strings.Repeat("b", 40)}
	c.Action["references"] = []any{ref}
	if !matchesEdit(c, i, m.draft) {
		t.Fatal(c)
	}
	for _, title := range []string{"", "Edit and push after checks and review"} {
		c.confirm = title
		m.editChoice = &c
		if text := strings.Join(m.editPreviewLines(100), "\n"); !strings.Contains(text, "Read-only reference · ~/other · bbbbbbbbbbbb") {
			t.Fatal(text)
		}
	}
	ref["path"] = "~/extra"
	if matchesEdit(c, i, m.draft) {
		t.Fatal("unexpected reference accepted")
	}
}

func TestConfirmPullActionsFromDeliveredFollowUp(t *testing.T) {
	m := phone(t)
	head := strings.Repeat("a", 40)
	url := "https://github.com/example/demo/pull/91"
	request := `if greptile is 5/5 and ci is green cannyou merge this ? add the text "thanks!" as a comment`
	i := client.Issue{Target: client.Target{ProjectID: "demo", IssueID: "change", Version: "v1"}, Status: "closed", State: "done", Title: "Review PR #91",
		Actions: []string{"delete", "follow-up"}, PR: &client.PR{URL: url, Head: head, State: "OPEN"}, Attention: &client.Attention{Kind: "delivered", Summary: "GitHub · checks passing"}}
	m.s = client.Snapshot{HostID: "local", Issues: []client.Issue{i}}
	m.w, m.h = 75, 26
	m.selected = i.Target.Ref()
	proposal := pullProposal{ID: client.UUID(), URL: url, Head: head, Confirmation: "Greptile 5/5\nAll GitHub checks passing (3)\n1. Approve if still needed\n2. Merge using squash\n3. Post comment \"thanks!\""}
	var sent atomic.Value
	connectTestHost(t, httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		enc := json.NewEncoder(w)
		var req obj
		if r.Method == "POST" {
			json.NewDecoder(r.Body).Decode(&req)
		}
		switch r.URL.Path {
		case "/api/v1/meta":
			enc.Encode(client.Meta{HostID: "local", APIMajor: 1, Commands: []string{"follow-up", "pr-actions"}})
		case "/api/v1/follow-up-plans":
			if req["instructions"] != request || r.Header.Get("X-Workgraph-Features") != "pr-actions" {
				t.Error(req, "missing GitHub preview support")
			}
			enc.Encode(followPlan{HostID: "local", Target: i.Target, Intent: "pr-actions", Proposal: &proposal})
		case "/api/v1/commands":
			sent.Store(req["action"])
			enc.Encode(obj{"hostId": "local", "commandId": req["commandId"], "state": "applied", "summary": "merged, commented", "results": []any{}, "warnings": []string{}})
		default:
			t.Errorf("unexpected request %s", r.URL.Path)
		}
	})))
	press(m, "f")
	press(m, request)
	preview := func() {
		cmd := press(m, "enter")
		if cmd == nil || updateInbox(m, cmd()) != nil || m.editChoice == nil || sent.Load() != nil || m.editChoice.Action["confirmed"] != nil {
			t.Fatal(m.notice, m.section, m.draft, m.editChoice, sent.Load())
		}
		view := ansi.Strip(m.View())
		for _, part := range []string{"Greptile 5/5", "checks passing", "Approve", "Merge using squash", `Post comment "thanks!"`, head[:12]} {
			if !strings.Contains(view, part) {
				t.Fatal(part, view)
			}
		}
		fits(t, *m)
	}
	preview()
	press(m, "esc")
	if m.draft != request || m.editChoice != nil || sent.Load() != nil {
		t.Fatal("cancel did not preserve the request")
	}
	preview()
	m.s.Issues[0].PR.Changed = true
	if press(m, "enter") != nil || sent.Load() != nil || m.editChoice != nil {
		t.Fatal("sent stale preview")
	}
	m.s.Issues[0].PR.Changed = false
	preview()
	cmd := press(m, "enter")
	if cmd == nil || !m.busy || press(m, "enter") != nil {
		t.Fatal("expected one submission")
	}
	updateInbox(m, cmd())
	action := sent.Load().(obj)
	if action["kind"] != "pr-actions" || action["confirmed"] != true || action["instructions"] != request || action["proposal"].(obj)["id"] != proposal.ID {
		t.Fatal(action)
	}
}
