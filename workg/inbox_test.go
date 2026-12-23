package main

import (
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
	"github.com/gjtorikian/workgraph/workg/client"
	"slices"
	"strings"
	"testing"
)

func phone(t *testing.T) *model {
	t.Helper()
	old := cli
	t.Cleanup(func() { cli = old })
	cli = &client.Client{Meta: client.Meta{HostID: "host-a", Commands: []string{"run", "answer", "review-again", "follow-up"}, Capabilities: []string{"brief"}}}
	s := demo()
	s.Demo = false
	m := &model{section: "inbox", s: s, w: 38, h: 18}
	m.selectFirst()
	return m
}
func press(m *model, key string) tea.Cmd {
	var msg tea.Msg
	switch key {
	case "tab":
		msg = tea.KeyMsg{Type: tea.KeyTab}
	case "esc":
		msg = tea.KeyMsg{Type: tea.KeyEsc}
	case "left":
		msg = tea.KeyMsg{Type: tea.KeyLeft}
	case "enter":
		msg = tea.KeyMsg{Type: tea.KeyEnter}
	default:
		msg = tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(key)}
	}
	n, cmd := m.Update(msg)
	*m = n.(model)
	return cmd
}
func fits(t *testing.T, m model) {
	t.Helper()
	for _, w := range []int{24, 32, 38, 55, 100, 135} {
		for _, h := range []int{10, 18, 30} {
			m.w = w
			m.h = h
			lines := strings.Split(m.View(), "\n")
			if len(lines) != h {
				t.Fatalf("%dx%d %s height %d", w, h, m.section, len(lines))
			}
			for _, l := range lines {
				if ansi.StringWidth(l) > w {
					t.Fatalf("%dx%d %s overflows %q", w, h, m.section, l)
				}
			}
		}
	}
}
func TestInboxContextAtPhoneWidth(t *testing.T) {
	m := phone(t)
	view := m.View()
	if !strings.Contains(view, "Needs you") || !strings.Contains(view, "1 working") || strings.Contains(view, "Working · 1") || !strings.Contains(view, "New task") || strings.Contains(view, "Old merged") {
		t.Fatal(view)
	}
	t.Log("\n" + view)
	fits(t, *m)
	press(m, "?")
	if !slices.Equal(m.actions, []string{"inspect", "answer", "supervisor", "more"}) {
		t.Fatal(m.actions)
	}
	press(m, "esc")
	press(m, "enter")
	if !strings.Contains(m.View(), "Answer this question") {
		t.Fatal(m.View())
	}
	press(m, "tab")
	press(m, "👋é")
	press(m, "left")
	press(m, "hello")
	if !strings.Contains(m.View(), "Keep v1") || m.draft != "👋helloé" {
		t.Fatalf("%s\n%s", m.draft, m.View())
	}
	fits(t, *m)
	press(m, "esc")
	press(m, "esc")
	press(m, "j")
	press(m, "enter")
	m.detail = detail{Issue: m.s.Issues[1], Review: "Check the v1 example."}
	if !strings.Contains(m.View(), "Tab Ask") || !strings.Contains(m.View(), "e Local edits") {
		t.Fatal(m.View())
	}
	press(m, "tab")
	press(m, "Look at the old API too")
	if !m.feedback || m.editing != "review-again" || !strings.Contains(m.View(), "Check the v1 example.") {
		t.Fatal(m.View())
	}
	t.Log("\n" + m.View())
	fits(t, *m)
	m.s.Issues[1].Target.Version = "new-head"
	if press(m, "enter") != nil || !strings.Contains(m.notice, "changed") {
		t.Fatal(m.View())
	}
}

func TestInboxShowsQueuedEditInPlaceOfOriginalReview(t *testing.T) {
	m := reviewInbox(t)
	result, review := m.s.Issues[0], m.s.Issues[1]
	review.Attention, review.Status, review.State, review.Task.State = nil, "in_progress", "working", "working"
	review.Current = obj{"state": "queued", "role": "agent"}
	edit := client.Issue{
		Target: client.Target{ProjectID: "tasks", IssueID: "t-edit"},
		Title:  "Edit " + result.PR.URL + " · address those findings", State: "ready", Status: "in_progress",
		Task: &client.Task{Mode: "workflow", State: "queued", QueuePosition: 1,
			EditSource: &client.EditSource{IssueID: result.Target.IssueID, Head: result.PR.Head}},
	}
	working := client.Issue{Title: "Write docs", Target: client.Target{ProjectID: "project", IssueID: "worker"}, State: "working"}
	blocked := client.Issue{Title: "Which branch?", Target: client.Target{ProjectID: "project", IssueID: "ask"}, Attention: &client.Attention{Kind: "decision"}}
	m.s.Issues = []client.Issue{edit, working, review, result, blocked}
	var got []string
	for _, i := range m.rows() {
		got = append(got, group(i))
	}
	if !slices.Equal(got, []string{"Needs you", "Reviewing", "Working", "Queued"}) {
		t.Fatal(got)
	}
	if title := m.inboxHeading(120); title != "Inbox · 1 need you · 1 reviewing · 1 working · 1 queued" {
		t.Fatal(title)
	}
	text := inbox(m.s)
	if strings.Contains(text, result.Target.Ref()) || strings.Contains(text, "review ready") {
		t.Fatal(text)
	}
	for _, fragment := range []string{"Needs you\n", "Reviewing\n", "Working\n", "Queued\n", "queued #1"} {
		if !strings.Contains(text, fragment) {
			t.Errorf("missing %q in %s", fragment, text)
		}
	}
	if humanState(result) != "review ready" || group(review) != "Reviewing" {
		t.Fatal(text)
	}
	m.attention = true
	if rows := m.rows(); len(rows) != 1 || rows[0].Target != blocked.Target {
		t.Fatal(rows)
	}
	m.attention = false
	m.s.Issues = []client.Issue{result, working, edit}
	m.selectFirst()
	if title := m.inboxHeading(38); title != "Inbox · 1 working · 1 queued" || m.selected != edit.Target.Ref() {
		t.Fatal(title)
	}
	for _, w := range []int{38, 110, 170} {
		m.w, m.h = w, 30
		screen := ansi.Strip(m.View())
		if strings.Contains(screen, "Needs you") || strings.Contains(screen, "Ready · 1") || !strings.Contains(screen, "Queued · 1") {
			t.Fatal(screen)
		}
	}
	fits(t, *m)
}

func TestInboxReviewReturnsWhenEditingFinishes(t *testing.T) {
	m := reviewInbox(t)
	review := m.s.Issues[0]
	edit := client.Issue{
		Target: client.Target{ProjectID: "tasks", IssueID: "t-edit"},
		Title:  "Edit " + review.PR.URL, State: "working", Status: "in_progress",
		Task: &client.Task{Mode: "workflow", State: "working",
			EditSource: &client.EditSource{IssueID: review.Target.IssueID, Head: review.PR.Head}},
	}
	m.s.Issues = append(m.s.Issues, edit)
	updateInbox(m, refresh{s: m.s})
	if rows := m.rows(); len(rows) != 2 || m.selected != edit.Target.Ref() || rows[0].Target != m.s.Issues[1].Target {
		t.Fatal(m.View())
	}
	press(m, "e")
	if m.selected != review.Target.Ref() || m.section != "issue" {
		t.Fatal(m.View())
	}
	press(m, "esc")
	if m.selected != edit.Target.Ref() {
		t.Fatal(m.View())
	}
	if m.pending != nil {
		m.pending.cancel()
	}
	m.query = review.Target.Ref()
	if rows := m.rows(); len(rows) != 1 || rows[0].Target != review.Target {
		t.Fatal(rows)
	}
	m.query, m.archive = "", true
	if len(m.rows()) != 3 {
		t.Fatal("missing review in full list")
	}
	m.archive = false
	review.PR.Changed = true
	if len(m.rows()) != 3 || group(review) != "Needs you" {
		t.Fatal("new commits hidden")
	}
	review.PR.Changed = false
	edit.Task.EditSource.Head = "another-commit"
	if len(m.rows()) != 3 {
		t.Fatal("grouped different commits")
	}
	edit.Task.EditSource.Head = review.PR.Head
	edit.Task.State = "decision"
	m.s.Issues[2].Attention = &client.Attention{Kind: "decision"}
	if rows := m.rows(); len(rows) != 2 || rows[0].Target != edit.Target || group(rows[0]) != "Needs you" {
		t.Fatal(rows)
	}
	edit.Task.State = "verified"
	m.s.Issues[2].Attention = &client.Attention{Kind: "verified"}
	m.s.Issues[2].Status, m.s.Issues[2].State = "open", "ready"
	if title := m.inboxHeading(80); title != "Inbox · 3 ready" || len(m.rows()) != 3 || !strings.Contains(inbox(m.s), review.Target.Ref()) {
		t.Fatal(title)
	}
	edit.Task.State = "delivered"
	edit.Attention = &client.Attention{Kind: "delivered"}
	edit.PR = &client.PR{URL: review.PR.URL, Head: "new-commit", State: "OPEN"}
	if humanState(edit) != "pushed" || !hasLocalDiff(edit) || strings.Contains((detail{Issue: edit}).text(), "workg push ") {
		t.Fatal("pushed edit must retain its diff without offering to push again")
	}
}

func TestInboxLifecycleGroups(t *testing.T) {
	verify := "verifying"
	for _, tc := range []struct {
		i    client.Issue
		want string
	}{
		{client.Issue{State: "ready"}, "Queued"},
		{client.Issue{State: "reviewing", Attention: &client.Attention{Kind: "plan"}}, "Needs you"},
		{client.Issue{State: "working", Phase: &verify}, "Reviewing"},
		{client.Issue{State: "reviewing", Current: obj{"state": "succeeded"}}, "Reviewing"},
		{client.Issue{State: "working", Task: &client.Task{State: "working", Mode: "workflow"}, Current: obj{"role": "reviewer", "state": "quiet"}}, "Reviewing"},
		{client.Issue{State: "working", Task: &client.Task{State: "working", Mode: "inspect"}}, "Working"},
		{client.Issue{State: "done", Attention: &client.Attention{Kind: "review-ready"}}, "Ready"},
		{client.Issue{State: "done", Attention: &client.Attention{Kind: "delivered"}, PR: &client.PR{State: "OPEN", Changed: true}}, "Needs you"},
		{client.Issue{State: "ready", Attention: &client.Attention{Kind: "verified"}}, "Ready"},
		{client.Issue{State: "done", Task: &client.Task{State: "verified"}}, "Archive"},
	} {
		if got := group(tc.i); got != tc.want {
			t.Errorf("%+v in %s, want %s", tc.i, got, tc.want)
		}
	}
}

func TestWorkflowPhaseWinsBetweenWorkers(t *testing.T) {
	i := client.Issue{
		Target: client.Target{ProjectID: "tasks", IssueID: "t-docs"},
		Status: "in_progress", State: "working",
		Task:    &client.Task{State: "working", Mode: "workflow"},
		Current: obj{"role": "implementer", "state": "succeeded"},
	}
	if humanState(i) != "working" || group(i) != "Working" {
		t.Fatal("a finished worker marked a live task successful")
	}
	for _, step := range []struct{ phase, previous, section string }{
		{"implementing", "planner", "Working"},
		{"reviewing", "implementer", "Reviewing"},
		{"revising", "reviewer", "Working"},
		{"verifying", "implementer", "Reviewing"},
	} {
		i.Phase, i.Current["role"] = &step.phase, step.previous
		if humanState(i) != step.phase || group(i) != step.section || len(badges(client.Snapshot{Issues: []client.Issue{i}}, false)) != 1 {
			t.Errorf("phase %s reported as %s in %s", step.phase, humanState(i), group(i))
		}
		i.Current["lastTool"], i.Current["startedAt"] = "bash", "2026-01-01T01:02:03Z"
		screen := strings.Join(taskProgress(i, "", 38), "\n")
		if !strings.Contains(strings.ToLower(screen), step.phase) || !strings.Contains(screen, step.previous+" finished") || strings.Contains(screen, "bash") || strings.Contains(screen, "Started") {
			t.Fatal(screen)
		}
	}
}

func TestProjectStepsAndRefusalsInInbox(t *testing.T) {
	phase := "reviewing"
	i := client.Issue{
		Target: client.Target{ProjectID: "proj", IssueID: "card"},
		Status: "in_progress", State: "reviewing", Title: "Fix CI", Phase: &phase,
		Current: obj{"role": "implementer", "state": "succeeded", "startedAt": "2026-01-01T09:00:00Z"},
	}
	check := func(want string) {
		t.Helper()
		s := client.Snapshot{AsOf: "2026-01-01T10:08:42Z", Issues: []client.Issue{i}}
		m := model{s: s, selected: i.Target.Ref(), section: "inbox"}
		for _, got := range []string{inbox(s), strings.Join(m.list(120, 24, false), "\n"), strings.Join(m.contextLines(i, 96), "\n")} {
			text := ansi.Strip(got)
			if !strings.Contains(text, want) || strings.Contains(text, "1h8m") {
				t.Fatalf("want %q, got %q", want, text)
			}
		}
	}
	check("reviewing")
	for _, step := range []string{"running checks", "checking base", "independent review", "rechecking blockers"} {
		i.Operation = &client.Operation{Name: step, StartedAt: "2026-01-01T10:00:00Z"}
		check(step + " · 8m42s")
	}
	i.Current["state"] = "quiet"
	i.Operation = &client.Operation{Name: "running checks", StartedAt: "2026-01-01T10:00:00Z"}
	i.Task = &client.Task{State: "working", Mode: "workflow"}
	check("running checks · 8m42s")
	if text := strings.Join(taskProgress(i, "2026-01-01T10:08:42Z", 80), "\n"); strings.Contains(text, "quiet") || strings.Contains(text, "Started") {
		t.Fatal(text)
	}
	i.Task = nil
	phase, i.Status, i.State, i.Current = "ready", "open", "ready", nil
	i.Operation = &client.Operation{Name: "retrying", StartedAt: "2026-01-01T10:08:12Z", Reason: "at-capacity"}
	check("at-capacity")
	check("retrying · 30s")
	phase, i.Status, i.State = "escalated", "blocked", "escalated"
	i.Operation = &client.Operation{Name: "stopped", Reason: "workflow worktree changed branches"}
	i.Attention = &client.Attention{Kind: "escalated", Summary: i.Operation.Reason}
	check(i.Operation.Reason)
	if group(i) != "Needs you" {
		t.Fatal(group(i))
	}
}

func TestArchivedVerifiedEditsAllowReadingOnlyTheDiff(t *testing.T) {
	m := phone(t)
	i := client.Issue{Title: "Docs fix", Target: client.Target{ProjectID: "tasks", IssueID: "t-edit"}, Status: "closed", State: "done", Task: &client.Task{State: "verified", Mode: "workflow"}, Actions: []string{"follow-up"}}
	m.s.Issues = []client.Issue{i}
	if len(m.rows()) != 0 {
		t.Fatal("archived result in current Inbox")
	}
	m.archive = true
	m.selectFirst()
	if menu := m.menu(i, true, false); !slices.Contains(menu, "diff") || slices.Contains(menu, "deliver") {
		t.Fatal(menu)
	}
	if text := (detail{Issue: i}).text(); !strings.Contains(text, "workg diff tasks/t-edit") || strings.Contains(text, "workg deliver") {
		t.Fatal(text)
	}
	if cmd := press(m, "v"); cmd == nil || !m.busy {
		t.Fatal("no diff request")
	}
	i.Task.State = "halted"
	if hasLocalDiff(i) {
		t.Fatal("halted task offered a diff")
	}
}
func TestPasteAndStaleSelection(t *testing.T) {
	m := phone(t)
	n, _ := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Paste: true, Runes: []rune("https://github.com/example/docs/pull/1")})
	*m = n.(model)
	if m.section != "compose" || m.editing != "run" || !strings.HasPrefix(m.draft, "https://") {
		t.Fatal(m.View())
	}
	press(m, "esc")
	m.s.Issues[0].State = "done"
	m.s.Issues[0].Attention = nil
	n, _ = m.Update(refresh{s: m.s})
	*m = n.(model)
	if m.selected != "docs/pr-81" {
		t.Fatal("selected hidden row", m.selected)
	}
	press(m, "?")
	if slices.Contains(m.actions, "delete") || !slices.Contains(m.actions, "suggest") || !strings.Contains(m.View(), "Start local edits") {
		t.Fatal(m.View())
	}
	m.choice = slices.Index(m.actions, "more")
	press(m, "enter")
	if !slices.Contains(m.actions, "stats") {
		t.Fatal(m.actions)
	}
	press(m, "esc")
	if m.section != "palette" || m.moreOptions {
		t.Fatal(m.View())
	}
}
func TestReportOnPhone(t *testing.T) {
	m := phone(t)
	m.s.Issues = nil
	if !strings.Contains(m.View(), "↵ new task") || strings.Contains(m.View(), "↵ open") {
		t.Fatal(m.View())
	}
	if press(m, "b") == nil {
		t.Fatal("brief unavailable in empty inbox")
	}
	r := report{Kind: "brief", Host: "host-a"}
	b := briefData{Cursor: readCursor{Through: 7}, Needs: []briefItem{{ProjectID: "api", IssueID: "api-42", Project: "api", Title: "Fix this", Summary: "What now?"}}}
	r.brief(b, 0)
	n, _ := m.Update(reported{r, nil})
	*m = n.(model)
	fits(t, *m)
	if !strings.Contains(m.View(), "mark read") || !strings.Contains(m.View(), "What now?") || strings.Contains(m.View(), "↵ open") {
		t.Fatal(m.View())
	}
	m.s = demo()
	m.s.Demo = false
	_, refs := m.reportLines(m.w)
	m.scroll = slices.Index(refs, "api/api-42")
	if !strings.Contains(m.View(), "↵ open") {
		t.Fatal(m.View())
	}
	if press(m, "enter") == nil || m.section != "issue" || m.selected != "api/api-42" {
		t.Fatal(m.View())
	}
	press(m, "esc")
	if m.section != "report" || press(m, "m") == nil {
		t.Fatal(m.View())
	}
	n, _ = m.Update(marked{})
	*m = n.(model)
	if m.report.Cursor != nil {
		t.Fatal("cursor left after acknowledgment")
	}
}
func TestQualityAndCostCoverage(t *testing.T) {
	var r report
	var s statsData
	s.Totals.Workflows = 3
	s.Totals.Reviewed = 2
	s.Totals.FirstPass = 1
	r.stats(s)
	if !strings.Contains(r.text(), "First review passed · 1/2") || strings.Contains(r.text(), "$0.00") || !strings.Contains(r.text(), "Cost per merged change · unavailable") {
		t.Fatal(r.text())
	}
	if !strings.Contains(prFacts(&client.PR{State: "OPEN", Changed: true, Checks: "failing", ChecksFailed: 2, MergeState: "DIRTY"}), "new commits · review again") {
		t.Fatal("missing PR change")
	}
}
func TestQuittingPagerIsNotAcknowledgement(t *testing.T) {
	p := pager{text: "line\nline\nline"}
	p.resize(23, 3)
	quit, _ := p.Update(tea.KeyMsg{Type: tea.KeyEsc})
	if quit.(pager).complete {
		t.Fatal("canceled page marked read")
	}
	next, _ := p.Update(tea.KeyMsg{Type: tea.KeyEnter})
	last, _ := next.(pager).Update(tea.KeyMsg{Type: tea.KeyEnter})
	if !last.(pager).complete {
		t.Fatal("last page not marked complete")
	}
}

func TestInboxNamesPhasesAndKeepsOlderInspectionsReadOnly(t *testing.T) {
	i := client.Issue{State: "working", Status: "in_progress", Current: obj{"state": "working"}, Task: &client.Task{State: "working", Mode: "workflow"}}
	for role, want := range map[string]string{"planner": "planning", "implementer": "implementing", "reviewer": "reviewing", "verifier": "verifying"} {
		i.Current["role"] = role
		if humanState(i) != want {
			t.Errorf("%s: %s", role, humanState(i))
		}
	}
	i.Current = obj{"role": "agent", "state": "working"}
	i.Title = "can you review " + githubPR + "/changes ?"
	i.Task.Mode = "inspect"
	if group(i) != "Working" || humanState(i) != "reading local files" || reviewTask(i) || canEditReview(i) {
		t.Fatal(i)
	}
	i.Title = "why is " + githubPR + " failing?"
	i.PR = &client.PR{URL: githubPR}
	if group(i) != "Reviewing" || canEditReview(i) {
		t.Fatal(i)
	}
	r := report{}
	r.brief(briefData{Needs: []briefItem{{Kind: "verified", Title: "docs"}, {Kind: "decision", Title: "question"}}}, 0)
	if text := r.text(); !strings.Contains(text, "Needs you · 1") || !strings.Contains(text, "Ready · 1") || strings.Index(text, "question") > strings.Index(text, "docs") {
		t.Fatal(text)
	}
}
