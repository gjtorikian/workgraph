package main

import (
	"fmt"
	"slices"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
	"github.com/gjtorikian/workgraph/workg/client"
)

// The single-PR session keeps focus on the message field. A printable
// character is always text, even if it is an Inbox shortcut elsewhere.
type reviewEditor struct {
	text    []rune
	cursor  int
	target  client.Target
	confirm *client.PR
}

func (e *reviewEditor) insert(text string) {
	t := []rune(safe(text))
	e.text = slices.Insert(e.text, e.cursor, t...)
	e.cursor += len(t)
}

func (e reviewEditor) lines(w, h int, enabled bool) []string {
	field := string(e.text[:e.cursor]) + "▏" + string(e.text[e.cursor:])
	if len(e.text) == 0 {
		field = "▏Ask Pi about the review…"
		if !enabled {
			field = "Waiting for Pi…"
		}
	}
	input := wrap(field, w-3)
	cursor := len(wrap(string(e.text[:e.cursor])+"▏", w-3)) - 1
	return window(input, min(cursor, len(input)-1), min(4, max(1, h/4)))
}

func mergeRequest(text string) bool {
	switch strings.ToLower(strings.Join(strings.Fields(text), " ")) {
	case "/merge", "merge", "merge it", "please merge", "approve & merge", "approve and merge", "squash merge":
		return true
	}
	return false
}

func (m model) canMerge(i client.Issue) bool {
	return !m.offline && m.mergeResult == "" && i.PR != nil && i.PR.State == "OPEN" &&
		i.PR.Head != "" && slices.Contains(i.Actions, "merge") &&
		m.detail.Issue.Target == i.Target && m.detail.Review != ""
}

func (m model) canConfirm() bool {
	i, ok := m.current()
	return ok && m.canMerge(i) && m.editor.target == i.Target && m.editor.confirm != nil && *i.PR == *m.editor.confirm
}

func sendReview(action obj) tea.Cmd {
	return func() tea.Msg {
		req := envelope(action)
		r, err := cli.Send(ctx, req)
		// Some GitHub operations outlast the daemon's initial response.
		// Follow the same receipt. Never retry the write.
		for err == nil && r["state"] == "pending" {
			select {
			case <-ctx.Done():
				return sent{nil, ctx.Err()}
			case <-time.After(time.Second):
				r, err = cli.Command(ctx, val(req, "commandId"))
			}
		}
		return sent{r, err}
	}
}

func (m *model) finishMerge(v sent) {
	m.editor = reviewEditor{}
	m.refreshNow()
	if v.err != nil {
		m.notice = v.err.Error()
		if f, ok := v.err.(*client.Failure); ok {
			r, _ := f.Problem["receipt"].(obj)
			if r["state"] == "rejected" || r["state"] == "partial" {
				return
			}
		}
		m.mergeResult = "Merge unconfirmed. Check GitHub. " + m.notice
		return
	}
	results, _ := v.r["results"].([]any)
	for _, result := range results {
		if row, ok := result.(obj); ok && row["outcome"] == "merged" && v.r["state"] == "applied" {
			m.mergeResult = "Merged on GitHub"
			return
		}
	}
	m.mergeResult = "Merge unconfirmed. Check GitHub."
}

func prLabel(pr *client.PR) string {
	return strings.Replace(strings.TrimPrefix(pr.URL, "https://github.com/"), "/pull/", " #", 1)
}

func (m model) confirmation(w int) []string {
	pr := m.editor.confirm
	lines := []string{accent.Render("Approve & Merge")}
	lines = append(lines, wrap(prLabel(pr)+" · "+pr.Head[:min(12, len(pr.Head))], w)...)
	lines = append(lines, "")
	lines = append(lines, wrap("If checks pass, use your GitHub account to approve if needed and squash-merge. Approval can remain if the merge fails.", w)...)
	lines = append(lines, "")
	if m.busy {
		return append(lines, highlight.Render("Waiting for GitHub…"))
	}
	return append(lines, "Type yes and press Enter", "› "+string(m.editor.text)+"▏", dim.Render("Esc cancel"))
}

func (m *model) confirmKey(k tea.KeyMsg) tea.Cmd {
	e := &m.editor
	if k.Type == tea.KeyEsc || !m.canConfirm() {
		*e = reviewEditor{}
		m.notice = "Merge canceled"
		return nil
	}
	if m.w < 25 || len(m.confirmation(m.w)) > m.h {
		return nil
	}
	switch k.Type {
	case tea.KeyEnter:
		if string(e.text) == "yes" {
			m.busy = true
			return sendReview(obj{"kind": "merge", "target": e.target, "headSha": e.confirm.Head, "confirmed": true})
		}
		e.text = nil
	case tea.KeyBackspace, tea.KeyCtrlH:
		e.text = e.text[:max(0, len(e.text)-1)]
	case tea.KeyCtrlU:
		e.text = nil
	case tea.KeyRunes, tea.KeySpace:
		t := safe(typed(string(e.text), k))
		if len(t) > 12 || strings.Contains(t, "\n") {
			e.text = nil
		} else {
			e.text = []rune(t)
		}
	}
	return nil
}

func (m *model) reviewKey(k tea.KeyMsg) tea.Cmd {
	e := &m.editor
	if e.confirm != nil {
		return m.confirmKey(k)
	}
	i, ok := m.current()
	switch k.String() {
	case "tab":
		if !ok || len(m.detail.Executions) == 0 {
			m.notice = "No reviewer runs yet"
			return nil
		}
		m.section = "attempts"
		m.attempt, m.scroll = 0, 0
		return m.load()
	case "esc", "ctrl+u":
		*e = reviewEditor{}
		m.notice = ""
	case "up", "pgup":
		m.scroll = max(0, m.scroll-1)
		if k.Type == tea.KeyPgUp {
			m.scroll = max(0, m.scroll-max(1, m.h-9))
		}
	case "down", "pgdown":
		space := max(1, m.h-4-len(m.reviewFooter(i, m.w, m.h)))
		step := 1
		if k.Type == tea.KeyPgDown {
			step = max(1, space-1)
		}
		m.scroll = min(m.scroll+step, max(0, len(m.reviewLines(i, m.w))-space))
	case "left":
		e.cursor = max(0, e.cursor-1)
	case "right":
		e.cursor = min(len(e.text), e.cursor+1)
	case "home", "ctrl+a":
		e.cursor = 0
	case "end", "ctrl+e":
		e.cursor = len(e.text)
	case "backspace", "ctrl+h":
		if e.cursor > 0 {
			e.text = slices.Delete(e.text, e.cursor-1, e.cursor)
			e.cursor--
		}
	case "delete":
		if e.cursor < len(e.text) {
			e.text = slices.Delete(e.text, e.cursor, e.cursor+1)
		}
	case "ctrl+r":
		m.refreshNow()
	case "enter", "ctrl+s":
		text := strings.TrimSpace(string(e.text))
		m.notice = ""
		switch {
		case m.offline:
			m.refreshNow()
		case m.mergeResult != "" || (i.PR != nil && i.PR.State == "MERGED"):
			return nil
		case text == "":
			m.notice = "Type a suggestion for Pi"
		case len(e.text) > 4000:
			m.notice = "Shorten your message to 4,000 characters"
		case i.Target != e.target:
			m.notice = "Review changed · Esc clears draft"
		case mergeRequest(text):
			if !m.canMerge(i) {
				m.notice = "Merge unavailable for this review"
				return nil
			}
			pr := *i.PR
			*e = reviewEditor{target: i.Target, confirm: &pr}
		case !ok || i.PR == nil || !slices.Contains(i.Actions, "review-again"):
			m.notice = "Wait for Pi to finish first"
		case requestsEdits(text):
			// A restricted review-session host exposes no editing action.
			m.notice = "This session can’t edit files. Open the PR in the Workgraph Inbox to start local edits."
		default:
			m.busy = true
			return sendReview(projectQuestion(i, text))
		}
	default:
		if k.Type != tea.KeyRunes && k.Type != tea.KeySpace && k.Type != tea.KeyCtrlJ {
			return nil
		}
		if m.mergeResult != "" || (i.PR != nil && i.PR.State == "MERGED") {
			return nil
		}
		m.notice = ""
		if !ok || !slices.Contains(i.Actions, "review-again") {
			m.notice = "Wait for Pi to finish first"
			return nil
		}
		if len(e.text) == 0 {
			e.target = i.Target
		}
		switch k.Type {
		case tea.KeySpace:
			e.insert(" ")
		case tea.KeyCtrlJ:
			e.insert("\n")
		default:
			e.insert(string(k.Runes))
		}
	}
	return nil
}

func (m model) reviewFooter(i client.Issue, w, h int) []string {
	hint := "↑↓ scroll   Tab runs"
	var lines []string
	switch {
	case i.PR != nil && i.PR.State == "MERGED":
		lines = []string{accent.Render("Merged on GitHub")}
	case m.mergeResult != "":
		lines = wrap(m.mergeResult, w)
	default:
		if m.notice != "" {
			lines = wrap(m.notice, w)
		}
		enabled := slices.Contains(i.Actions, "review-again")
		for n, line := range m.editor.lines(w, h, enabled) {
			prefix := "  "
			if n == 0 {
				prefix = accent.Render("› ")
			}
			lines = append(lines, prefix+line)
		}
		if enabled {
			hint = "↵ ask Pi   ↑↓ scroll   Tab runs"
			if w >= 60 {
				hint = "Enter ask Pi   ↑↓ scroll   Tab runs   Esc clear"
			}
		}
		if m.canMerge(i) && !m.busy {
			lines = append(lines, accent.Render("/merge")+"  Approve & Merge")
		}
	}
	if m.offline {
		hint = "Ctrl-R reconnect"
	}
	return append(lines, dim.Render(hint))
}

func (m model) reviewLines(i client.Issue, w int) []string {
	links := taskLinks(i, m.detail)
	lines := linkLines(links, w)
	if m.detail.Review == "" {
		return append(lines, wrap(linkedTitle(i.Title, links), w)...)
	}
	return append(lines, markdownLines(m.detail.Review, w)...)
}

func (m model) reviewView(w, h int) string {
	if m.editor.confirm != nil {
		if panel := m.confirmation(w); w >= 25 && len(panel) <= h {
			return strings.Join(panel, "\n")
		}
		return strings.Join(wrap("Expand to confirm or Esc to cancel", w), "\n")
	}
	i, ok := m.current()
	title, state := "Pull request", "Preparing review…"
	if ok && i.PR != nil {
		title = prLabel(i.PR)
		state = "Pi is reviewing…"
		if i.Attention != nil {
			switch i.Attention.Kind {
			case "review-ready":
				state = "Review ready"
			case "review-failed":
				state = "Review failed"
			}
		}
	}
	rule := dim.Render(strings.Repeat("─", w))
	footer := m.reviewFooter(i, w, h)
	if i.PR != nil && i.PR.State == "MERGED" || m.mergeResult == "Merged on GitHub" {
		state = "Merged"
	}
	lines := m.reviewLines(i, w)
	space := max(1, h-4-len(footer))
	start := min(max(m.scroll, 0), max(0, len(lines)-space))
	if len(lines) > space {
		state += fmt.Sprintf("  ·  %d–%d of %d", start+1, start+space, len(lines))
	}
	if m.offline {
		state = "Offline"
		if m.timedOut {
			state = "Refresh timed out"
		}
		if len(m.editor.text) > 0 {
			state += " · draft kept"
		}
	} else if m.busy {
		state = "Sending to Pi…"
	}
	out := []string{accent.Render(flat(title)), highlight.Render(flat(state)), rule}
	out = append(out, lines[start:min(start+space, len(lines))]...)
	for len(out) < space+3 {
		out = append(out, "")
	}
	out = append(out, rule)
	out = append(out, footer...)
	if len(out) > h {
		out = out[len(out)-h:]
	}
	for n, l := range out {
		if ansi.StringWidth(l) > w {
			out[n] = clipped(l, w)
		}
	}
	return strings.Join(out, "\n")
}
