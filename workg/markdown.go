package main

import (
	"strconv"
	"strings"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/lipgloss/table"
	"github.com/charmbracelet/x/ansi"
	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/extension"
	gfm "github.com/yuin/goldmark/extension/ast"
	"github.com/yuin/goldmark/text"
	"github.com/yuin/goldmark/util"
)

// Only render prose in the terminal. Each field gets its own document so an
// unfinished code fence in a review cannot swallow the rest of the pane.
var prose = goldmark.New(goldmark.WithExtensions(extension.Table, extension.TaskList, extension.Strikethrough)).Parser()

type document []byte

func markdownLines(source string, width int) []string {
	if source == "" {
		return nil
	}
	src := document(strings.ReplaceAll(strings.ReplaceAll(source, "\r\n", "\n"), "\r", "\n"))
	return src.blocks(prose.Parse(text.NewReader(src)), max(2, width))
}

// Sanitize after entity decoding, before adding any terminal styling. Keep
// HTML and link destinations as inert text. Never load images or emit OSC.
func markdownText(raw []byte) string {
	return safe(string(util.ResolveEntityNames(util.ResolveNumericReferences(util.UnescapePunctuations(raw)))))
}

type emphasis uint8

const (
	strong emphasis = 1 << iota
	italic
	code
	link
	heading
	strike
)

func (f emphasis) render(s string) string {
	if f == 0 || s == "" {
		return s
	}
	style := lipgloss.NewStyle().Bold(f&(strong|heading) != 0).Italic(f&italic != 0).
		Underline(f&link != 0).Strikethrough(f&strike != 0)
	switch {
	case f&code != 0:
		style = style.Foreground(lipgloss.Color("222"))
	case f&heading != 0:
		style = style.Foreground(lipgloss.Color("79"))
	case f&link != 0:
		style = style.Foreground(lipgloss.Color("81"))
	}
	return style.Render(s)
}

type span struct {
	end   int
	style emphasis
}

type paragraph struct {
	plain strings.Builder
	spans []span
}

func (p *paragraph) add(s string, f emphasis) {
	if s == "" {
		return
	}
	p.plain.WriteString(s)
	p.spans = append(p.spans, span{p.plain.Len(), f})
}

func (d document) inline(p *paragraph, parent ast.Node, f emphasis) {
	for child := parent.FirstChild(); child != nil; child = child.NextSibling() {
		switch n := child.(type) {
		case *ast.Text:
			value := n.Value(d)
			switch {
			case f&code != 0:
				p.add(strings.ReplaceAll(safe(string(value)), "\n", " "), f)
			case n.IsRaw():
				p.add(safe(string(value)), f)
			default:
				p.add(markdownText(value), f)
			}
			if n.HardLineBreak() {
				p.add("\n", 0)
			} else if n.SoftLineBreak() {
				p.add(" ", f)
			}
		case *ast.String:
			p.add(safe(string(n.Value)), f)
		case *ast.Emphasis:
			if n.Level == 2 {
				d.inline(p, n, f|strong)
			} else {
				d.inline(p, n, f|italic)
			}
		case *ast.CodeSpan:
			d.inline(p, n, f|code)
		case *ast.AutoLink:
			p.add(safe(string(n.Label(d))), f|link)
		case *ast.Link, *ast.Image:
			var dest []byte
			if image, ok := n.(*ast.Image); ok {
				dest = image.Destination
				p.add("Image · ", f)
			} else {
				dest = n.(*ast.Link).Destination
			}
			start := p.plain.Len()
			d.inline(p, n, f|link)
			label, url := p.plain.String()[start:], markdownText(dest)
			if label == "" {
				p.add(url, f|link)
			} else if url != "" && label != url {
				p.add(" ("+url+")", f)
			}
		case *ast.RawHTML:
			p.add(safe(string(n.Segments.Value(d))), f)
		case *gfm.Strikethrough:
			d.inline(p, n, f|strike)
		case *gfm.TaskCheckBox:
			if n.IsChecked {
				p.add("☑ ", f)
			} else {
				p.add("☐ ", f)
			}
		default:
			d.inline(p, n, f)
		}
	}
}

// Wrap the visible text in terminal cells, then style each line independently.
// Scrolling into the middle of a long span must not recolor the adjacent pane.
func (p *paragraph) lines(w int) []string {
	s := p.plain.String()
	lines := strings.Split(ansi.Wrap(s, w, ""), "\n")
	offset, index := 0, 0
	for j, line := range lines {
		if line == "" {
			continue
		}
		skip := strings.Index(s[offset:], line) // whitespace trimmed at a wrap
		if skip < 0 {
			continue
		}
		offset += skip
		stop := offset + len(line)
		var out strings.Builder
		for offset < stop {
			for p.spans[index].end <= offset {
				index++
			}
			part := p.spans[index]
			next := min(part.end, stop)
			out.WriteString(part.style.render(s[offset:next]))
			offset = next
		}
		lines[j] = out.String()
	}
	return lines
}

func prefixed(lines []string, first, rest string) []string {
	if len(lines) == 0 {
		return []string{strings.TrimRight(first, " ")}
	}
	for i := range lines {
		lines[i] = first + lines[i]
		first = rest
	}
	return lines
}

func (d document) blocks(parent ast.Node, w int) []string {
	var lines []string
	for child := parent.FirstChild(); child != nil; child = child.NextSibling() {
		if len(lines) > 0 && child.HasBlankPreviousLines() {
			lines = append(lines, "")
		}
		switch n := child.(type) {
		case *ast.List:
			number := n.Start
			for item := n.FirstChild(); item != nil; item = item.NextSibling() {
				if !n.IsTight && item != n.FirstChild() {
					lines = append(lines, "")
				}
				mark := "• "
				if n.IsOrdered() {
					mark = strconv.Itoa(number) + string(n.Marker) + " "
					number++
				}
				indent := ansi.StringWidth(mark)
				if indent+2 > w {
					lines = append(lines, d.blocks(item, w)...)
					continue
				}
				body := d.blocks(item, w-indent)
				lines = append(lines, prefixed(body, accent.Render(mark), strings.Repeat(" ", indent))...)
			}
		case *ast.Blockquote:
			bar := dim.Render("│ ")
			if w < 4 {
				bar = ""
			}
			body := d.blocks(n, w-ansi.StringWidth(bar))
			lines = append(lines, prefixed(body, bar, bar)...)
		case *ast.CodeBlock, *ast.FencedCodeBlock, *ast.HTMLBlock:
			raw := string(n.Lines().Value(d))
			if html, ok := n.(*ast.HTMLBlock); ok && html.HasClosure() {
				raw += string(html.ClosureLine.Value(d))
			}
			raw = safe(strings.ReplaceAll(strings.TrimSuffix(raw, "\n"), "\t", "    "))
			bar := dim.Render("┊ ")
			if w < 4 {
				bar = ""
			}
			for _, line := range strings.Split(ansi.Hardwrap(raw, w-ansi.StringWidth(bar), true), "\n") {
				lines = append(lines, bar+code.render(line))
			}
		case *ast.ThematicBreak:
			lines = append(lines, dim.Render(strings.Repeat("─", w)))
		case *gfm.Table:
			lines = append(lines, d.table(n, w)...)
		default:
			var p paragraph
			var f emphasis
			if _, ok := child.(*ast.Heading); ok {
				f = heading
			}
			d.inline(&p, n, f)
			lines = append(lines, p.lines(w)...)
		}
	}
	return lines
}

func (d document) table(n *gfm.Table, w int) []string {
	var rows [][]string
	for row := n.FirstChild(); row != nil; row = row.NextSibling() {
		var cols []string
		for c := row.FirstChild(); c != nil; c = c.NextSibling() {
			var p paragraph
			d.inline(&p, c, 0)
			cols = append(cols, flat(p.plain.String()))
		}
		rows = append(rows, cols)
	}
	if len(rows) == 0 || len(rows[0]) == 0 {
		return nil
	}
	if w < 9*len(rows[0])+1 {
		var lines []string
		for _, row := range rows {
			lines = append(lines, wrap(strings.Join(row, " · "), w)...)
		}
		return lines
	}
	t := table.New().Headers(rows[0]...).Rows(rows[1:]...).Width(w).Wrap(true).BorderStyle(dim).
		StyleFunc(func(row, col int) lipgloss.Style {
			if row == table.HeaderRow {
				return accent.Padding(0, 1)
			}
			return lipgloss.NewStyle().Padding(0, 1)
		})
	return strings.Split(t.String(), "\n")
}
