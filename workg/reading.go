package main

import (
	"fmt"
	"strings"

	"github.com/charmbracelet/x/ansi"
	"github.com/gjtorikian/workg/client"
)

func (m model) splitView() bool {
	return !m.review && m.w >= 100 && m.h >= 30 && !(m.section == "inbox" && len(m.rows()) == 0) && !(m.inline() && m.editing == "run")
}

func (m model) reading() bool {
	return !m.review && (m.section == "issue" || m.inline() && m.editing != "run")
}

// Keep the action for this task and the visible range on screen while
// reading. The same layout drives key handling so the last line is reachable.
type readingPage struct {
	bar          string
	lines, field []string
	start, room  int
}

func (p readingPage) last() int { return max(0, len(p.lines)-p.room) }
func (p readingPage) view() []string {
	var lines []string
	if p.bar != "" {
		lines = append(lines, p.bar)
	}
	lines = append(lines, p.lines[p.start:min(p.start+p.room, len(p.lines))]...)
	if len(p.field) > 0 && len(p.lines) < p.room {
		lines = append(lines, "")
	}
	return append(lines, p.field...)
}

func (m model) readingPage(i client.Issue, w, h int) readingPage {
	var p readingPage
	if m.inline() && (i.Target.Ref() != m.selected || i.Target != m.bound.Target) {
		p.lines = wrap("The item changed. Your draft is kept. Esc to inspect.", w)
	} else if i.Target.Ref() != m.selected || m.selected == "" {
		p.lines = wrap("Selection resolved. Esc to return to Inbox.", w)
	} else {
		p.lines = m.contextLines(i, w)
	}
	if h < 3 {
		p.room = max(0, h)
		p.start = min(m.scroll, p.last())
		return p
	}
	if m.inline() {
		p.field = m.field(w, h)
	}
	p.room = max(1, h-len(p.field)-1)
	p.start = min(m.scroll, p.last())

	var keys []string
	switch {
	case m.offline && m.timedOut:
		keys = []string{"Last known status", "Ctrl-R retry"}
	case m.offline:
		keys = []string{"Offline", "Ctrl-R retry"}
	case m.inline():
		keys = []string{"↵ Send", "Esc cancel", "Ctrl-J new line"}
	case m.section == "inbox":
		if supports(i, "answer") {
			keys = append(keys, "a Answer")
		}
		keys = append(keys, "↵ Open task", "↑↓ select")
	default:
		if _, placeholder := m.prompt(); placeholder != "" {
			keys = append(keys, "Tab › "+placeholder)
		}
		if n := len(m.detail.Executions); n > 0 && i.Target == m.detail.Issue.Target {
			if n == 1 {
				keys = append(keys, "↵ Inspect run")
			} else {
				keys = append(keys, fmt.Sprintf("↵ Inspect %d runs", n))
			}
		}
		keys = append(keys, "Esc back")
	}
	rangeText := ""
	if p.last() > 0 {
		rangeText = fmt.Sprintf("%d–%d/%d", p.start+1, p.start+p.room, len(p.lines))
		if m.section != "inbox" {
			keys = append(keys, "↑↓ scroll", "PgUp/PgDn page")
		}
	}
	avail := max(1, w-ansi.StringWidth(rangeText)-1)
	var label string
	for _, key := range keys {
		if label == "" {
			label = highlight.Render(clipped(key, avail))
		} else if ansi.StringWidth(label)+3+ansi.StringWidth(key) <= avail {
			label += "   " + accent.Render(key)
		}
	}
	p.bar = label
	if rangeText != "" {
		p.bar += strings.Repeat(" ", max(1, w-ansi.StringWidth(label)-ansi.StringWidth(rangeText))) + accent.Render(rangeText)
	}
	return p
}

func (m *model) scrollReading(key string) bool {
	if !m.reading() {
		return false
	}
	switch key {
	case "up", "down", "pgup", "pgdown":
	case "j", "k", "home", "end", "g", "G", " ":
		if m.inline() {
			return false // preserve editing and typing, including pasted spaces
		}
	default:
		return false
	}
	w := max(8, m.w)
	if m.splitView() {
		w -= min(w*2/5, 52) + 3
	}
	i, _ := m.current()
	page := m.readingPage(i, w, max(5, m.h)-4)
	pos := page.start
	switch key {
	case "home", "g":
		pos = 0
	case "end", "G":
		pos = page.last()
	case "pgdown", " ":
		pos += max(1, page.room-1)
	case "pgup":
		pos -= max(1, page.room-1)
	case "up", "k":
		pos--
	case "down", "j":
		pos++
	}
	m.scroll = min(page.last(), max(0, pos))
	return true
}
