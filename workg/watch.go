package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"github.com/gjtorikian/workgraph/workg/client"
	"github.com/gjtorikian/workgraph/workgraphd/contract"
	"os"
	"slices"
	"strings"
	"time"
	"unicode/utf8"
)

// The sample data is the example payload of the operator contract.
var sample, sampleEvents = contract.Work, contract.Events

func demo() client.Snapshot {
	var s client.Snapshot
	json.Unmarshal(sample, &s)
	s.Demo = true
	old := client.Issue{Target: client.Target{ProjectID: "docs", IssueID: "api-42", Version: "v1"}, State: "done", Title: "Old merged escalation", Status: "closed", PR: &client.PR{URL: "https://github.com/example/docs/pull/8", State: "MERGED"}, Actions: []string{}}
	s.Issues = append(s.Issues, old)
	return s
}
func inbox(s client.Snapshot) string {
	var l []string
	prefix := "WORKGRAPH"
	if s.Demo {
		prefix += "  ·  SAMPLE DATA"
	}
	l = append(l, fmt.Sprintf("%s   %d projects   %d notices", prefix, len(s.Projects), len(s.Notices)))
	last := ""
	for _, i := range groups(inboxItems(s.Issues, opt.all)) {
		if group(i) != last {
			last = group(i)
			l = append(l, "", last)
		}
		l = append(l, fmt.Sprintf("  %s/%s  ·  %s", flat(s.Name(i.Target.ProjectID)), flat(i.Target.IssueID), inboxState(i, s.AsOf)), "    "+flat(i.Title))
		if i.PushStatus != "" {
			l = append(l, "    "+flat(i.PushStatus))
		}
		if i.Attention != nil && (i.Operation == nil || i.Operation.Reason != i.Attention.Summary) {
			l = append(l, "    "+flat(taskResult(i, i.Attention.Summary)))
		}
	}
	if last == "" {
		l = append(l, "", "Inbox clear")
	}
	for _, n := range s.Notices {
		if n["kind"] == "uncertain-effect" && n["canReconcile"] == true {
			l = append(l, "  ! "+flat(val(n, "summary")), "    workg reconcile "+val(n, "noticeId"))
		} else {
			l = append(l, "  ! "+noticeText(s, n))
		}
	}
	return strings.Join(l, "\n")
}

type refresh struct {
	s   client.Snapshot
	err error
}

func updates(c context.Context, retry <-chan struct{}, report func(refresh)) {
	signal := make(chan struct{}, 1)
	go cli.Changes(c, signal)
	tick := time.NewTimer(15 * time.Second)
	defer tick.Stop()
	for c.Err() == nil {
		fetch, cancel := context.WithTimeout(c, 5*time.Second)
		s, e := cli.Work(fetch, opt.all || tty() && !opt.json && !opt.plain)
		cancel()
		if c.Err() != nil {
			return
		}
		report(refresh{s, e})
		if e != nil {
			tick.Reset(2 * time.Second)
		} else {
			tick.Reset(15 * time.Second)
		}
		select {
		case <-c.Done():
			return
		case <-tick.C:
		case <-retry:
		case <-signal:
			time.Sleep(150 * time.Millisecond)
			select {
			case <-signal:
			default:
			}
		}
	}
}
func watch(isDemo bool) error {
	var s client.Snapshot
	if isDemo {
		s = demo()
	} else {
		var e error
		s, e = cli.Work(ctx, opt.all || opt.ref != "" || tty() && !opt.json && !opt.plain)
		if e != nil {
			return e
		}
	}
	if opt.plain || opt.json || !tty() {
		previous := ""
		print := func(r refresh) {
			if r.err != nil {
				if errors.Is(r.err, context.DeadlineExceeded) {
					fmt.Fprintln(os.Stderr, "Refresh timed out · showing last known snapshot")
				} else {
					fmt.Fprintln(os.Stderr, "Offline · showing last known snapshot")
				}
				previous = ""
				if opt.json {
					emit(obj{"offline": true})
				}
				return
			}
			z := inbox(r.s)
			fingerprint := z
			if opt.json {
				fingerprint = pretty(r.s.Issues) + pretty(r.s.Projects) + pretty(r.s.Notices)
			}
			if fingerprint != previous {
				printResult(r.s, z)
				previous = fingerprint
			}
		}
		print(refresh{s, nil})
		if !isDemo {
			updates(ctx, nil, print)
		}
		return nil
	}
	m := model{s: s, w: 80, h: 24, section: "inbox", archive: opt.all, tail: true}
	if !isDemo && slices.Contains(cli.Meta.Capabilities, "review-session") {
		m.review = true
		m.section = "issue"
		m.archive = true
	}
	if opt.ref != "" {
		i, e := s.Resolve(opt.ref)
		if e != nil {
			return e
		}
		m.selected = i.Target.Ref()
		m.section = "issue"
		m.archive = true
	}
	m.selectFirst()
	if opt.activity {
		lock, e := activityLock(s.HostID)
		if e == nil {
			defer lock.Close()
			defer fmt.Print(osc("state=clear:id=workg"))
			m.publish = true
			m.badges = badges(s, false)
			fmt.Print(changes(nil, m.badges))
		}
	}
	c, cancel := context.WithCancel(ctx)
	defer cancel()
	if !isDemo {
		m.retry = make(chan struct{}, 1)
	}
	program := tea.NewProgram(m, tea.WithAltScreen(), tea.WithContext(c))
	if !isDemo {
		go updates(c, m.retry, func(r refresh) { program.Send(r) })
	}
	_, err := program.Run()
	return err
}

type beginDetails struct{}
type detailRequest struct {
	target client.Target
	cancel context.CancelFunc
}
type loaded struct {
	request *detailRequest
	d       detail
	err     error
}
type replay struct {
	trace string
	p     page
	err   error
}
type taskLookup struct {
	cancel context.CancelFunc
}
type planned struct {
	lookup *taskLookup
	plans  taskPlans
	err    error
}
type sent struct {
	r   obj
	err error
}
type deliveryPreview struct {
	plan deliveryPlan
	err  error
}
type diffPreview struct {
	data localDiff
	err  error
}
type model struct {
	editChoice                                                                 *taskChoice
	queuedRef                                                                  string
	pending, editPrefill                                                       *detailRequest
	detailError                                                                string
	timedOut                                                                   bool
	report                                                                     report
	draftCursor, reportPos, issuePos                                           int
	feedback, fromReport, moreOptions                                          bool
	delivery                                                                   deliveryPlan
	diff                                                                       localDiff
	taskChoices                                                                []taskChoice
	lookup                                                                     *taskLookup
	planError                                                                  string
	review                                                                     bool
	editor                                                                     reviewEditor
	mergeResult                                                                string
	retry                                                                      chan struct{}
	refreshing                                                                 bool
	s                                                                          client.Snapshot
	w, h, index, scroll, attempt, event, choice                                int
	selected, section, query, draft, notice, returnTo                          string
	actions                                                                    []string
	editing                                                                    string
	bound                                                                      client.Issue
	detail                                                                     detail
	history                                                                    []obj
	after                                                                      int
	archive, offline, filter, attention, tail, publish, busy, loading, settled bool
	badges                                                                     records
}

func (m model) rows() []client.Issue {
	if !m.attention && m.query == "" {
		return groups(inboxItems(m.s.Issues, m.archive))
	}
	// Filter first so searching for just the review ID still finds it.
	var rows []client.Issue
	for _, i := range m.s.Issues {
		if m.attention && group(i) != "Needs you" {
			continue
		}
		if m.query != "" {
			terms := i.Title + " " + inboxTitle(i.Title) + " " + i.Target.Ref() + " " + m.s.Name(i.Target.ProjectID) + " " + i.Label()
			if i.PR != nil {
				// The compact reference in a Slack alert should work verbatim.
				label := prLabel(i.PR)
				terms += " " + label + " Review " + strings.Replace(label, " #", "#", 1)
			}
			if !strings.Contains(strings.ToLower(terms), strings.ToLower(m.query)) {
				continue
			}
		}
		rows = append(rows, i)
	}
	return groups(inboxItems(rows, m.archive))
}
func (m *model) selectFirst() {
	if m.selected != "" && (m.section != "inbox" || m.filter) {
		return
	}
	rows := m.rows()
	if m.selected != "" {
		if slices.ContainsFunc(rows, func(i client.Issue) bool { return i.Target.Ref() == m.selected }) {
			return
		}
		// On refresh or Esc from the original findings, stay on this PR.
		previous, _ := m.current()
		m.selected, m.detail = "", detail{}
		if reviewTask(previous) {
			for _, row := range rows {
				if fromReview(row, previous) && unfinishedEdit(row) {
					m.selected = row.Target.Ref()
					return
				}
			}
		}
	}
	if len(rows) > 0 {
		m.selected = rows[0].Target.Ref()
	}
}
func (m model) current() (client.Issue, bool) {
	for _, i := range m.s.Issues {
		if i.Target.Ref() == m.selected {
			return i, true
		}
	}
	return client.Issue{}, false
}
func (m *model) load() tea.Cmd {
	return m.loadAfter(0)
}

func (m *model) loadAfter(delay time.Duration) tea.Cmd {
	i, ok := m.current()
	if !ok || m.offline || m.pending != nil && m.pending.target == i.Target {
		return nil
	}
	if m.pending != nil {
		m.pending.cancel()
	}
	readCtx, cancel := context.WithCancel(ctx)
	req := &detailRequest{i.Target, cancel}
	m.pending, m.detailError = req, ""
	demo := m.s.Demo
	return func() tea.Msg {
		defer cancel()
		if delay > 0 {
			select {
			case <-readCtx.Done():
				return nil
			case <-time.After(delay):
			}
		}
		if demo {
			d := detail{Issue: i, Description: "Sample request. Inspect the failed check or answer the decision.", Executions: []obj{{"runId": "run-1", "executionId": "attempt-1", "role": "implementer", "model": "sample", "state": "interrupted", "coverage": "partial", "traceId": "sample"}}}
			return loaded{req, d, nil}
		}
		history := i.Attention != nil && i.Attention.Kind == "escalated"
		d, err := fetchDetail(readCtx, i.Target, history)
		return loaded{req, d, err}
	}
}

func (m *model) focusIssue() tea.Cmd {
	m.section = "issue"
	if i, ok := m.current(); ok && i.Target == m.detail.Issue.Target {
		return nil
	}
	return m.load()
}

func (m model) trace() obj {
	if m.attempt >= len(m.detail.Executions) {
		return nil
	}
	return m.detail.Executions[m.attempt]
}
func (m *model) more() tea.Cmd {
	r := m.trace()
	if r == nil || m.loading || m.settled {
		return nil
	}
	after := m.after
	demo := m.s.Demo
	m.loading = true
	return func() tea.Msg {
		if demo {
			var p page
			json.Unmarshal(sampleEvents, &p)
			p.Settled = true
			return replay{"sample", p, nil}
		}
		p, e := events(r, after)
		return replay{val(r, "traceId"), p, e}
	}
}
func (m model) Init() tea.Cmd {
	if (m.section == "inbox" || m.section == "issue") && m.selected != "" {
		return func() tea.Msg { return beginDetails{} }
	}
	return nil
}

// Refreshes go through the same reader as websocket invalidations. Never
// queue the user's action for later execution after a disconnection.
func (m *model) refreshNow() {
	if m.retry == nil {
		return
	}
	select {
	case m.retry <- struct{}{}:
		m.refreshing = true
	default:
	}
}
func (m *model) action(kind string) tea.Cmd {
	i, ok := m.current()
	if kind == "back" {
		m.section = m.returnTo
		return nil
	}
	if m.busy {
		return nil
	}
	if m.offline {
		m.refreshNow()
		return nil
	}
	if !ok {
		m.notice = "Select an issue first · h for archive"
		return nil
	}

	if kind == "inspect" {
		return m.focusIssue()
	}
	if kind == "attempts" {
		m.section = "attempts"
		m.attempt = 0
		return m.load()
	}
	if kind == "diff" {
		var load tea.Cmd
		if saved, found := m.savedEdit(i); found {
			i = saved
			load = m.focusLinkedCard(saved)
		}
		if hasLocalDiff(i) {
			m.busy = true
			return tea.Batch(load, func() tea.Msg { d, e := readLocalDiff(i.Target); return diffPreview{d, e} })
		}
	}
	m.feedback = kind == "suggest"
	if m.feedback {
		if !canSuggest(i) {
			m.notice = "Review changed · review again first"
			return nil
		}
		kind = "review-again"
	}
	if !slices.Contains(i.Actions, kind) {
		switch {
		case !m.s.Demo && cli != nil && len(cli.Meta.Commands) == 0:
			m.notice = "Read only · writes disabled"
		case kind == "answer":
			m.notice = "Select a pending decision to answer"
		case kind == "deliver" && (i.State == "working" || i.State == "reviewing"):
			m.notice = "Press d once verified"
		case kind == "deliver" && i.PR != nil:
			m.notice = "This task already has a PR"
		case kind == "deliver":
			m.notice = "No verified change for a new PR"
		default:
			m.notice = "Action unavailable for this issue"
		}
		return nil
	}
	m.bound = i
	if kind == "deliver" {
		m.busy = true
		m.notice = "Drafting commit and PR with Pi…"
		return func() tea.Msg { p, e := previewDelivery(i); return deliveryPreview{p, e} }
	}
	if !takesText(kind) && !m.feedback {
		// The operator chose this action by its name. Send the command with no
		// second question.
		a := obj{"kind": kind, "target": i.Target}
		switch kind {
		case "approve-plan":
			if i.Attention == nil || i.Attention.Plan == "" {
				m.notice = "Plan unavailable · ask for a revised plan"
				return nil
			}
			a["planId"] = i.Attention.Plan
		case "merge":
			if i.PR == nil || i.PR.Head == "" {
				m.notice = "Review the latest commit first"
				return nil
			}
			a["confirmed"] = true
			a["headSha"] = i.PR.Head
		case "delete":
			a["confirmed"] = true
		}
		// A typed word in a text field can also choose the action. Close the
		// field, because the action has no text.
		if m.section == "palette" || m.section == "compose" {
			m.section = m.returnTo
		}
		m.editing, m.draft, m.draftCursor = "", "", 0
		m.busy = true
		m.notice = "Sending " + kind + "…"
		if kind == "close" {
			m.notice = "Archiving…"
		}
		if kind == "reopen" {
			m.notice = "Moving back from the archive…"
		}
		s := m.s
		return func() tea.Msg {
			if s.Demo {
				return sent{obj{"state": "applied", "summary": "Sample saved"}, nil}
			}
			if kind == "review" || kind == "review-again" {
				resolved, e := reviewTarget(s, i.Target.Ref(), kind == "review-again")
				if e != nil {
					return sent{nil, e}
				}
				a = resolved
			}
			return sendReview(a)()
		}
	}
	m.editing = kind
	m.draft = ""
	m.draftCursor = 0
	if kind == "answer" {
		// Put the host's draft in the field. Enter accepts it. Ctrl+U clears it.
		m.draft = draftAnswer(i)
		m.draftCursor = utf8.RuneCountInString(m.draft)
	}
	if kind == "comment" {
		// Put the worker's draft in the field, with the cursor at its start.
		// The operator changes it there. Enter posts the text of the field.
		if i.Comment == nil {
			m.editing = ""
			m.notice = "No comment draft · ask for a comment first"
			return nil
		}
		m.draft = safe(i.Comment.Body)
	}
	if kind == "pull-edits" {
		// The same for the edit instructions of the worker. Enter starts the
		// work with the text of the field.
		if i.Edits == nil {
			m.editing = ""
			m.notice = "No edit instructions · ask for a fix first"
			return nil
		}
		m.draft = safe(i.Edits.Instructions)
	}
	if m.section != "issue" {
		m.scroll = 0
	}
	m.section = "compose"
	if kind == "review-edits" {
		return m.beginReviewEdits(i)
	}
	if !m.inline() {
		m.scroll = 0
	}
	return nil
}
func (m *model) submit() tea.Cmd {
	i, ok := m.current()
	if m.busy {
		return nil
	}
	if m.offline {
		m.refreshNow()
		return nil
	}
	if m.editing == "run" {
		description := strings.TrimSpace(m.draft)
		if strings.EqualFold(description, "review this") {
			if !ok || i.Target != m.bound.Target || !supports(i, "review") || i.PR == nil {
				m.notice = "Select a PR or paste its URL"
				return nil
			}
			return m.action("review")
		}
		if newPRShortcut(description) {
			if ok && i.Target == m.bound.Target && supports(i, "deliver") {
				return m.action("deliver")
			}
			m.notice = "Select a result and press d"
			return nil
		}
		if description == "" {
			m.notice = "Describe a task first"
			return nil
		}
		m.busy = true
		if len(m.taskChoices) == 0 {
			m.notice = "Finding workspace…"
			if slackReviewText.MatchString(description) {
				m.notice = "Finding PR in Slack…"
			}
			lookupCtx, cancel := context.WithCancel(ctx)
			lookup := &taskLookup{cancel: cancel}
			m.lookup = lookup
			m.planError = ""
			return func() tea.Msg {
				defer cancel()
				p, err := resolveTaskContext(lookupCtx, obj{"hostId": cli.Meta.HostID, "description": description})
				return planned{lookup, p, err}
			}
		}
		action := m.taskChoices[m.choice].Action
		m.notice = "Submitting task…"
		return func() tea.Msg { r, err := cli.Send(ctx, envelope(action)); return sent{r, err} }
	}
	if !ok || i.Target != m.bound.Target || !slices.Contains(i.Actions, m.editing) {
		m.notice = "Target changed · Esc to review again"
		return nil
	}
	k := m.editing
	a := obj{"kind": k, "target": i.Target}
	t := strings.TrimSpace(m.draft)
	if k == "deliver" {
		// The preview shows the plan. Enter publishes that plan.
		if !m.delivery.matches(i.Target) {
			m.notice = "Delivery changed. Preview again."
			return nil
		}
		m.busy = true
		m.notice = "Sending " + k + "…"
		a = m.delivery.Action
		if m.s.Demo {
			return func() tea.Msg { return sent{obj{"state": "applied", "summary": "Sample saved"}, nil} }
		}
		return sendReview(a)
	}
	if t == "" {
		m.notice = "Enter text first"
		return nil
	}
	if m.editChoice != nil {
		if !m.validEdit(i) {
			m.editChoice = nil
			m.notice = "Review changed. Preview again."
			return nil
		}
		return m.startEdits(*m.editChoice)
	}
	switch k {
	case "answer":
		a["decisionId"] = i.Attention.Decision
		a["instructions"] = t
	case "review-edits":
		return m.previewEdits(i, t)
	case "follow-up":
		if m.explicitEdit(i) {
			return m.previewEdits(i, t)
		}
		return m.planReply(i, t)
	case "comment":
		// The host posts this text to the PR of the draft, and no other PR.
		if i.Comment == nil {
			m.notice = "No comment draft · ask for a comment first"
			return nil
		}
		a["url"] = i.Comment.URL
		a["instructions"] = t
	case "pull-edits":
		// The work starts at the head of the PR of the draft. The push
		// request is the one that the card shows.
		if i.Edits == nil {
			m.notice = "No edit instructions · ask for a fix first"
			return nil
		}
		a["url"] = i.Edits.URL
		a["instructions"] = t
		if i.Edits.Push {
			a["push"] = true
		}
	case "reject-plan":
		a["planId"] = i.Attention.Plan
		if approvesPlan(t) {
			if !supports(i, "approve-plan") {
				m.notice = "Plan unavailable · ask for a revised plan"
				return nil
			}
			k = "approve-plan"
			a["kind"] = k
		} else {
			a["feedback"] = t
		}
	case "review-again":
		// Only a question or an edit request has a text field for this action.
		if !m.feedback {
			m.notice = "Action unavailable for this issue"
			return nil
		}
		return m.planReply(i, t)
	default:
		m.notice = "Action unavailable for this issue"
		return nil
	}
	m.busy = true
	m.notice = "Sending " + k + "…"
	if m.s.Demo {
		return func() tea.Msg { return sent{obj{"state": "applied", "summary": "Sample saved"}, nil} }
	}
	return sendReview(a)
}

// takesText is true when the action needs words from the operator.
func takesText(kind string) bool {
	switch kind {
	case "answer", "follow-up", "reject-plan", "review-edits", "comment", "pull-edits":
		return true
	}
	return false
}
func typed(t string, k tea.KeyMsg) string {
	if k.Type == tea.KeyBackspace {
		_, n := utf8.DecodeLastRuneInString(t)
		return t[:len(t)-n]
	}
	if k.Type == tea.KeySpace {
		return t + " "
	}
	if k.Type == tea.KeyRunes && len(t) < 80000 {
		return t + string(k.Runes)
	}
	return t
}

// Every path into the Inbox (cursor, search, archive or a host update)
// follows the same selection. Don't read rows the cursor just passes over.
func (m model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	next, cmd := m.update(msg)
	if next.section != "inbox" {
		return next, cmd
	}
	i, ok := next.current()
	if next.pending != nil && (!ok || next.pending.target != i.Target) {
		next.pending.cancel()
		next.pending = nil
	}
	changed := m.selected != next.selected
	if changed {
		next.scroll, next.detailError = 0, ""
	}
	if !ok || next.detail.Issue.Target == i.Target {
		return next, cmd
	}
	next.detail = detail{}
	if next.offline || next.refreshing || next.pending != nil || cmd != nil {
		return next, cmd
	}
	if changed {
		cmd = next.loadAfter(75 * time.Millisecond)
	} else if _, refreshed := msg.(refresh); refreshed || m.section != next.section && next.detailError == "" {
		cmd = next.load()
	}
	return next, cmd
}

func (m model) update(msg tea.Msg) (model, tea.Cmd) {
	var cmd tea.Cmd
	switch v := msg.(type) {
	case beginDetails:
		if m.section == "inbox" || m.section == "issue" {
			cmd = m.load()
		}
	case reported:
		m.busy = false
		if v.err != nil {
			m.notice = v.err.Error()
			return m, nil
		}
		m.notice = ""
		m.scroll = 0
		m.section = "report"
		m.report = v.r
		m.fromReport = false
	case marked:
		m.busy = false
		if v.err != nil {
			m.notice = v.err.Error()
			return m, nil
		}
		m.notice = "Brief read on all devices"
		m.report.Cursor = nil
	case tea.WindowSizeMsg:
		m.w = v.Width
		m.h = v.Height
	case refresh:
		wasOffline := m.offline
		m.refreshing = false
		m.offline = v.err != nil
		m.timedOut = errors.Is(v.err, context.DeadlineExceeded)
		if wasOffline != m.offline && m.section == "palette" {
			// A changed list must never move an action under the cursor.
			m.section = m.returnTo
			m.actions = nil
		}
		if !m.offline {
			m.s = v.s
			if m.queuedRef != "" && m.section == "inbox" {
				// A snapshot can race the receipt. Remove the queued
				// confirmation only once we see the new revision.
				for _, i := range m.s.Issues {
					if i.Target.Ref() != m.queuedRef || i.Target == m.bound.Target {
						continue
					}
					if m.queuedRef != m.selected {
						m.selected, m.query, m.attention = m.queuedRef, "", false
					}
					m.notice, m.queuedRef = "", ""
					break
				}
			}
			if wasOffline && !m.busy {
				m.notice = ""
				if m.section == "compose" && m.editing != "run" {
					i, ok := m.current()
					if !ok || i.Target != m.bound.Target || !slices.Contains(i.Actions, m.editing) {
						m.notice = "Target changed · Esc to review again"
					} else {
						m.notice = "Reconnected · review your draft"
					}
				}
			}
			if _, ok := m.current(); m.selected != "" && !ok {
				m.notice = "Selection resolved · choose new work"
			}
			m.selectFirst()
		}
		if m.editChoice != nil && !m.busy {
			i, ok := m.current()
			if m.offline || !ok || !m.validEdit(i) {
				m.editChoice = nil
				m.notice = "Preview canceled. Review the current PR."
			}
		}
		if m.publish {
			next := badges(m.s, m.offline)
			fmt.Print(changes(m.badges, next))
			m.badges = next
		}
		if m.section == "events" && !m.offline {
			cmd = m.more()
		}
		if (m.section == "issue" || m.background()) && !m.offline {
			if i, ok := m.current(); ok && i.Target != m.detail.Issue.Target {
				cmd = m.load()
			}
		}
	case loaded:
		// A → B → A can leave two replies for the same version of A.
		if v.request != m.pending {
			return m, nil
		}
		prefill := m.editPrefill != nil && m.editPrefill == v.request
		if prefill {
			m.busy, m.editPrefill = false, nil
			m.notice = "Review changed. Select the current PR."
		}
		m.pending = nil
		i, ok := m.current()
		if !ok || i.Target != v.request.target {
			return m, nil
		}
		if v.err != nil {
			if m.review || m.section == "attempts" {
				m.notice = v.err.Error()
			} else {
				m.detailError = "Couldn’t load details. Ctrl-R to retry."
			}
		} else if i.Target != v.d.Issue.Target {
			m.detailError = "Task changed. Refreshing details…"
			m.refreshNow()
		} else {
			if m.review && v.d.Review != m.detail.Review {
				m.scroll = 0
			}
			m.detail = v.d
			if prefill && !m.offline && m.bound.Target == i.Target && canEditReview(i) {
				cmd = m.beginReviewEdits(i)
			}
		}
	case replay:
		if v.trace != val(m.trace(), "traceId") {
			return m, nil
		}
		m.loading = false
		if v.err != nil {
			m.notice = v.err.Error()
			break
		}
		m.history = append(m.history, v.p.Events...)
		m.after = v.p.NextAfter
		m.settled = v.p.Settled
		if m.tail {
			m.event = max(0, len(m.history)-1)
		}
	case diffPreview:
		m.busy = false
		if v.err != nil {
			m.notice = v.err.Error()
			return m, nil
		}
		if i, ok := m.current(); !ok || i.Target != v.data.Target {
			m.notice = "Result changed"
			return m, nil
		}
		m.diff = v.data
		m.section = "diff"
		m.scroll = 0
	case plannedFollowUp:
		cmd = m.applyReply(v)
		return m, cmd
	case editPreview:
		m.busy = false
		if v.err != nil {
			m.notice = v.err.Error()
			return m, nil
		}
		i, ok := m.current()
		if m.offline || !ok || m.editing != "review-edits" || i.Target != m.bound.Target || !matchesEdit(v.choice, i, strings.TrimSpace(m.draft)) {
			m.notice = "Review changed. Preview again."
			return m, nil
		}
		m.showEditChoice(v.choice)
	case deliveryPreview:
		m.busy = false
		if v.err != nil {
			m.notice = v.err.Error()
			return m, nil
		}
		if i, ok := m.current(); !ok || i.Target != m.bound.Target || !v.plan.matches(i.Target) {
			m.notice = "Result changed"
			return m, nil
		}
		m.delivery = v.plan
		m.editing = "deliver"
		m.feedback = false
		m.draftCursor = 0
		m.section = "compose"
		m.scroll = 0
		m.draft = ""
		m.notice = ""
	case planned:
		if m.lookup == nil || v.lookup != m.lookup {
			return m, nil
		}
		m.lookup.cancel()
		m.lookup = nil
		m.busy = false
		if v.err != nil {
			m.notice = v.err.Error()
			m.planError = m.notice
			return m, nil
		}
		m.choice = 0
		m.scroll = 0
		m.taskChoices = v.plans.Choices
		m.notice = "Check workspace before starting"
		if len(m.taskChoices) == 1 && m.taskChoices[0].Action["kind"] == "review-batch" {
			m.notice = "Check the PRs before starting private reviews"
		}
		if len(m.taskChoices) == 1 && m.taskChoices[0].Action["kind"] == "review" {
			m.notice = "Check PR before starting"
		}
	case sent:
		m.editChoice = nil
		if m.editing == "run" {
			m.taskChoices = nil
		}
		m.busy = false
		if m.editor.merging != nil {
			m.finishMerge(v)
			return m, nil
		}
		if v.err != nil {
			m.notice = v.err.Error()
			var failure *client.Failure
			if m.editing == "" {
				// An action with no text field failed. A write to GitHub can be
				// partial. Read the host again.
				m.refreshNow()
			} else if m.editing == "deliver" || m.editing == "pr-actions" || (errors.As(v.err, &failure) && failure.Exit == 6) {
				// Never leave a preview open after a partial or uncertain write.
				m.editing, m.draft, m.section = "", "", "issue"
				m.feedback = false
				m.refreshNow()
			}
			return m, nil
		}
		if m.review {
			m.editor = reviewEditor{}
			m.notice = ""
			m.refreshNow()
			return m, nil
		}
		if turn, ok := v.r["discussion"].(obj); ok && v.r["state"] == "applied" && val(turn, "version") == m.bound.Target.Version {
			m.section, m.editing, m.feedback, m.draft, m.notice, m.scroll = "issue", "", false, "", "", 0
			if m.pending != nil {
				m.pending.cancel()
				m.pending = nil
			}
			cmd = m.load()
			return m, cmd
		}
		m.notice = val(v.r, "state") + " · " + val(v.r, "summary")
		if rows, ok := v.r["results"].([]any); ok && len(rows) == 1 && v.r["state"] == "applied" {
			row, _ := rows[0].(obj)
			existing := row["outcome"] == "existing" && m.editing == "review-edits"
			if row["projectId"] == "tasks" && (row["outcome"] == "queued" || existing) && val(row, "issueId") != "" {
				ref := "tasks/" + val(row, "issueId")
				if m.editing == "review-edits" || m.editing == "run" || ref == m.bound.Target.Ref() {
					m.queuedRef = ref
				}
				if m.editing == "review-edits" && !existing && v.r["pushTarget"] == nil {
					m.notice = "Local edits queued · " + val(row, "issueId")
				}
			}
		}
		if m.s.Demo {
			for n, i := range m.s.Issues {
				if i.Target.Ref() == m.selected {
					m.s.Issues[n].Attention = nil
					m.s.Issues[n].State = "ready"
					m.s.Issues[n].Phase = nil
					m.s.Issues[n].Actions = []string{"follow-up", "halt"}
				}
			}
		}
		m.section = "inbox"
		m.fromReport = false
		m.feedback = false
		m.draft = ""
		m.editing = ""
		m.detail = detail{}
		m.selectFirst()
		if !m.s.Demo {
			m.refreshNow()
		}
	case tea.KeyMsg:
		key := v.String()
		if key == "ctrl+c" {
			if m.lookup != nil {
				m.lookup.cancel()
			}
			return m, tea.Quit
		}
		if m.lookup != nil {
			// Edits invalidate just this read. An actual submission remains
			// locked until we get its receipt.
			before := m.draft
			m.edit(v)
			if before != m.draft || key == "esc" && !v.Paste {
				m.lookup.cancel()
				m.lookup, m.busy, m.notice = nil, false, ""
			}
			return m, nil
		}
		if m.busy {
			return m, nil
		}
		m.queuedRef = ""
		if m.review && m.section == "issue" {
			cmd = m.reviewKey(v)
			return m, cmd
		}
		if m.review {
			switch key {
			case "tab":
				m.section = "issue"
				m.scroll = 0
				return m, m.load()
			case "?", "p", "a", "f", "q":
				return m, nil
			}
		}
		if m.section == "report" {
			m.notice = ""
			cmd = m.reportKey(key)
			return m, cmd
		}
		if key == "ctrl+r" || (key == "r" && !m.filter && m.section != "compose") {
			m.refreshNow()
			return m, nil
		}
		if m.filter {
			if key == "esc" {
				m.query = ""
				m.filter = false
			} else if key == "enter" {
				m.filter = false
			} else {
				m.query = typed(m.query, v)
			}
			m.selected = ""
			m.selectFirst()
			return m, nil
		}
		if !v.Paste && m.scrollReading(key) {
			return m, nil
		}
		if m.section == "compose" {
			if v.Paste && m.inline() {
				m.edit(v)
				return m, nil
			}
			if m.editChoice != nil {
				if v.Paste {
					return m, nil
				}
				switch key {
				case "enter":
					cmd = m.submit()
				case "esc":
					m.editChoice, m.notice, m.scroll = nil, "", 0
				case "a":
					if i, ok := m.current(); ok && m.editChoice.confirm == "" && m.validEdit(i) && supports(i, "follow-up") && !m.offline {
						ask := obj{"kind": "follow-up", "target": i.Target, "instructions": strings.TrimSpace(m.draft)}
						if canSuggest(i) {
							if utf8.RuneCountInString(m.draft) > 4000 {
								m.notice = "Shorten your question to 4,000 characters."
								return m, nil
							}
							ask = projectQuestion(i, strings.TrimSpace(m.draft))
							m.feedback = true
						}
						m.editing, m.editChoice = val(ask, "kind"), nil
						m.busy, m.notice = true, "Asking for a read-only reply…"
						cmd = sendReview(ask)
					}
				}
				return m, cmd
			}
			if m.editing == "run" && len(m.taskChoices) > 0 {
				switch key {
				case "enter":
					cmd = m.submit()
				case "esc":
					m.taskChoices = nil
					m.notice = ""
					m.scroll = 0
				case "left", "k":
					m.choice = max(0, m.choice-1)
					m.scroll = 0
				case "right", "j":
					m.choice = min(len(m.taskChoices)-1, m.choice+1)
					m.scroll = 0
				case "down":
					m.scroll++
				case "up":
					m.scroll = max(0, m.scroll-1)
				}
				return m, cmd
			}
			switch key {
			case "esc":
				m.section = m.returnTo
				if m.section == "inbox" {
					m.scroll = 0
				}
				m.draft = ""
				m.editing = ""
				m.feedback = false
				m.notice = ""
				m.selectFirst()
			case "enter", "ctrl+s":
				cmd = m.submit()
			case "up", "down":
				// In a comment the arrows move between the lines of the text.
				if longText(m.editing) {
					m.edit(v)
					break
				}
				if (key == "down") == (m.editing == "deliver" || m.inline()) {
					m.scroll++
				} else {
					m.scroll = max(0, m.scroll-1)
				}
			default:
				if m.editing == "deliver" {
					break
				}
				m.edit(v)
				if !m.inline() {
					m.scroll = 0
				}
			}
			return m, cmd
		}
		m.notice = ""
		if key == "q" {
			return m, tea.Quit
		}
		if key == "R" && !v.Paste && !m.offline && !m.review && (m.section == "inbox" || m.section == "notices") {
			return m.startReconcile("")
		}
		if !v.Paste && m.backgroundKey(key) {
			return m, nil
		}
		if key == "esc" || key == "left" {
			if m.section != "issue" {
				m.scroll = 0
			}
			switch m.section {
			case "palette":
				if m.moreOptions {
					m.moreOptions = false
					m.section = m.returnTo
					m.actions = m.menu(m.bound, true, false)
					m.choice = len(m.actions) - 1
					m.section = "palette"
					return m, nil
				}
				m.section = m.returnTo
			case "diff":
				m.section = "issue"
			case "issue":
				if m.fromReport {
					m.fromReport = false
					m.section = "report"
					m.scroll = m.reportPos
				} else {
					m.section = "inbox"
				}
			case "notices":
				m.section = "inbox"
			case "attempts":
				m.section = "issue"
				m.scroll = m.issuePos
			case "events":
				m.section = "attempts"
			case "tool":
				m.section = "events"
			default:
				m.query = ""
				m.attention = false
				m.selected = ""
				m.selectFirst()
			}
			m.selectFirst()
			return m, nil
		}
		if key == "tab" || v.Paste {
			kind, _ := m.prompt()
			if kind != "" {
				m.returnTo = m.section
				if kind == "run" {
					m.newTask()
				} else {
					cmd = m.action(kind)
				}
				if v.Paste && m.inline() {
					m.edit(v)
				}
				return m, cmd
			}
		}
		// In the archive, u moves the card back to the Inbox. No worker starts.
		if key == "u" && !v.Paste && !m.review && (m.section == "issue" || m.section == "inbox") {
			if i, ok := m.current(); ok && supports(i, "reopen") {
				m.returnTo = m.section
				cmd = m.action("reopen")
				return m, cmd
			}
		}
		// One key opens a draft of the worker: e for edit instructions, c for
		// a comment.
		if (key == "e" || key == "c") && !v.Paste && !m.review && (m.section == "issue" || m.section == "inbox") {
			if i, ok := m.current(); ok {
				kind := map[string]string{"e": "pull-edits", "c": "comment"}[key]
				if kind == "pull-edits" && i.Edits != nil && supports(i, kind) || kind == "comment" && i.Comment != nil && supports(i, kind) {
					m.returnTo = m.section
					cmd = m.action(kind)
					return m, cmd
				}
			}
		}
		if key == "e" && !v.Paste && !m.review && (m.section == "issue" || m.section == "inbox") {
			i, ok := m.current()
			if linked, label := m.editShortcut(i); ok && label != "" {
				cmd = m.focusLinkedCard(linked)
				return m, cmd
			}
			if ok && reviewTask(i) && !canEditReview(i) {
				m.notice = editUnavailable(i)
				return m, nil
			}
			if ok && hasLocalEdits(i) {
				m.returnTo = m.section
				kind := "review-edits"
				if i.Task == nil {
					kind = "follow-up"
				}
				cmd = m.action(kind)
				return m, cmd
			}
		}
		if !m.review && (m.section == "issue" || m.section == "inbox" || m.section == "diff") && (key == "d" || key == "v") {
			m.returnTo = m.section
			kind := "deliver"
			if key == "v" {
				kind = "diff"
			}
			cmd = m.action(kind)
			return m, cmd
		}
		if key == "?" || key == "a" || key == "f" || key == "p" {
			if m.section == "palette" {
				m.section = m.returnTo
				return m, nil
			}
			m.returnTo = m.section
			if key == "a" {
				returnWith := m.action("answer")
				return m, returnWith
			}
			if key == "f" {
				kind := "follow-up"
				if i, ok := m.current(); ok && canSuggest(i) && (i.Attention == nil || i.Attention.Kind != "verified") {
					kind = "suggest"
				}
				returnWith := m.action(kind)
				return m, returnWith
			}
			i, ok := m.current()
			m.bound = i
			m.moreOptions = false
			m.actions = m.menu(i, ok, false)
			m.choice = 0
			m.section = "palette"
			return m, nil
		}
		step := 0
		if key == "j" || key == "down" {
			step = 1
		}
		if key == "k" || key == "up" {
			step = -1
		}
		enter := key == "enter" || key == "right"
		switch m.section {
		case "inbox":
			if (key == "b" || key == "s") && m.hasReports() {
				cmd = m.reportCmd(map[string]string{"b": "brief", "s": "stats"}[key])
				break
			}
			if (key == "n" || enter && len(m.rows()) == 0) && m.canRun() {
				m.newTask()
				break
			}
			if key == "h" {
				m.archive = !m.archive
				m.selected = ""
				m.selectFirst()
				break
			}
			if key == "/" {
				m.filter = true
				break
			}
			if key == "!" {
				m.attention = !m.attention
				m.selected = ""
				m.selectFirst()
				break
			}
			rows := m.rows()
			if len(rows) == 0 {
				break
			}
			idx := slices.IndexFunc(rows, func(i client.Issue) bool { return i.Target.Ref() == m.selected })
			if step != 0 {
				idx = max(0, min(len(rows)-1, idx+step))
				m.selected = rows[idx].Target.Ref()
			}
			if enter && idx >= 0 {
				if m.offline {
					m.refreshNow()
					break
				}
				cmd = m.focusIssue()
			}
		case "diff":
			m.scroll = max(0, m.scroll+step)
		case "issue":
			m.scroll = max(0, m.scroll+step)
			if enter && len(m.detail.Executions) > 0 {
				m.issuePos = m.scroll
				m.section = "attempts"
				m.attempt = 0
				m.scroll = 0
			}
		case "attempts":
			m.attempt = max(0, min(len(m.detail.Executions)-1, m.attempt+step))
			if enter && m.trace() != nil {
				m.section = "events"
				m.history = nil
				m.loading = false
				m.settled = false
				m.after = 0
				m.event = 0
				m.tail = true
				cmd = m.more()
			}
		case "events":
			m.event = max(0, min(len(m.history)-1, m.event+step))
			if step != 0 {
				m.tail = m.event == len(m.history)-1
			}
			if enter && len(m.history) > 0 {
				m.section = "tool"
				m.scroll = 0
			}
		case "tool", "notices":
			m.scroll = max(0, m.scroll+step)
		case "palette":
			m.choice = max(0, min(len(m.actions)-1, m.choice+step))
			if enter {
				if id, yes := strings.CutPrefix(m.actions[m.choice], "reconcile "); yes {
					return m.startReconcile(id)
				}
				switch k := m.actions[m.choice]; k {
				case "more":
					m.moreOptions = true
					m.choice = 0
					m.actions = m.menu(m.bound, true, true)
				case "new":
					m.newTask()
				case "brief", "stats", "prs", "usage":
					cmd = m.reportCmd(k)
				case "retry connection":
					m.refreshNow()
				case "filter":
					m.filter = true
					m.section = "inbox"
				case "supervisor":
					m.scroll = 0
					m.section = "notices"
				case "toggle archive":
					m.section = "inbox"
					m.archive = !m.archive
					m.selected = ""
					m.selectFirst()
				case "needs attention":
					m.section = "inbox"
					m.attention = !m.attention
					m.selected = ""
					m.selectFirst()
				default:
					if i, _ := m.current(); i.Target != m.bound.Target && k != "back" {
						m.notice = "Target changed · reopen actions"
						break
					}
					cmd = m.action(k)
				}
			}
		}
	}
	return m, cmd
}

var accent = lipgloss.NewStyle().Foreground(lipgloss.Color("79")).Bold(true)
var dim = lipgloss.NewStyle().Foreground(lipgloss.Color("245"))
var highlight = lipgloss.NewStyle().Foreground(lipgloss.Color("222")).Bold(true)

func clipped(t string, w int) string { return ansi.Truncate(t, max(1, w), "…") }
func wrap(t string, w int) []string {
	return strings.Split(ansi.Wrap(safe(t), max(1, w), ""), "\n")
}
func windowStart(length, pos, h int) int { return max(0, min(pos-h/2, length-h)) }
func window(l []string, pos, h int) []string {
	start := windowStart(len(l), pos, h)
	return l[start:min(len(l), start+h)]
}
func columns(left, right []string, width int) []string {
	lines := make([]string, max(len(left), len(right)))
	for n := range lines {
		a, b := "", ""
		if n < len(left) {
			a = clipped(left[n], width)
		}
		if n < len(right) {
			b = right[n]
		}
		lines[n] = a + strings.Repeat(" ", max(0, width-ansi.StringWidth(a))) + dim.Render(" │ ") + b
	}
	return lines
}

func (m model) list(w, h int, compact bool) []string {
	var out []string
	selected := 0
	rows := m.rows()
	last := ""
	var headers []int
	counts := map[string]int{}
	for _, i := range rows {
		counts[group(i)]++
	}
	for _, i := range rows {
		if name := group(i); name != last {
			if last != "" && !compact {
				out = append(out, "")
			}
			if compact {
				headers = append(headers, len(out))
			}
			out = append(out, accent.Render(fmt.Sprintf("%s · %d", name, counts[name])))
			last = name
		}
		title := inboxTitle(i.Title)
		id := flat(refLabel(m.s, i))
		if subject := reviewSubject(i); subject != "" {
			title = subject
			if compact {
				if _, number, ok := strings.Cut(id, " #"); ok {
					title = "#" + number + "  " + title
				}
			}
		} else if i.PR != nil && strings.Contains(title, inboxTitle(i.PR.URL)) {
			id = flat(i.Target.IssueID)
		}
		state := flat(inboxState(i, m.s.AsOf))
		// An edit that a question started has the title of the question.
		// The name of the change goes in the line below it.
		if i.Change != "" {
			state += " · " + flat(i.Change)
		}
		info := state + " · " + id
		if i.PR != nil && id != i.Target.IssueID && i.Operation == nil {
			info = id + " · " + state
		}
		if i.Target.Ref() == m.selected {
			selected = len(out)
			out = append(out, highlight.Render("› "+clipped(title, w-2)))
			if !compact {
				out = append(out, "  "+clipped(info, w-2))
			}
		} else {
			out = append(out, "  "+clipped(title, w-2))
			if !compact {
				out = append(out, dim.Render("  "+clipped(info, w-2)))
			}
		}
	}
	if len(rows) == 0 {
		if m.query != "" || m.attention {
			out = append(out, "No matches", "Esc clears filters")
		} else {
			out = append(out, "", accent.Render("  Inbox clear"), "  No work waiting on you.")
			if m.canRun() {
				out = append(out, "", "  Tab  Start a task or paste a PR")
			}
			if m.hasReports() {
				out = append(out, "  b    Catch up", "  s    Quality and cost")
			}
			out = append(out, "  h    Show archive")
		}
	}
	if !compact && len(m.s.Notices) > 0 {
		out = append(out, "", accent.Render("Host notices"))
		for _, n := range m.s.Notices {
			out = append(out, wrap("! "+noticeText(m.s, n), w)...)
		}
	}
	visible := window(out, selected, h)
	// Leave a group header with its first row. Use a spare line for the preview.
	if compact && len(visible) > 1 && len(visible) < len(out) {
		if slices.Contains(headers, windowStart(len(out), selected, h)+len(visible)-1) {
			visible = visible[:len(visible)-1]
		}
	}
	return visible
}
func (m model) startReconcile(id string) (model, tea.Cmd) {
	if id == "" && len(reconcileChoices(m.s)) > 1 {
		m.returnTo = m.section
		m.section = "palette"
		m.moreOptions = false
		m.choice = 0
		m.actions = nil
		for _, n := range reconcileChoices(m.s) {
			m.actions = append(m.actions, "reconcile "+val(n, "noticeId"))
		}
		return m, nil
	}
	row, err := reconcileSelection(m.s, id)
	if err != nil {
		m.notice = err.Error()
		return m, nil
	}
	m.busy = true
	m.notice = "Checking GitHub…"
	return m, func() tea.Msg { r, e := reconcile(val(row, "noticeId")); return sent{r, e} }
}

func (m model) pane(w, h int) []string {
	var l []string
	idx := -1
	i, ok := m.current()
	if m.inline() && m.editing == "run" {
		return m.list(w, h, false)
	}
	if m.reading() || (ok && m.section == "inbox") {
		return m.readingPage(i, w, h).view()
	}
	if !ok && m.section != "palette" && m.section != "notices" && m.section != "compose" {
		if m.selected == "" {
			return []string{"Choose a task to inspect its progress."}
		}
		return []string{"Selection resolved.", "Esc to return to inbox"}
	}
	switch m.section {
	case "notices":
		for _, n := range m.s.Notices {
			l = append(l, wrap(noticeText(m.s, n), w)...)
		}
		for _, p := range m.s.Projects {
			l = append(l, flat(p.Name+"  "+projectState(p)))
		}
	case "diff":
		if m.diff.Target != i.Target {
			return []string{"Result changed. Refresh first."}
		}
		l = wrap(m.diff.Diff, w)
	case "palette":
		idx = m.choice
		l = slices.Clone(m.actions)
		for j, k := range l {
			l[j] = m.menuName(k)
		}
	case "attempts":
		idx = m.attempt
		for n, e := range m.detail.Executions {
			if m.review {
				l = append(l, fmt.Sprintf("Review %d  ·  %s", len(m.detail.Executions)-n, val(e, "state")))
			} else {
				l = append(l, val(e, "role")+"  "+val(e, "state")+"  "+val(e, "executionId"))
			}
		}
	case "events":
		idx = m.event
		for _, e := range m.history {
			l = append(l, val(e, "kind")+" "+val(e, "tool")+" "+val(e, "outcome")+" "+val(e, "summary"))
		}
	case "tool":
		l = m.eventLines(w)
	case "compose":
		if m.editing == "run" {
			if len(m.taskChoices) == 0 {
				l = wrap("New task\nWhat should Pi do?\n\n> "+m.draft+"▏", w)
				start := max(0, len(l)-h-m.scroll)
				return l[start:min(len(l), start+h)]
			}
			choice := m.taskChoices[m.choice]
			if choice.Action["kind"] == "review-batch" {
				l = wrap(batchText(choice), w)
				break
			}
			if choice.Action["kind"] == "review" {
				l = wrap(choice.Label+"\n"+choice.Location, w)
				break
			}
			l = wrap(fmt.Sprintf("Workspace %d/%d\n%s\n%s\n\n%s", m.choice+1, len(m.taskChoices), choice.Label, choice.Location, m.draft), w)
			break
		}
		if m.editing == "deliver" {
			l = wrap(m.delivery.text(), w)
			start := min(m.scroll, max(0, len(l)-h))
			return l[start:min(len(l), start+h)]
		}
		question := ""
		switch m.editing {
		case "answer":
			question = m.bound.Attention.Summary
		case "follow-up":
			question = "Send new instructions"
		case "reject-plan":
			question = "Type approve to proceed, or describe what must change."
		}
		l = append(l, wrap(m.menuName(m.editing)+" · "+refLabel(m.s, m.bound), w)...)
		if question != "" {
			l = append(l, wrap(question, w)...)
		}
		l = append(l, "")
		l = append(l, wrap("> "+m.draft+"▏", w)...)
		start := max(0, len(l)-h-m.scroll)
		return l[start:min(len(l), start+h)]
	default:
		l = m.contextLines(i, w)
	}
	if len(l) == 0 {
		return []string{"No recorded detail yet"}
	}
	if idx >= 0 {
		lines := make([]string, len(l))
		for n, x := range l {
			t := clipped(flat(x), w-2)
			if n == idx {
				lines[n] = highlight.Render("› " + t)
			} else {
				lines[n] = "  " + t
			}
		}
		return window(lines, idx, h)
	}
	start := min(m.scroll, max(0, len(l)-h))
	return l[start:min(len(l), start+h)]
}
func (m model) canRun() bool {
	return !m.s.Demo && !m.review && cli != nil && slices.Contains(cli.Meta.Commands, "run")
}

type screenLayout struct {
	title         string
	body          int
	field, status []string
	hints         string
}

func (m model) layout(w, h int) screenLayout {
	body := h - 4
	title := m.inboxHeading(w)
	if m.inline() {
		title = m.inputTitle()
		if m.editing != "run" {
			title += " · " + refLabel(m.s, m.bound)
		}
	}
	if m.section == "palette" {
		title = "Actions · " + inboxTitle(m.bound.Title)
		if m.moreOptions || m.selected == "" {
			title = "Inbox options"
		}
	}
	if m.section == "issue" || m.section == "diff" {
		if i, ok := m.current(); ok {
			title = refLabel(m.s, i) + " · " + inboxState(i, m.s.AsOf)
		}
	}
	if m.background() {
		if i, ok := m.current(); ok {
			title = refLabel(m.s, i) + " · Full context"
			if m.section == "plan" {
				var plan savedPlan
				if m.detail.Issue.Target == i.Target {
					plan, _ = parsePlan(m.detail.Plan)
				}
				title = refLabel(m.s, i) + " · " + plan.label()
			}
		}
	}
	if m.section == "report" {
		title = map[string]string{"brief": "Brief", "stats": "Quality and cost", "usage": "Model calls", "prs": "Linked PRs"}[m.report.Kind]
	}
	if m.s.Demo {
		title = "SAMPLE DATA  ·  " + m.section
	}
	if m.offline {
		title = "OFFLINE  ·  retrying automatically"
		if m.timedOut {
			title = "Refresh timed out · retrying"
		}
	}
	status := m.notice
	if status == "" {
		status = fmt.Sprintf("%s  ·  %d project", strings.ToUpper(m.section), len(m.s.Projects))
		if len(m.s.Projects) != 1 {
			status += "s"
		}
		if m.section == "inbox" && m.query != "" {
			status += "/ " + m.query
		}
	}
	if m.filter {
		status = "Search / " + m.query + "▏"
	}
	hints := "↑↓ select  ? actions  q quit"
	if m.hasReports() {
		hints = "↑↓ select  b brief  ? actions  q quit"
	}
	if m.section == "inbox" && w < 55 {
		hints = "↑↓ select  ↵ focus  ? actions  q quit"
	}
	if m.section == "inbox" && len(m.rows()) == 0 {
		hints = "? options  q quit"
		if m.canRun() {
			hints = "↵ new task  " + hints
		}
	}
	if m.section != "inbox" {
		hints = "↑↓ scroll  ↵ runs  ? more  Esc back"
	}
	if m.section == "issue" && m.notice == "" {
		status = "PgUp/PgDn page  ·  Home/End jump"
		if w < 80 {
			status = "Space page · G end · g top"
		}
		if len(m.detail.Executions) == 0 {
			hints = "↑↓ scroll  ? actions  Esc back"
		}
		if i, ok := m.current(); ok && supports(i, "answer") {
			status = "Tab answer · Space page · G end"
		}
	}
	if m.section == "attempts" || m.section == "events" {
		hints = "↑↓ move  ↵ inspect  Esc back"
	}
	if m.section == "tool" || m.section == "notices" || m.background() {
		hints = "↑↓ scroll  Esc back"
	}
	if m.background() && m.notice == "" {
		status = "Space page · G end · g top"
	}
	if m.section == "report" {
		hints = "↑↓ scroll  Esc back"
		status = "b brief  s stats"
		if m.report.Kind == "stats" {
			status = "b brief"
		}
		if m.report.Cursor != nil {
			status = "m mark read   s stats"
		}
		if m.report.Kind != "usage" && cli != nil && slices.Contains(cli.Meta.Capabilities, "usage") {
			status += "  u model calls"
		}
		if m.notice != "" {
			status = m.notice
		}
	}
	if i, ok := m.current(); ok && (m.section == "issue" || m.section == "diff") && hasLocalDiff(i) {
		hints = "v diff  f follow up  Esc back"
		if slices.Contains(i.Actions, "deliver") {
			hints = "v diff  d make PR  f follow  Esc back"
		}
	}
	if m.section == "compose" {
		hints = "↵ send  ↑↓ scroll  Esc cancel"
		if m.editing == "deliver" {
			hints = "↵ push and open PR  ↑↓ scroll  Esc cancel"
		}
		if m.editing == "comment" {
			hints = "↵ post comment  ↑↓ line  Esc cancel"
		}
		if m.editing == "pull-edits" {
			hints = "↵ start edits  ↑↓ line  Esc cancel"
		}
		if m.holdsDraft() {
			hints = "↵ accept draft  ^U clear  Esc cancel"
		}
		if m.editChoice != nil {
			hints = "↵ start edits  Esc edit  a ask only"
			if w >= 47 {
				hints += "  ↑↓ scroll"
			}
			if m.editChoice.confirm != "" {
				hints = "↵ confirm  Esc cancel"
			}
		} else if m.explicitEdit(m.bound) {
			hints = "↵ preview edits  Esc cancel"
		} else if m.editing == "follow-up" || m.feedback {
			hints = "↵ interpret reply  Esc cancel"
		}
		if m.inline() && m.notice == "" {
			status = "Ctrl-J new line  ·  ←→ edit"
		}
		if m.editing == "run" {
			hints = "↵ preview  Esc cancel"
			if len(m.taskChoices) > 0 {
				hints = "↵ start  ↑↓ scroll  Esc edit"
			}
			if len(m.taskChoices) == 1 && m.taskChoices[0].Action["kind"] == "review-batch" {
				hints = "↵ start reviews  ↑↓ scroll  Esc edit"
			}
			if len(m.taskChoices) > 1 {
				hints = "←→ choose  ↵ start  Esc edit"
			}
		}
	}
	if m.section == "palette" {
		hints = "↵ choose  Esc cancel"
	}
	if m.editChoice != nil {
		title = "Local edits · " + refLabel(m.s, m.bound)
		if m.editChoice.confirm != "" {
			title = "Confirm · " + refLabel(m.s, m.bound)
		}
	}
	if m.review {
		title = "REVIEW  ·  " + map[string]string{"attempts": "Reviewer runs", "events": "Run history", "tool": "Event details"}[m.section]
		status = "Tab  Return to findings"
		hints = "↑↓ move  ↵ open  Esc back"
		if m.section == "tool" {
			hints = "↑↓ scroll  Esc back"
		}
	}
	if !m.review && !m.filter && (m.section == "inbox" || m.section == "notices") {
		if notices := reconcileChoices(m.s); len(notices) > 0 {
			hints = "R reconcile  " + hints
			if m.notice == "" {
				status = "! " + flat(val(notices[0], "summary"))
			}
		}
	}
	if m.section == "inbox" && m.archive {
		status = "ARCHIVE · " + status
	}
	if m.section == "inbox" && !m.s.Demo && cli != nil && len(cli.Meta.Commands) == 0 {
		status = "READ ONLY  ·  " + status
	}
	if m.offline {
		status = "Cannot reach workgraphd"
		if m.timedOut {
			status = "Waiting for workgraphd"
		}
		if asOf, err := time.Parse(time.RFC3339, m.s.AsOf); err == nil {
			last := "Last update " + asOf.Local().Format("15:04:05")
			if ansi.StringWidth(last+" · "+status) <= w {
				status = last + " · " + status
			} else {
				status = last
			}
		}
		hints = "r retry  ·  Esc back  ·  q quit"
		if m.section == "compose" {
			status = "Draft kept · waiting for workgraphd"
			hints = "↵ retry connection  ·  Esc discard"
		} else if m.filter {
			hints = "Ctrl-R retry  ·  Esc back"
		}
	}
	if m.refreshing {
		status = "Checking connection…"
	}
	var field []string
	// Reading panes show the action and editor next to the text they apply to.
	if m.inline() && !m.reading() {
		field = m.field(w, h)
	} else if kind, placeholder := m.prompt(); kind != "" && !m.reading() {
		field = []string{highlight.Render("Tab › ") + dim.Render(placeholder)}
		if m.section == "inbox" && !m.archive && m.query == "" && m.notice == "" && !m.refreshing {
			status = "/ search  h archive  ! needs you"
			if w < 55 && len(m.rows()) > 0 {
				status = "Tab New task  / search  h archive"
				field = nil
			}
		}
	}
	if len(field) > 0 && h > 6 {
		body = max(0, h-4-len(field))
	} else {
		field = nil
	}
	statusLines := []string{flat(status)}
	if m.notice != "" && status == m.notice && body > 5 {
		wrapped := wrap(flat(status), w)
		if len(wrapped) > 1 {
			statusLines = wrapped[:min(len(wrapped), body-3, 6)]
			body -= len(statusLines) - 1
		}
	}
	return screenLayout{title, body, field, statusLines, hints}
}

func (m model) View() string {
	w, h := max(m.w, 8), max(m.h, 5)
	if m.review && m.section == "issue" {
		return m.reviewView(w, h)
	}
	layout := m.layout(w, h)
	body, hints := layout.body, layout.hints
	var lines []string
	if m.section == "report" {
		all, refs := m.reportLines(w)
		pos := min(m.scroll, len(all)-1)
		if pos >= 0 && refs[pos] != "" {
			all[pos] = highlight.Render("› " + strings.TrimPrefix(all[pos], "  "))
			if !m.offline {
				hints = "↑↓ scroll  ↵ open  Esc back"
			}
		} else if pos >= 0 {
			all[pos] = accent.Render(all[pos])
		}
		lines = window(all, max(0, pos), body)
	} else if m.splitView() {
		left := min(w*2/5, 52)
		lines = columns(m.list(left, body, false), m.pane(w-left-3, body), left)
	} else if m.section == "inbox" {
		if list := m.abovePreview(w, body); len(list) > 0 {
			lines = append(list, m.pane(w, body-len(list))...)
		} else {
			lines = m.list(w, body, false)
		}
	} else {
		lines = m.pane(w, body)
	}
	for len(lines) < body {
		lines = append(lines, "")
	}
	out := []string{accent.Render(layout.title), strings.Repeat("─", w)}
	out = append(out, lines[:body]...)
	out = append(out, layout.field...)
	for _, line := range layout.status {
		out = append(out, highlight.Render(line))
	}
	out = append(out, dim.Render(hints))
	for n, x := range out {
		out[n] = clipped(x, w)
	}
	return strings.Join(out, "\n")
}
