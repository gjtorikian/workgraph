package main

import (
	"strings"
	"testing"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"github.com/gjtorikian/workgraph/workg/client"
	"github.com/muesli/termenv"
)

const findings = "## Review\n\n**Verdict:** Looks *good*.\n\n" +
	"1. **Check** `docs/example.mdx:4` and verify the icon exists.\n" +
	"   - [x] Check the index\n" +
	"   - [ ] Confirm the [docs](https://example.org/docs).\n" +
	"2. ~~Old~~ New &amp; improved.\n\n" +
	"> One line  \n> A second line\n\n" +
	"```go\n  if a*b > 1 { /* **literal** */ }\n```\n"

func TestCommonMarkFindings(t *testing.T) {
	prev := lipgloss.ColorProfile()
	t.Cleanup(func() { lipgloss.SetColorProfile(prev) })
	for _, profile := range []termenv.Profile{termenv.Ascii, termenv.ANSI256} {
		lipgloss.SetColorProfile(profile)
		got := strings.Join(markdownLines(findings, 80), "\n")
		if profile == termenv.ANSI256 && !strings.Contains(got, "\x1b[") {
			t.Fatal("no terminal styles")
		}
		view := ansi.Strip(got)
		for _, part := range []string{"Review\n\nVerdict: Looks good.", "1. Check docs/example.mdx:4", "   • ☑ Check the index", "   • ☐ Confirm the docs (https://example.org/docs).", "2. Old New & improved.", "│ One line\n│ A second line", "┊   if a*b > 1 { /* **literal** */ }"} {
			if !strings.Contains(view, part) {
				t.Errorf("missing %q in\n%s", part, view)
			}
		}
		for _, width := range []int{8, 16, 24, 37, 52, 86} {
			for _, line := range markdownLines(findings, width) {
				if ansi.StringWidth(line) > width {
					t.Fatalf("over %d columns: %q", width, line)
				}
			}
		}
	}
}

func TestMarkdownLineBoundaries(t *testing.T) {
	previous := lipgloss.ColorProfile()
	t.Cleanup(func() { lipgloss.SetColorProfile(previous) })
	lipgloss.SetColorProfile(termenv.ANSI256)
	lines := markdownLines("7. **日本語 long bold words** and `example_super_long_path`", 14)
	for i, line := range lines {
		visible := ansi.Strip(line)
		if ansi.StringWidth(line) > 14 || i > 0 && !strings.HasPrefix(visible, "   ") {
			t.Fatal(lines)
		}
		if strings.Contains(line, "\x1b[") && !strings.Contains(line, "\x1b[0m") && !strings.Contains(line, "\x1b[m") {
			t.Fatalf("style continues into next row: %q", line)
		}
	}
	for _, line := range markdownLines("**text** \x1b]52;c;ZGF0YQ==\a\x1b[2J\n\n[link](https://example.org/&#x1b;[2J) &#x9b;1m\u202e", 24) {
		if strings.ContainsAny(ansi.Strip(line), "\x1b\a\u009b\u202e") || strings.Contains(line, "\x1b]") || strings.Contains(line, "\x1b[2J") {
			t.Fatalf("unsafe terminal sequence: %q", line)
		}
	}
}

func TestMarkdownBlocksAndTables(t *testing.T) {
	input := "Title\n=====\n\nEscape \\*literal\\*, soft\nbreak. `a\nb`\n\n---\n\n" +
		"|File|Status|\n|---|---|\n|`src/index.ts`|**OK**|\n|日本|[link](doc)|\n\n" +
		"![diagram](diagram.svg)\n\n    *literal code*\n\n<https://example.org>"
	for _, width := range []int{18, 24, 37, 100} {
		lines := markdownLines(input, width)
		for _, line := range lines {
			if ansi.StringWidth(line) > width {
				t.Fatalf("%d columns overflow %q", width, line)
			}
		}
		view := ansi.Strip(strings.Join(lines, "\n"))
		if width == 100 {
			for _, s := range []string{"Escape *literal*, soft break. a b", "File", "Status", "src/index.ts", "OK", "日本", "link (doc)", "diagram", "diagram.svg", "*literal code*", "https://example.org"} {
				if !strings.Contains(view, s) {
					t.Errorf("missing %q in %s", s, view)
				}
			}
		}
	}
}

func TestInboxAndReviewPanelsRenderProseOnly(t *testing.T) {
	m := phone(t)
	i := client.Issue{Target: client.Target{ProjectID: "tasks", IssueID: "t-123", Version: "1"}, Task: &client.Task{Mode: "inspect"}, PR: &client.PR{URL: "https://github.com/acme/docs/pull/99", State: "UNKNOWN", Head: "abcdef123456"}, Title: "Review PR #99", Attention: &client.Attention{Kind: "delivered", Summary: "**Review** ready."}, Actions: []string{"follow-up"}}
	m.s.Issues = []client.Issue{i}
	m.selected = i.Target.Ref()
	for _, q := range []string{"acme/docs#99", "Review ACME/docs#99", "acme/docs #99", "t-123"} {
		m.query = q
		if len(m.rows()) != 1 {
			t.Fatal("could not find a Slack alert by", q)
		}
	}
	m.query = ""
	m.w, m.h = 140, 42
	if got := ansi.Strip(m.View()); strings.Contains(got, "**Review**") || !strings.Contains(got, "Review ready.") || !strings.Contains(got, "GitHub status pending") {
		t.Fatal(got)
	}
	press(m, "enter")
	m.detail = detail{Issue: i, Result: findings, Description: "**Task**", Plan: "*plan*", Workspace: "/workspace/**literal**"}
	check := func() {
		t.Helper()
		got := ansi.Strip(m.View())
		if strings.Contains(got, "**Verdict:**") || !strings.Contains(got, "Verdict: Looks good.") {
			t.Fatal(got)
		}
		fits(t, *m)
	}
	check()
	if got := ansi.Strip(m.View()); !strings.Contains(got, "Patch only · abcdef12") || strings.Contains(got, "/workspace/**literal**") {
		t.Fatal(got)
	}
	i.Task.Paths = []string{m.detail.Workspace}
	if got := ansi.Strip(m.View()); !strings.Contains(got, "Patch abcdef12 · read-only checkout") || !strings.Contains(got, "/workspace/**literal**") {
		t.Fatal(got)
	}
	i.Task.ReviewContext = &client.ReviewContext{Kind: "base", Commit: "fedcba98765"}
	if got := ansi.Strip(m.View()); !strings.Contains(got, "Source · PR base fedcba98") || !strings.Contains(m.detail.text(), "base fedcba98765 (read-only)") {
		t.Fatal(got)
	}
	press(m, "tab")
	press(m, "**keep draft markers**")
	check()
	if m.draft != "**keep draft markers**" || !strings.Contains(m.View(), m.draft) || m.detail.Result != findings || !strings.Contains(m.detail.text(), "**Verdict:**") {
		t.Fatal("presentation modified the source or draft")
	}
	press(m, "esc")
	m.review = true
	m.detail.Review = findings
	check()
}

func TestPhoneTitleKeepsGitHubReferenceVisible(t *testing.T) {
	m := phone(t)
	i := client.Issue{Target: client.Target{ProjectID: "tasks", IssueID: "t-123", Version: "1"}, Title: "Get https://github.com/acme/example/pull/123 green"}
	m.s.Issues = []client.Issue{i}
	m.selected = i.Target.Ref()
	m.query = "acme/example#123"
	if got := ansi.Strip(strings.Join(m.abovePreview(38, 13), "\n")); !strings.Contains(got, "Get acme/example#123 green") || strings.Contains(got, "https://") {
		t.Fatal(got)
	}
	if len(m.rows()) != 1 || m.rows()[0].Title != i.Title {
		t.Fatal("search changed the source")
	}
}

func TestMarkdownFieldsStayIndependent(t *testing.T) {
	i := client.Issue{Title: "Example"}
	m := model{section: "issue", detail: detail{Issue: i, Result: "```\n**literal**", Review: "**New review**", Workspace: "/repo/*literal*"}}
	got := ansi.Strip(strings.Join(m.contextLines(i, 60), "\n"))
	if !strings.Contains(got, "**literal**") || !strings.Contains(got, "Review\nNew review") || !strings.Contains(got, "/repo/*literal*") {
		t.Fatal(got)
	}
}
