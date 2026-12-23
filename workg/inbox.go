package main

import (
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
	"github.com/gjtorikian/workgraph/workg/client"
)

var inboxGroups = [...]string{"Needs you", "Ready", "Reviewing", "Working", "Queued", "Archive"}

func attentionGroup(kind string) string {
	switch kind {
	case "review-ready", "verified", "delivered":
		return "Ready"
	default:
		return "Needs you"
	}
}

// The API reports both finished results and questions as attention events.
// Only the latter block progress. A queued task also has displayState=ready,
// which means it can start, not that it has produced a result.
func group(i client.Issue) string {
	if i.Unconfirmed {
		return "Needs you"
	}
	if i.Attention != nil {
		if i.PR != nil && i.PR.Changed && i.PR.State == "OPEN" {
			return "Needs you"
		}
		return attentionGroup(i.Attention.Kind)
	}
	if i.State == "done" {
		return "Archive"
	}
	if i.Task != nil {
		switch i.Task.State {
		case "queued":
			return "Queued"
		case "delivered", "verified":
			return "Ready"
		case "working":
			// Older hosts stored a request ending in /changes as a plain
			// read-only task. Keep its actual tools and permissions intact.
			if reviewTask(i) || i.Task.Mode == "inspect" && singleReview.MatchString(strings.TrimSpace(i.Title)) {
				return "Reviewing"
			}
		}
	}
	if i.State == "reviewing" || i.Phase != nil && (*i.Phase == "reviewing" || *i.Phase == "verifying") {
		return "Reviewing"
	}
	if i.Task != nil && i.Task.State == "working" {
		// Older hosts have no coordinator phase for one-off work.
		if i.Phase == nil && (val(i.Current, "role") == "reviewer" || val(i.Current, "role") == "verifier") {
			return "Reviewing"
		}
	} else if i.State == "ready" || i.Label() == "queued" {
		return "Queued"
	}
	return "Working"
}

// An unfinished edit represents its completed review in the default Inbox.
// Keep the snapshot intact for navigation, explicit lookups and JSON.
func inboxItems(issues []client.Issue, all bool) []client.Issue {
	if all {
		return issues
	}
	editing := make(map[client.EditSource]bool)
	for _, i := range issues {
		if unfinishedEdit(i) {
			editing[*i.Task.EditSource] = true
		}
	}
	items := make([]client.Issue, 0, len(issues))
	for _, i := range issues {
		name := group(i)
		if name == "Archive" {
			continue
		}
		if name == "Ready" && i.Target.ProjectID == "tasks" && reviewTask(i) && i.Task.State == "delivered" &&
			i.PR.Head != "" && !i.PR.Changed && editing[client.EditSource{IssueID: i.Target.IssueID, Head: i.PR.Head}] {
			continue
		}
		items = append(items, i)
	}
	return items
}

func groups(rows []client.Issue) []client.Issue {
	buckets := make(map[string][]client.Issue)
	for _, i := range rows {
		name := group(i)
		buckets[name] = append(buckets[name], i)
	}
	out := make([]client.Issue, 0, len(rows))
	for _, name := range inboxGroups {
		out = append(out, buckets[name]...)
	}
	return out
}

func (m model) inboxHeading(w int) string {
	items := inboxItems(m.s.Issues, m.archive)
	counts := map[string]int{}
	for _, i := range items {
		counts[group(i)]++
	}
	parts := []string{}
	for _, name := range inboxGroups {
		if counts[name] == 0 || name == "Archive" {
			continue
		}
		label := strings.ToLower(name)
		if name == "Needs you" {
			label = "need you"
		}
		parts = append(parts, fmt.Sprintf("%d %s", counts[name], label))
	}
	if n := len(m.s.Notices); n > 0 {
		parts = append(parts, fmt.Sprintf("! %d", n))
	}
	if len(parts) == 0 {
		return "Inbox"
	}
	summary := strings.Join(parts, " · ")
	if ansi.StringWidth("Inbox · "+summary) <= w {
		return "Inbox · " + summary
	}
	if ansi.StringWidth(summary) <= w {
		return summary
	}
	// A narrow header must not cut a count or imply queued tasks are active.
	label := fmt.Sprintf("Inbox · %d items", len(items)-counts["Archive"])
	if counts["Needs you"] > 0 {
		label = fmt.Sprintf("Inbox · %d need you", counts["Needs you"])
	}
	if n := len(m.s.Notices); n > 0 {
		label += fmt.Sprintf(" · ! %d", n)
	}
	return label
}
func humanState(i client.Issue) string {
	if i.Task != nil {
		switch i.Task.State {
		case "verified":
			if i.Status == "closed" {
				return "verified locally"
			}
		case "queued":
			if len(i.Task.WaitingFor) > 0 {
				return "waiting for " + inboxTitle(i.Task.WaitingFor[0])
			}
			if i.Task.QueuePosition > 0 {
				return "queued #" + strconv.Itoa(i.Task.QueuePosition)
			}
			return "queued"
		case "working":
			if fetchingReview(i) {
				return "fetching PR"
			}
			if i.PR != nil && i.PR.Changed {
				return "working on " + i.PR.Head[:min(8, len(i.PR.Head))]
			}
			if i.Label() == "working" && val(i.Current, "state") == "working" {
				switch val(i.Current, "role") {
				case "planner":
					return "planning"
				case "implementer":
					return "implementing"
				case "reviewer":
					return "reviewing"
				case "verifier":
					return "verifying"
				}
				if reviewTask(i) {
					return "reviewing"
				}
				if group(i) == "Reviewing" && i.Task.Mode == "inspect" {
					return "reading local files"
				}
			}
		}
	}
	if i.PR != nil && i.PR.Changed && i.PR.State == "OPEN" && (i.Attention == nil || i.Attention.Kind == "review-ready" || i.Attention.Kind == "delivered") {
		return "new commits"
	}
	label := i.Label()
	// A draft of the worker waits for the operator. Tell that in the row.
	if label == "delivered" && i.Edits != nil && supports(i, "pull-edits") {
		return "edits ready to start"
	}
	if label == "delivered" && i.Comment != nil && supports(i, "comment") {
		return "comment ready to post"
	}
	if label == "delivered" && reviewTask(i) {
		return "review ready"
	}
	if label == "delivered" && editSource(i) != nil && i.PR != nil {
		if i.PR.Head == i.Task.EditSource.Head {
			return "already current"
		}
		return "pushed"
	}
	if name, ok := map[string]string{
		"decision": "question", "review-ready": "review ready", "review-failed": "review failed",
		"verified": "verified locally", "plan": "check plan", "ready": "queued",
		"quiet": "quiet 90s+", "unknown": "no worker report",
		"delivered": "result ready", "escalated": "needs help", "unreviewed": "needs review",
	}[label]; ok {
		return name
	}
	return strings.ReplaceAll(label, "-", " ")
}

// The most recent trace may belong to a previous step. In particular, a
// coordinator check has no worker and should never show a quiet author.
func currentStepWorker(i client.Issue) bool {
	if i.Operation == nil {
		return true
	}
	role := val(i.Current, "role")
	switch i.Operation.Name {
	case "drafting comment":
		return role == "agent"
	case "planning":
		return role == "planner"
	case "reviewing plan":
		return role == "plan_critic"
	case "implementing":
		return role == "implementer"
	case "revising":
		return role == "revision"
	case "independent review", "rechecking blockers":
		return role == "reviewer"
	case "finalizing":
		return role == "finalizer"
	default:
		return false
	}
}

func stepStatus(i client.Issue, asOf string) string {
	if i.Unconfirmed || i.Attention != nil || i.State == "done" {
		return ""
	}
	name, start := "", ""
	if op := i.Operation; op != nil {
		name, start = flat(op.Name), op.StartedAt
	} else if i.Task == nil && i.Status == "in_progress" && i.Phase != nil {
		role, state := val(i.Current, "role"), val(i.Current, "state")
		switch *i.Phase {
		case "planning", "implementing", "revising", "verifying", "reviewing":
			name = *i.Phase
		default:
			return ""
		}
		if state == "working" || state == "quiet" {
			phase := map[string]string{"planner": "planning", "implementer": "implementing", "revision": "revising", "reviewer": "reviewing", "verifier": "verifying"}[role]
			if phase == name {
				start = val(i.Current, "startedAt")
				if role == "reviewer" {
					name = "independent review"
				}
			}
		}
	}
	if name == "" {
		return ""
	}
	now, err := time.Parse(time.RFC3339, asOf)
	if at, e := time.Parse(time.RFC3339, start); e == nil && err == nil && !now.Before(at) {
		name += " · " + now.Sub(at).Truncate(time.Second).String()
	}
	if val(i.Current, "state") == "quiet" && currentStepWorker(i) {
		name += " · quiet 90s+"
	}
	return name
}

func inboxState(i client.Issue, asOf string) string {
	state := stepStatus(i, asOf)
	if state == "" {
		state = humanState(i)
	}
	if op := i.Operation; op != nil && op.Reason != "" {
		state += " · " + flat(op.Reason)
	}
	return state
}

func refLabel(s client.Snapshot, i client.Issue) string {
	if i.PR != nil {
		return prLabel(i.PR)
	}
	if i.Task != nil {
		return "Tasks / " + i.Target.IssueID
	}
	return s.Name(i.Target.ProjectID) + " / " + i.Target.IssueID
}

// A pasted GitHub link can fill the whole title on a phone. Use the same
// short reference as Slack here, keeping the original in show and JSON.
var githubItem = regexp.MustCompile(`(?i)https://github\.com/([\w.-]+/[\w.-]+)/(?:pull|issues)/([1-9]\d*)\b(?:#(?:discussion_r|issuecomment-|pullrequestreview-)\d+)?`)

func inboxTitle(title string) string {
	return githubItem.ReplaceAllString(flat(title), "$1#$2")
}

func supports(i client.Issue, action string) bool { return slices.Contains(i.Actions, action) }
func canSuggest(i client.Issue) bool {
	return i.Task == nil && supports(i, "review-again") && i.PR != nil && i.PR.Head != "" && !i.PR.Changed
}

// draftAction returns the action that starts or posts a draft of the worker,
// or an empty text. Edit instructions come before a comment.
func draftAction(i client.Issue) string {
	if i.Edits != nil && supports(i, "pull-edits") {
		return "pull-edits"
	}
	if i.Comment != nil && supports(i, "comment") {
		return "comment"
	}
	return ""
}
func (m model) prompt() (kind, placeholder string) {
	if m.offline || m.review || m.filter {
		return "", ""
	}
	switch m.section {
	case "inbox":
		if m.canRun() {
			return "run", "New task…"
		}
	case "issue", "diff":
		i, ok := m.current()
		if !ok {
			return "", ""
		}
		switch {
		case supports(i, "answer"):
			return "answer", "Answer this question…"
		case draftAction(i) == "pull-edits":
			return "pull-edits", "Start edits…"
		case draftAction(i) == "comment":
			return "comment", "Post comment…"
		case reviewTask(i) && supports(i, "follow-up"):
			if canEditReview(i) {
				return "follow-up", "Ask or request edits…"
			}
			return "follow-up", "Ask about this review (read-only)…"
		case i.Task != nil && supports(i, "review-again") && supports(i, "follow-up"):
			return "follow-up", "Ask about this review or type re-review now…"
		case canSuggest(i):
			return "suggest", "Ask or request edits…"
		case supports(i, "reject-plan"):
			return "reject-plan", "Type approve or suggest changes…"
		case supports(i, "follow-up") && !supports(i, "review") && !supports(i, "review-again"):
			if i.Attention != nil && i.Attention.Kind == "verified" {
				if canPushEdits() && editSource(i) != nil && i.Status != "closed" {
					return "follow-up", "Type push or suggest changes…"
				}
				if i.Task != nil && !supports(i, "deliver") {
					return "follow-up", "Suggest local changes…"
				}
				if i.PR != nil {
					return "follow-up", "Type push or suggest changes…"
				}
				return "follow-up", "Suggest changes or make a PR…"
			}
			return "follow-up", "Send a follow-up…"
		}
	}
	return "", ""
}
func (m model) hasReports() bool {
	return !m.review && !m.s.Demo && cli != nil && slices.Contains(cli.Meta.Capabilities, "brief")
}
func (m model) menu(i client.Issue, selected, more bool) []string {
	if m.offline {
		return []string{"retry connection"}
	}
	var out []string
	if !more && !m.review {
		for _, n := range reconcileChoices(m.s) {
			out = append(out, "reconcile "+val(n, "noticeId"))
		}
	}
	if more || !selected {
		if m.canRun() {
			out = append(out, "new")
		}
		if m.hasReports() {
			out = append(out, "brief", "prs", "stats")
			if slices.Contains(cli.Meta.Capabilities, "usage") {
				out = append(out, "usage")
			}
		}
		out = append(out, "filter", "needs attention", "toggle archive", "supervisor")
		if selected {
			for _, k := range []string{"halt", "delete"} {
				if supports(i, k) {
					out = append(out, k)
				}
			}
		}
		return out
	}
	if m.section == "inbox" {
		out = append(out, "inspect")
	}
	if canSuggest(i) {
		out = append(out, "suggest")
	}
	if canEditReview(i) {
		out = append(out, "review-edits")
	}
	if _, saved := m.savedEdit(i); saved || hasLocalDiff(i) {
		out = append(out, "diff")
	}
	for _, k := range []string{"answer", "approve-plan", "reject-plan", "deliver", "comment", "pull-edits", "review-again", "review", "follow-up", "resume", "close", "reopen", "merge"} {
		if k == "review" && supports(i, "review-again") {
			continue
		}
		if supports(i, k) {
			out = append(out, k)
		}
	}
	if len(m.detail.Executions) > 0 && m.section == "issue" {
		out = append(out, "attempts")
	}
	if len(m.s.Notices) > 0 {
		out = append(out, "supervisor")
	}
	return append(out, "more")
}
func (m model) menuName(k string) string {
	if id, ok := strings.CutPrefix(k, "reconcile "); ok {
		if n, err := reconcileSelection(m.s, id); err == nil {
			return "Reconcile · " + flat(val(n, "summary"))
		}
		return "Notice resolved"
	}
	if k == "toggle archive" && m.archive {
		return "Hide archive"
	}
	if k == "needs attention" && m.attention {
		return "Show all active work"
	}
	if k == "review-edits" {
		return "Start local edits…"
	}
	if k == "suggest" && hasLocalEdits(m.bound) {
		return "Ask or request edits…"
	}
	if k == "follow-up" && reviewTask(m.bound) {
		if canEditReview(m.bound) {
			return "Ask or request edits…"
		}
		return "Ask about this review…"
	}
	if k == "follow-up" && (supports(m.bound, "review") || supports(m.bound, "review-again")) {
		return "Start local edits…"
	}
	if k == "close" && m.bound.Attention != nil && m.bound.Attention.Kind == "verified" {
		return "Keep local and archive"
	}
	if name, ok := map[string]string{
		"inspect": "Focus details", "attempts": "Inspect runs and tools", "suggest": "Ask about this review…",
		"answer": "Answer question…", "deliver": "Make a PR…", "follow-up": "Send a follow-up…", "comment": "Post comment…", "pull-edits": "Start edits…",
		"diff": "Inspect local diff", "close": "Archive result", "review": "Review privately", "review-again": "Review latest commit",
		"merge": "Approve and merge", "reject-plan": "Suggest a plan change…", "approve-plan": "Approve plan",
		"halt": "Stop work", "delete": "Delete issue and history", "resume": "Resume work", "reopen": "Move back from archive",
		"new": "New task…", "filter": "Search Inbox…", "toggle archive": "Show archive", "supervisor": "Host and project status",
		"needs attention": "Only show needs you", "more": "More options…", "retry connection": "Retry connection",
		"brief": "Catch up", "prs": "Linked PRs", "stats": "Quality and cost", "usage": "Model calls",
	}[k]; ok {
		return name
	}
	return k
}
func (m *model) newTask() {
	m.editing = "run"
	m.planError = ""
	m.draft = ""
	m.taskChoices = nil
	m.returnTo = "inbox"
	m.section = "compose"
	m.scroll = 0
	m.draftCursor = 0
	m.feedback = false
	m.bound, _ = m.current()
}

// draftAnswer returns the reply that the host drafted for a pending decision.
// It is one line of text from the host. Remove control characters from it.
func draftAnswer(i client.Issue) string {
	if i.Attention == nil || i.Attention.Kind != "decision" {
		return ""
	}
	return strings.TrimSpace(strings.ReplaceAll(safe(i.Attention.Suggested), "\n", " "))
}

// holdsDraft reports whether the answer field holds the host's draft with no
// change from the operator.
func (m model) holdsDraft() bool {
	return m.section == "compose" && m.editing == "answer" && m.draft != "" && m.draft == draftAnswer(m.bound)
}
func (m model) inline() bool {
	return m.section == "compose" && m.editChoice == nil && (m.editing == "review-edits" || m.editing == "answer" || m.editing == "follow-up" || longText(m.editing) || m.editing == "reject-plan" || m.feedback || m.editing == "run" && len(m.taskChoices) == 0)
}
func (m model) inputTitle() string {
	switch {
	case m.editing == "review-edits":
		return "Local edits"
	case m.feedback:
		return "Private review"
	case m.editing == "answer":
		return "Answer"
	case m.editing == "comment":
		return "Comment"
	case m.editing == "pull-edits":
		return "Edit instructions"
	case m.editing == "reject-plan":
		return "Plan reply"
	case m.editing == "run":
		return "New task"
	case reviewTask(m.bound):
		return "Review reply"
	case m.bound.Task != nil && supports(m.bound, "review-again"):
		return "Private review"
	case supports(m.bound, "review") || supports(m.bound, "review-again"):
		return "Start local edits"
	default:
		return "Follow-up"
	}
}

// A word has letters, digits and underscores. With `space`, only white space
// divides words, as for Ctrl-W in a shell.
func inWord(r rune, space bool) bool {
	if space {
		return !unicode.IsSpace(r)
	}
	return unicode.IsLetter(r) || unicode.IsDigit(r) || r == '_'
}
func wordLeft(text []rune, cursor int, space bool) int {
	for cursor > 0 && !inWord(text[cursor-1], space) {
		cursor--
	}
	for cursor > 0 && inWord(text[cursor-1], space) {
		cursor--
	}
	return cursor
}
func wordRight(text []rune, cursor int) int {
	for cursor < len(text) && !inWord(text[cursor], false) {
		cursor++
	}
	for cursor < len(text) && inWord(text[cursor], false) {
		cursor++
	}
	return cursor
}

// edit applies one key to the text field. The field has the usual keys of a
// shell prompt. A terminal sends Option with an arrow as an arrow with Alt,
// or as Esc and a letter.
func (m *model) edit(k tea.KeyMsg) {
	text := []rune(m.draft)
	cursor := min(m.draftCursor, len(text))
	var add string
	var letter rune
	if k.Alt && k.Type == tea.KeyRunes && len(k.Runes) == 1 {
		letter = unicode.ToLower(k.Runes[0])
	}
	switch {
	case k.Type == tea.KeyCtrlLeft, k.Alt && k.Type == tea.KeyLeft, letter == 'b':
		cursor = wordLeft(text, cursor, false)
	case k.Type == tea.KeyCtrlRight, k.Alt && k.Type == tea.KeyRight, letter == 'f':
		cursor = wordRight(text, cursor)
	case k.Type == tea.KeyCtrlW, k.Alt && (k.Type == tea.KeyBackspace || k.Type == tea.KeyCtrlH):
		start := wordLeft(text, cursor, k.Type == tea.KeyCtrlW)
		text = slices.Delete(text, start, cursor)
		cursor = start
	case letter == 'd', k.Alt && k.Type == tea.KeyDelete:
		text = slices.Delete(text, cursor, wordRight(text, cursor))
	case k.Type == tea.KeyCtrlK:
		end := cursor
		for end < len(text) && text[end] != '\n' {
			end++
		}
		// At the end of a line, remove the line break.
		if end == cursor && end < len(text) {
			end++
		}
		text = slices.Delete(text, cursor, end)
	case k.Alt && k.Type == tea.KeyRunes:
		// A different Alt key is a command, not text.
	default:
		switch k.Type {
		case tea.KeyLeft, tea.KeyCtrlB:
			cursor = max(0, cursor-1)
		case tea.KeyRight, tea.KeyCtrlF:
			cursor = min(len(text), cursor+1)
		case tea.KeyHome, tea.KeyCtrlA:
			cursor = lineStart(text, cursor)
		case tea.KeyEnd, tea.KeyCtrlE:
			cursor = lineEnd(text, cursor)
		case tea.KeyUp:
			// Keep the column. A shorter line puts the cursor at its end.
			if start := lineStart(text, cursor); start > 0 {
				above := lineStart(text, start-1)
				cursor = min(above+cursor-start, start-1)
			}
		case tea.KeyDown:
			if end := lineEnd(text, cursor); end < len(text) {
				cursor = min(end+1+cursor-lineStart(text, cursor), lineEnd(text, end+1))
			}
		case tea.KeyCtrlU:
			text = nil
			cursor = 0
		case tea.KeyDelete, tea.KeyCtrlD:
			if cursor < len(text) {
				text = slices.Delete(text, cursor, cursor+1)
			}
		case tea.KeyCtrlH, tea.KeyBackspace:
			if cursor > 0 {
				text = slices.Delete(text, cursor-1, cursor)
				cursor--
			}
		case tea.KeyCtrlJ:
			add = "\n"
		case tea.KeySpace:
			add = " "
		case tea.KeyRunes:
			add = safe(string(k.Runes))
		}
	}
	if add != "" {
		if len(m.draft)+len(add) > 80000 {
			m.notice = "Message too long"
			return
		}
		text = slices.Insert(text, cursor, []rune(add)...)
		cursor += utf8.RuneCountInString(add)
	}
	next := string(text)
	if m.draft != next && m.editing == "run" && m.notice == m.planError {
		m.notice, m.planError = "", ""
	}
	m.draft = next
	m.draftCursor = cursor
}

// lineStart and lineEnd give the limits of the line of text that has the
// cursor. A line ends at a line break, not where the screen wraps it.
func lineStart(text []rune, cursor int) int {
	for cursor > 0 && text[cursor-1] != '\n' {
		cursor--
	}
	return cursor
}
func lineEnd(text []rune, cursor int) int {
	for cursor < len(text) && text[cursor] != '\n' {
		cursor++
	}
	return cursor
}

// longText is true for an action whose field starts with a draft of the
// worker that has several lines. The arrows then move between the lines.
func longText(kind string) bool { return kind == "comment" || kind == "pull-edits" }
func (m model) field(w, h int) []string {
	text := []rune(m.draft)
	c := min(m.draftCursor, len(text))
	prefix := string(text[:c]) + "▏"
	contents := prefix + string(text[c:])
	if m.draft == "" {
		contents = "▏" + m.inputTitle() + "…"
	}
	width := max(1, w-2)
	rows := min(4, max(1, h/4))
	if longText(m.editing) {
		// A comment and edit instructions have paragraphs. Give the field
		// most of the pane.
		rows = max(rows, h*2/3)
	}
	rendered := window(wrap(contents, width), len(wrap(prefix, width))-1, rows)
	for n, s := range rendered {
		marker := "  "
		if n == 0 {
			marker = "› "
		}
		rendered[n] = highlight.Render(marker + s)
	}
	return rendered
}

// Detail keeps the current question, output and findings above the original
// request. Full identifiers and evidence stay available through workg show.
func queueLines(i client.Issue) []string {
	t := i.Task
	if t == nil || t.State != "queued" {
		return nil
	}
	if len(t.WaitingFor) > 0 {
		return []string{"Waiting for " + inboxTitle(strings.Join(t.WaitingFor, ", "))}
	}
	if t.QueuePosition == 0 {
		return []string{"Queued"}
	}
	name := "Task"
	if i.PR != nil && t.Mode == "inspect" {
		name = "Private review"
	} else if t.Mode == "standalone" && len(t.Paths) == 0 {
		name = "Standalone task"
	}
	lines := []string{fmt.Sprintf("%s · queue position %d", name, t.QueuePosition)}
	if t.QueueReason != "" {
		lines = append(lines, t.QueueReason)
	}
	if len(t.RunningTasks) > 0 {
		lines = append(lines, "Running now · "+inboxTitle(strings.Join(t.RunningTasks, ", ")))
	}
	return lines
}
func (m model) issueBody(i client.Issue, w int) []string {
	var lines []string
	plain := func(value string) { lines = append(lines, wrap(value, w)...) }
	section := func(label, content string) {
		if content == "" {
			return
		}
		lines = append(lines, "")
		if label != "" {
			lines = append(lines, accent.Render(label))
		}
		lines = append(lines, markdownLines(content, w)...)
	}
	outcome := func(raw string) {
		display := taskResult(i, raw)
		if display != raw && ansi.StringWidth(display) > w {
			lines = append(lines, "")
			for _, fact := range strings.Split(display, " · ") {
				plain(fact)
			}
			return
		}
		section("", display)
	}
	if i.PushStatus != "" {
		plain(i.PushStatus)
	}
	if status := stepStatus(i, m.s.AsOf); i.Task == nil && status != "" {
		plain(status)
		if op := i.Operation; op != nil && op.Reason != "" {
			plain(op.Reason)
		}
	}
	if i.Task != nil && i.Task.State == "queued" {
		for _, line := range queueLines(i) {
			plain(line)
		}
	}
	d := m.detail
	loaded := d.Issue.Target == i.Target
	if loaded {
		for n := len(d.Discussion) - 1; n >= 0; n-- {
			turn := d.Discussion[n]
			section("You asked", val(turn, "question"))
			section("Reply", val(turn, "answer"))
		}
	}
	active := i.Status == "in_progress" && i.Attention == nil
	if i.Task != nil && active {
		if loaded {
			request := d.Description
			if len(d.Turns) > 0 {
				request = val(d.Turns[len(d.Turns)-1], "input")
			}
			if flat(request) != flat(i.Title) && !(reviewTask(i) && request == "Review "+i.PR.URL) {
				section("Current request", request)
			}
		}
		return append(lines, taskProgress(i, m.s.AsOf, w)...)
	}
	reason := ""
	question := i.Task == nil && i.Attention != nil && i.Attention.Kind == "decision" && strings.TrimSpace(i.Attention.Summary) != ""
	if i.Operation != nil && i.Attention != nil && i.Attention.Kind == "escalated" {
		reason = i.Operation.Reason
	} else if loaded {
		reason = escalationReason(i, d)
	}
	if reason != "" {
		section("Why it stopped", reason)
	} else if question {
		section("Question", i.Attention.Summary)
	} else if a := i.Attention; a != nil && a.Summary != "" &&
		(i.PR == nil || !strings.HasPrefix(a.Summary, "GitHub · ")) &&
		(!loaded || d.Result == "" || i.Task == nil && a.Kind != "verified") {
		outcome(a.Summary)
	}
	if draft := draftAnswer(i); draft != "" && reason == "" {
		// A command is not Markdown. Show it as plain text.
		lines = append(lines, "", accent.Render("Draft answer"))
		plain(draft)
	}
	if reason == "" {
		lines = append(lines, activityLines(i, d, loaded, w)...)
	}
	if loaded {
		request := summarizeRequest(d)
		planReview := i.Attention != nil && i.Attention.Kind == "plan"
		if planReview {
			section("Plan for approval", planText(d.Plan))
		}
		var shortcuts []string
		if d.Plan != "" && !planReview {
			plan, _ := parsePlan(d.Plan)
			shortcuts = append(shortcuts, "p "+plan.label())
		}
		if request.more || (active || question) && d.hasContext() || d.Planning != "" && d.Plan == "" {
			shortcuts = append(shortcuts, "o Full context")
		}
		if len(shortcuts) > 0 && m.section == "issue" {
			lines = append(lines, "")
			for _, line := range wrap(strings.Join(shortcuts, "    "), w) {
				lines = append(lines, accent.Render(line))
			}
		}
		if request.local && i.State != "done" {
			lines = append(lines, wrap("Local work only · Push and merge separately", w)...)
		}
		if d.FailedCheckOutput != "" {
			lines = append(lines, "", accent.Render("Failed check · saved output"))
			plain(d.FailedCheckOutput)
		}
		// Show the complete decision once. Earlier reports and the original
		// instructions are available in Full context while awaiting an answer.
		if question {
			return lines
		}
		// Keep the request and the live worker in view during a run. A prior
		// report on the same task can be many pages long.
		if active && i.Task == nil {
			section("Request", request.text)
			if d.Result != "" {
				first, _, _ := strings.Cut(d.Result, "\n\n")
				section("Implementation report · preview", clipped(flat(first), 220))
			}
			return lines
		}
		latestRequest := -1
		if i.Task == nil {
			section("Implementation report", d.Result)
		} else if reviewTask(i) {
			if n := len(d.Turns) - 1; n > 0 && val(d.Turns[n], "input") != d.Description {
				latestRequest = n
				msg := val(d.Turns[n], "input")
				if !strings.Contains(msg, "\n") && ansi.StringWidth(msg)+11 <= w {
					lines = append(lines, "", accent.Render("You asked  ")+safe(msg))
				} else {
					section("You asked", msg)
				}
			}
			label := "Private review"
			if _, shortcut := m.editShortcut(i); shortcut != "" {
				// A review can still say "nothing changed" when its separate
				// checkout already holds a verified fix.
				label = "Private review · excludes local edits"
				if ansi.StringWidth(label) > w {
					label = "PR review only"
				}
			}
			section(label, reviewBody(i, d.Result))
			if request.text == "Review "+i.PR.URL {
				request.text = ""
			}
		} else {
			outcome(d.Result)
			section("", d.verifiedChange())
		}
		if note := d.reviewNote(); note != d.Result {
			section(d.reviewHeading(), note)
		}
		section("Request", request.text)
		section("Acceptance", d.Acceptance)
		for n := len(d.Turns) - 1; n >= 0; n-- {
			if n < len(d.Turns)-1 {
				label := "Earlier result"
				if reviewTask(i) {
					label = "Earlier review"
				}
				section(label, val(d.Turns[n], "output"))
			}
			if msg := val(d.Turns[n], "input"); n != latestRequest && msg != d.Description {
				section("Request", msg)
			}
		}
		if d.Workspace != "" && !(i.PR != nil && i.Task != nil && i.Task.Mode == "inspect" && len(i.Task.Paths) == 0) {
			lines = append(lines, "", accent.Render("Workspace"))
			plain(d.Workspace)
		}
		if d.WorktreeCleanup != nil {
			lines = append(lines, "", accent.Render("Worktree"))
			plain(d.WorktreeCleanup.text())
		}
	}
	return lines
}

// An escalated run can have a generic status but an exact explanation in
// its timeline. Don't attribute a previous attempt's failure to a new one.
func escalationReason(i client.Issue, d detail) string {
	run := val(i.Current, "runId")
	if i.Attention == nil || i.Attention.Kind != "escalated" || run == "" {
		return ""
	}
	for j := len(d.Timeline) - 1; j >= 0; j-- {
		e := d.Timeline[j]
		if val(e, "runId") != run || val(e, "kind") != "lease" {
			continue
		}
		if why, ok := strings.CutPrefix(val(e, "summary"), "escalated "); ok {
			if before, duration, found := strings.Cut(why, "Subagent timed out after "); found {
				if t, err := time.ParseDuration(strings.TrimSuffix(duration, ".")); err == nil && t >= 2*time.Minute && t%time.Minute == 0 {
					return before + "Subagent timed out after " + strconv.Itoa(int(t/time.Minute)) + " minutes."
				}
			}
			return why
		}
	}
	return ""
}

func (d detail) hasReport(r obj) bool {
	return d.Result != "" && d.ResultTraceID != "" && d.ResultTraceID == val(r, "traceId")
}

func completionSummary(s string) bool {
	return strings.HasPrefix(s, "Implementation worker finished: success — ") ||
		strings.HasPrefix(s, "Revision worker finished: success — ") || strings.HasPrefix(s, "run-completed ")
}

func clippedCompletion(s string) bool {
	return completionSummary(s) && strings.HasSuffix(strings.TrimSpace(s), "…")
}

// Keep an activity preview in Runs when the issue already has the full text.
func repeatedActivity(i client.Issue, d detail, loaded bool) bool {
	if loaded && d.hasReport(i.Current) && completionSummary(val(i.Current, "summary")) {
		return true
	}
	preview := flat(val(i.Current, "summary"))
	preview = strings.TrimSuffix(strings.TrimPrefix(preview, "Needs your decision: "), "…")
	if preview == "" {
		return false
	}
	if i.Attention != nil && strings.HasPrefix(flat(i.Attention.Summary), preview) {
		return true
	}
	return loaded && (strings.HasPrefix(flat(d.Result), preview) || strings.HasPrefix(flat(d.Review), preview))
}

type reported struct {
	r   report
	err error
}
type marked struct{ err error }

func (m *model) reportCmd(kind string) tea.Cmd {
	if m.offline {
		m.refreshNow()
		return nil
	}
	if !m.hasReports() {
		m.notice = "Requires an active host with reports"
		return nil
	}
	m.busy = true
	m.notice = "Reading " + kind + "…"
	return func() tea.Msg { r, e := readReport(kind, 0, false, false); return reported{r, e} }
}
func (m model) reportLines(w int) ([]string, []string) {
	var lines, refs []string
	for _, row := range m.report.Rows {
		for _, text := range []string{row.Title, row.Subtitle} {
			if text == "" {
				continue
			}
			for _, line := range wrap(text, w-2) {
				refs = append(refs, row.Ref)
				lines = append(lines, "  "+line)
			}
		}
	}
	return lines, refs
}
func (m *model) reportKey(key string) tea.Cmd {
	lines, refs := m.reportLines(m.w)
	page := max(1, m.h-5)
	switch key {
	case "q", "esc", "left":
		m.section = "inbox"
		m.scroll = 0
		m.selectFirst()
	case "up", "k":
		m.scroll--
	case "down", "j":
		m.scroll++
	case "pgdown", " ":
		m.scroll += page
	case "pgup":
		m.scroll -= page
	case "g", "home":
		m.scroll = 0
	case "G", "end":
		m.scroll = len(lines) - 1
	case "b":
		return m.reportCmd("brief")
	case "s":
		return m.reportCmd("stats")
	case "u":
		if cli != nil && slices.Contains(cli.Meta.Capabilities, "usage") {
			return m.reportCmd("usage")
		}
	case "m":
		if m.report.Cursor != nil && !m.offline {
			m.busy = true
			host, cursor := m.report.Host, m.report.Cursor
			return func() tea.Msg { return marked{markRead(host, cursor)} }
		}
	case "enter", "right":
		if m.scroll < len(refs) && refs[m.scroll] != "" {
			if m.offline {
				m.refreshNow()
				return nil
			}
			ref := refs[m.scroll]
			if i, err := m.s.Resolve(ref); err == nil {
				m.selected = ref
				m.fromReport = true
				m.reportPos = m.scroll
				m.section = "issue"
				m.scroll = 0
				m.detail = detail{}
				m.bound = i
				return m.load()
			}
			m.notice = "Refresh the Inbox to inspect this item"
		}
	}
	m.scroll = max(0, min(m.scroll, len(lines)-1))
	return nil
}
