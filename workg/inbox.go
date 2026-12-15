package main

import (
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/gjtorikian/workg/client"
)

func group(i client.Issue) string {
	switch {
	case i.Attention != nil:
		return "Needs you"
	case i.State == "done":
		return "Archive"
	default:
		return "Working"
	}
}
func groups(rows []client.Issue) []client.Issue {
	out := make([]client.Issue, 0, len(rows))
	for _, name := range []string{"Needs you", "Working", "Archive"} {
		for _, i := range rows {
			if group(i) == name {
				out = append(out, i)
			}
		}
	}
	return out
}
func humanState(i client.Issue) string {
	if i.PR != nil && i.PR.Changed && i.PR.State == "OPEN" && (i.Attention == nil || i.Attention.Kind == "review-ready") {
		return "new commits"
	}
	label := i.Label()
	if name, ok := map[string]string{
		"decision": "question", "review-ready": "review ready", "review-failed": "review failed",
		"verified": "verified locally", "plan": "check plan", "ready": "queued",
		"delivered": "result ready", "escalated": "needs help", "unreviewed": "needs review",
	}[label]; ok {
		return name
	}
	return strings.ReplaceAll(label, "-", " ")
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
func supports(i client.Issue, action string) bool { return slices.Contains(i.Actions, action) }
func canSuggest(i client.Issue) bool {
	return supports(i, "review-again") && i.PR != nil && i.PR.Head != "" && !i.PR.Changed
}
func (m model) prompt() (kind, placeholder string) {
	if m.offline || m.review || m.filter {
		return "", ""
	}
	switch m.section {
	case "inbox":
		if m.canRun() {
			return "run", "What would you like to do?"
		}
	case "issue", "diff":
		i, ok := m.current()
		if !ok {
			return "", ""
		}
		switch {
		case supports(i, "answer"):
			return "answer", "Answer this question…"
		case canSuggest(i):
			return "suggest", "Ask Pi about this review…"
		case supports(i, "reject-plan"):
			return "reject-plan", "Suggest a plan change…"
		case supports(i, "follow-up") && !supports(i, "review") && !supports(i, "review-again"):
			if i.Attention != nil && i.Attention.Kind == "verified" {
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
	if more || !selected {
		if m.canRun() {
			out = append(out, "new")
		}
		if m.hasReports() {
			out = append(out, "brief", "prs", "stats")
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
	if i.Attention != nil && i.Attention.Kind == "verified" {
		out = append(out, "diff")
	}
	for _, k := range []string{"answer", "approve-plan", "reject-plan", "deliver", "review-again", "review", "follow-up", "resume", "close", "merge"} {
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
	if k == "toggle archive" && m.archive {
		return "Hide archive"
	}
	if k == "needs attention" && m.attention {
		return "Show all active work"
	}
	if k == "follow-up" && (supports(m.bound, "review") || supports(m.bound, "review-again")) {
		return "Start local edits…"
	}
	if k == "close" && m.bound.Attention != nil && m.bound.Attention.Kind == "verified" {
		return "Keep local and archive…"
	}
	if name, ok := map[string]string{
		"inspect": "Open details", "attempts": "Inspect runs and tools", "suggest": "Ask Pi about this review…",
		"answer": "Answer question…", "deliver": "Make a PR…", "follow-up": "Send a follow-up…",
		"diff": "Inspect local diff", "close": "Archive result…", "review": "Review privately…", "review-again": "Review latest commit…",
		"merge": "Approve and merge…", "reject-plan": "Suggest a plan change…", "approve-plan": "Approve plan…",
		"halt": "Stop work…", "delete": "Delete issue and history…", "resume": "Resume work…",
		"new": "New task…", "filter": "Search Inbox…", "toggle archive": "Show archive", "supervisor": "Host and project status",
		"needs attention": "Only show needs you", "more": "More options…", "retry connection": "Retry connection",
		"brief": "Catch up", "prs": "Linked PRs", "stats": "Quality and cost",
	}[k]; ok {
		return name
	}
	return k
}
func (m *model) newTask() {
	m.editing = "run"
	m.draft = ""
	m.taskChoices = nil
	m.returnTo = "inbox"
	m.section = "compose"
	m.scroll = 0
	m.draftCursor = 0
	m.feedback = false
	m.bound, _ = m.current()
}
func (m model) inline() bool {
	return m.section == "compose" && (m.editing == "answer" || m.editing == "follow-up" || m.editing == "reject-plan" || m.feedback || m.editing == "run" && len(m.taskChoices) == 0)
}
func (m model) inputTitle() string {
	switch {
	case m.feedback:
		return "Private review"
	case m.editing == "answer":
		return "Answer"
	case m.editing == "reject-plan":
		return "Plan feedback"
	case m.editing == "run":
		return "New task"
	case supports(m.bound, "review") || supports(m.bound, "review-again"):
		return "Start local edits"
	default:
		return "Follow-up"
	}
}
func (m *model) edit(k tea.KeyMsg) {
	text := []rune(m.draft)
	cursor := min(m.draftCursor, len(text))
	var add string
	switch k.Type {
	case tea.KeyLeft:
		cursor = max(0, cursor-1)
	case tea.KeyRight:
		cursor = min(len(text), cursor+1)
	case tea.KeyHome, tea.KeyCtrlA:
		cursor = 0
	case tea.KeyEnd, tea.KeyCtrlE:
		cursor = len(text)
	case tea.KeyCtrlU:
		text = nil
		cursor = 0
	case tea.KeyDelete:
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
	if add != "" {
		if len(m.draft)+len(add) > 80000 {
			m.notice = "Message too long"
			return
		}
		text = slices.Insert(text, cursor, []rune(add)...)
		cursor += utf8.RuneCountInString(add)
	}
	m.draft = string(text)
	m.draftCursor = cursor
}
func (m model) field(w, h int) []string {
	text := []rune(m.draft)
	c := min(m.draftCursor, len(text))
	prefix := string(text[:c]) + "▏"
	contents := prefix + string(text[c:])
	if m.draft == "" {
		contents = "▏" + m.inputTitle() + "…"
	}
	width := max(1, w-2)
	rendered := window(wrap(contents, width), len(wrap(prefix, width))-1, min(4, max(1, h/4)))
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
func (m model) contextText(i client.Issue) string {
	lines := []string{i.Title}
	if m.section == "inbox" || m.section == "compose" {
		lines = append(lines, humanState(i))
	}
	d := m.detail
	loaded := d.Issue.Target == i.Target
	if i.PR != nil {
		lines = append(lines, prFacts(i.PR))
	}
	if a := i.Attention; a != nil && a.Summary != "" && (!loaded || d.Result == "" && !strings.HasPrefix(a.Summary, "GitHub · ")) {
		lines = append(lines, "", a.Summary)
	}
	if loaded {
		if d.Planning != "" {
			lines = append(lines, "", d.Planning)
		}
		if d.Result != "" {
			lines = append(lines, "", d.Result)
		}
		if d.Review != "" && d.Review != d.Result {
			lines = append(lines, "", "Review", d.Review)
		}
		if d.Plan != "" {
			lines = append(lines, "", "Plan", d.Plan)
		}
		if d.Description != "" && d.Description != i.Title {
			lines = append(lines, "", "Request", d.Description)
		}
		if d.Acceptance != "" {
			lines = append(lines, "", "Acceptance", d.Acceptance)
		}
		for n := len(d.Turns) - 1; n >= 0; n-- {
			if n < len(d.Turns)-1 {
				lines = append(lines, "", val(d.Turns[n], "output"))
			}
			if msg := val(d.Turns[n], "input"); msg != d.Description {
				lines = append(lines, "", "Request", msg)
			}
		}
		if d.Workspace != "" {
			lines = append(lines, "", "Workspace", d.Workspace)
		}
		if len(d.Executions) > 0 {
			lines = append(lines, "", fmt.Sprintf("%d runs · Enter to inspect tools", len(d.Executions)))
		}
	}
	if i.Current != nil {
		lines = append(lines, "", val(i.Current, "role")+" · "+val(i.Current, "state"), val(i.Current, "summary"))
	}
	return strings.Join(lines, "\n")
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
