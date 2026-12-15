package main

import (
	"fmt"
	"os"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/term"
)

// Keep small results in scrollback. Only take over a terminal when the
// wrapped output would push the beginning off screen.
func listResult(data any, text string) error {
	_, err := displayList(data, text)
	return err
}

// A canceled pager must not consume unread changes on another device.
func displayList(data any, text string) (bool, error) {
	if opt.json || opt.plain || !tty() || os.Getenv("TERM") == "dumb" {
		return true, printResult(data, text)
	}
	w, h, err := term.GetSize(os.Stdout.Fd())
	if err != nil || w < 1 || h < 3 {
		return true, printResult(data, text)
	}
	p := pager{text: safe(text)}
	p.resize(w, h)
	if len(p.lines) <= p.rows {
		return true, printResult(data, text)
	}
	last, err := tea.NewProgram(p, tea.WithAltScreen(), tea.WithContext(ctx)).Run()
	end, ok := last.(pager)
	return ok && end.complete, err
}

type pager struct {
	complete            bool
	text                string
	lines               []string
	offset, width, rows int
}

func (p *pager) resize(w, h int) {
	p.width = max(1, w-1)
	p.rows = max(1, h-1)
	p.lines = wrap(p.text, p.width)
	if p.offset+p.rows > len(p.lines) {
		p.offset = ((len(p.lines) - 1) / p.rows) * p.rows
	}
}
func (p pager) Init() tea.Cmd { return nil }
func (p pager) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch m := msg.(type) {
	case tea.WindowSizeMsg:
		p.resize(m.Width, m.Height)
	case tea.KeyMsg:
		switch m.String() {
		case "q", "esc", "ctrl+c":
			return p, tea.Quit
		case "enter", " ", "pgdown":
			if p.offset+p.rows >= len(p.lines) {
				p.complete = true
				return p, tea.Quit
			}
			p.offset += p.rows
		case "b", "pgup":
			p.offset -= p.rows
		case "down", "j":
			if p.offset+p.rows < len(p.lines) {
				p.offset++
			}
		case "up", "k":
			p.offset--
		case "g", "home":
			p.offset = 0
		case "G", "end":
			p.offset = len(p.lines) - p.rows
		}
		p.offset = max(0, p.offset)
	}
	return p, nil
}
func (p pager) View() string {
	end := min(len(p.lines), p.offset+p.rows)
	hint := "↵ more"
	if end == len(p.lines) {
		hint = "↵ done"
	}
	info := fmt.Sprintf("%d–%d/%d  %s  b back  q quit", p.offset+1, end, len(p.lines), hint)
	if p.width < 34 {
		info = fmt.Sprintf("%s  b back  q quit", hint)
	}
	return strings.Join(p.lines[p.offset:end], "\n") + strings.Repeat("\n", 1+p.rows-(end-p.offset)) + highlight.Render(clipped(info, p.width))
}
