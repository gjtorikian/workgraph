package main

import (
	"net/url"
	"regexp"
	"strings"
	"unicode"

	"github.com/charmbracelet/x/ansi"
	"github.com/gjtorikian/workgraph/workg/client"
)

type taskLink struct {
	Label string `json:"label"`
	URL   string `json:"url"`
}

var webLink = regexp.MustCompile(`(?i)\bhttps?://[^\s<>"|\x60]+`)

// Only promote literal web URLs. Never turn tool output, review Markdown,
// credentials or terminal control sequences into client actions.
func webURL(raw string) bool {
	if raw == "" || len(raw) > 2048 || strings.Contains(raw, "\\") || strings.IndexFunc(raw, unicode.IsSpace) >= 0 || safe(raw) != raw {
		return false
	}
	u, err := url.Parse(raw)
	return err == nil && (u.Scheme == "https" || u.Scheme == "http") && u.User == nil && u.Hostname() != ""
}

// The requested link may be a discussion in a different PR from the one
// ultimately delivered. Keep its fragment and never infer a tracked PR.
func taskLinks(i client.Issue, d detail) []taskLink {
	links := []taskLink{}
	if i.PR != nil && webURL(i.PR.URL) {
		links = append(links, taskLink{"PR", i.PR.URL})
	}
	fields := []string{i.Title}
	if d.Issue.Target == i.Target {
		fields = append(fields, d.Description)
	}
	for _, field := range fields {
		raw := strings.TrimRight(webLink.FindString(field), ".,;:!?'")
		for _, pair := range []string{"()", "[]", "{}"} {
			if strings.HasSuffix(raw, pair[1:]) && strings.Count(raw, pair[1:]) > strings.Count(raw, pair[:1]) {
				raw = strings.TrimSuffix(raw, pair[1:])
			}
		}
		if webURL(raw) && (len(links) == 0 || strings.TrimSuffix(raw, "/") != strings.TrimSuffix(links[0].URL, "/")) {
			return append(links, taskLink{"Source", raw})
		}
	}
	return links
}

// A request can itself be a pasted URL. Keep it readable above its link.
func linkedTitle(title string, links []taskLink) string {
	heading := inboxTitle(title)
	for _, item := range links {
		if strings.Contains(heading, item.URL) {
			u, _ := url.Parse(item.URL)
			heading = strings.ReplaceAll(heading, item.URL, u.Host)
		}
	}
	return heading
}

// Keep every physical row self-contained so scrolling cannot carry a
// hyperlink into the next pane. Terminals without OSC 8 see the full URL.
func linkLines(links []taskLink, w int) []string {
	var lines []string
	for _, item := range links {
		label := item.Label
		pad := min(w-1, len(label)+2)
		if len(links) > 1 && w >= 24 {
			pad = 8
		}
		if pad <= len(label) {
			pad, label = 0, ""
		}
		for _, part := range strings.Split(ansi.Wrap(item.URL, max(1, w-pad), "/?#&"), "\n") {
			prefix := dim.Render(label) + strings.Repeat(" ", pad-len(label))
			lines = append(lines, prefix+ansi.SetHyperlink(item.URL)+link.render(part)+ansi.ResetHyperlink())
			label = ""
		}
	}
	return lines
}
