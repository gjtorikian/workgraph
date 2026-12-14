package main

import (
	"fmt"
	"slices"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
	"github.com/gjtorikian/workg/client"
)

// The single-PR session keeps focus on the message field. A printable
// character is always text, even if it is an Inbox shortcut elsewhere.
type reviewEditor struct {
	text   []rune
	cursor int
	target client.Target
}

func (e *reviewEditor) insert(text string) {
	t := []rune(safe(text))
	e.text = slices.Insert(e.text, e.cursor, t...)
	e.cursor += len(t)
}

func (e reviewEditor) lines(w, h int, enabled bool) []string {
	field := string(e.text[:e.cursor]) + "▏" + string(e.text[e.cursor:])
	if len(e.text) == 0 {
		field = "▏Ask Pi or suggest a change…"
		if !enabled {
			field = "Waiting for Pi…"
		}
	}
	input := wrap(field, w-3)
	cursor := len(wrap(string(e.text[:e.cursor])+"▏", w-3)) - 1
	return window(input, min(cursor, len(input)-1), min(4, max(1, h/4)))
}

func (m *model) reviewKey(k tea.KeyMsg) tea.Cmd {
	e := &m.editor
	i, ok := m.current()
	m.notice = ""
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
	case "up", "pgup":
		m.scroll = max(0, m.scroll-1)
		if k.Type == tea.KeyPgUp {
			m.scroll = max(0, m.scroll-max(1, m.h-9))
		}
	case "down", "pgdown":
		space := max(1, m.h-5-len(e.lines(m.w, m.h, slices.Contains(i.Actions, "review-again"))))
		step := 1
		if k.Type == tea.KeyPgDown {
			step = max(1, space-1)
		}
		m.scroll = min(m.scroll+step, max(0, len(wrap(m.detail.Review, m.w))-space))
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
		switch {
		case m.offline:
			m.refreshNow()
		case text == "":
			m.notice = "Type a suggestion for Pi"
		case len(e.text) > 4000:
			m.notice = "Shorten your message to 4,000 characters"
		case !ok || i.PR == nil || !slices.Contains(i.Actions, "review-again"):
			m.notice = "Wait for Pi to finish first"
		case i.Target != e.target:
			m.notice = "Review changed · Esc clears draft"
		default:
			action := obj{"kind": "review-again", "projectId": i.Target.ProjectID, "target": i.Target, "url": i.PR.URL, "headSha": i.PR.Head, "instructions": text}
			m.busy = true
			return func() tea.Msg {
				r, err := cli.Send(ctx, envelope(action))
				return sent{r, err}
			}
		}
	default:
		if k.Type != tea.KeyRunes && k.Type != tea.KeySpace && k.Type != tea.KeyCtrlJ {
			return nil
		}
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

func (m model) reviewView(w, h int) string {
	i, ok := m.current()
	title, state := "Pull request", "Preparing review…"
	if ok && i.PR != nil {
		title = strings.Replace(strings.TrimPrefix(i.PR.URL, "https://github.com/"), "/pull/", "  #", 1)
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
	input := m.editor.lines(w, h, slices.Contains(i.Actions, "review-again"))
	for n, line := range input {
		prefix := "  "
		if n == 0 {
			prefix = accent.Render("› ")
		}
		input[n] = prefix + line
	}
	lines := wrap(m.detail.Review, w)
	if m.detail.Review == "" {
		lines = wrap(i.Title, w)
	}
	space := max(1, h-5-len(input))
	start := min(max(m.scroll, 0), max(0, len(lines)-space))
	if len(lines) > space {
		state += fmt.Sprintf("  ·  %d–%d of %d", start+1, start+space, len(lines))
	}
	hint := "↵ send   ↑↓ scroll   Tab runs"
	if w >= 60 {
		hint = "Enter send to Pi   ↑↓ scroll   Tab runs   Esc clear"
	}
	if !slices.Contains(i.Actions, "review-again") {
		hint = "↑↓ scroll   Tab runs"
	}
	switch {
	case m.offline:
		state = "Offline · draft kept"
		hint = "Ctrl-R reconnect"
	case m.busy:
		state = "Sending to Pi…"
	case m.notice != "":
		state = m.notice
	}
	out := []string{accent.Render(flat(title)), highlight.Render(flat(state)), rule}
	out = append(out, lines[start:min(start+space, len(lines))]...)
	for len(out) < space+3 {
		out = append(out, "")
	}
	out = append(out, rule)
	out = append(out, input...)
	out = append(out, dim.Render(hint))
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
