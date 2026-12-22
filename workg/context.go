package main

import (
	"strings"
	"time"

	"github.com/charmbracelet/x/ansi"
	"github.com/gjtorikian/workgraph/workg/client"
)

// Keep the operator's request separate from the generated continuation
// instructions, prior reviews and imported issue body. Preserve the original
// text (including unfamiliar formats) in the full request reader.
type requestSummary struct {
	text        string
	local, more bool
}

func summarizeRequest(d detail) requestSummary {
	content := strings.TrimSpace(d.Description)
	var r requestSummary
	if body, ok := strings.CutPrefix(content, "## Current follow-up request\n\n"); ok {
		if ask, rest, found := strings.Cut(body, "\n\nContinue from the existing work. The request above is the task for this run"); found {
			content = strings.TrimSpace(ask)
			r.more = true
			wrapper, _, _ := strings.Cut(rest, "\n\n## Original issue")
			r.local = strings.Contains(wrapper, "Keep changes local for checks and independent review. Do not push, publish a PR, approve, merge or post comments.")
		}
	}
	if strings.EqualFold(flat(content), flat(d.Issue.Title)) {
		return r
	}
	if strings.HasPrefix(content, "Imported from ") {
		_, rest, found := strings.Cut(content, "\n")
		r.more = true
		if !found {
			return r
		}
		content = strings.TrimSpace(rest)
	}
	if ansi.StringWidth(flat(content)) > 260 || strings.Count(content, "\n") > 4 {
		r.more = true
		paragraph, _, _ := strings.Cut(content, "\n\n")
		content = ansi.Truncate(flat(paragraph), 260, "…")
	}
	r.text = content
	return r
}

func (m model) background() bool {
	return m.section == "plan" || m.section == "request"
}

func (d detail) hasContext() bool {
	return d.Description != "" || d.Workspace != "" || d.Review != "" || d.Result != "" || d.Acceptance != "" || d.Planning != ""
}

func (m *model) backgroundKey(key string) bool {
	if m.background() {
		if key == "esc" || key == "left" || key == "p" && m.section == "plan" || key == "o" && m.section == "request" {
			m.section, m.scroll = "issue", m.issuePos
		}
		return true
	}
	if m.section != "issue" || (key != "p" && key != "o") {
		return false
	}
	i, ok := m.current()
	if !ok || i.Target != m.detail.Issue.Target {
		return false
	}
	switch {
	case key == "p" && m.detail.Plan != "":
		m.section = "plan"
	case key == "o" && m.detail.hasContext():
		m.section = "request"
	default:
		return false
	}
	m.issuePos, m.scroll = m.scroll, 0
	return true
}

func (m model) backgroundLines(i client.Issue, w int) []string {
	d := m.detail
	if d.Issue.Target != i.Target {
		return wrap("Task changed. Refreshing details…", w)
	}
	if m.section == "plan" {
		if d.Plan == "" {
			return wrap("The plan changed. Esc to return.", w)
		}
		return markdownLines(planText(d.Plan), w)
	}
	var lines []string
	for _, part := range []struct{ label, text string }{
		{"Implementation report", d.Result}, {"Review", d.Review}, {"Request", d.Description}, {"Acceptance", d.Acceptance}, {"Planning", d.Planning},
	} {
		if part.text == "" || part.label == "Review" && part.text == d.Result {
			continue
		}
		if len(lines) > 0 {
			lines = append(lines, "")
		}
		lines = append(lines, accent.Render(part.label))
		lines = append(lines, markdownLines(part.text, w)...)
	}
	if d.Workspace != "" {
		lines = append(lines, "", accent.Render("Workspace"))
		lines = append(lines, wrap(d.Workspace, w)...)
	}
	return lines
}

func activityHint(i client.Issue) string {
	if i.Status != "in_progress" || i.Attention != nil || i.State == "done" {
		return ""
	}
	switch val(i.Current, "state") {
	case "quiet":
		return "No update for at least 90 seconds. A command or model may still be running."
	case "unknown":
		return "No worker report for this attempt. Check Runs for the last recorded activity before retrying."
	}
	return ""
}

// Fetching has taken a slot but the durable trace stays queued until
// the reviewer starts, so a restart can repeat the fetch safely.
func fetchingReview(i client.Issue) bool {
	return reviewTask(i) && i.Task.State == "working" && val(i.Current, "state") == "queued"
}

// A task trace's summary may be the raw contents of a file, a tool result,
// or an unfinished message. Only the run reader should display that stream.
func taskProgress(i client.Issue, asOf string, w int) []string {
	if i.Task.State == "queued" {
		return nil
	}
	state := "Working"
	if fetchingReview(i) {
		state = "Fetching the PR from GitHub…"
	} else if status := stepStatus(i, asOf); status != "" {
		state = status
	} else if reviewTask(i) {
		state = "Read-only review"
	} else if i.Task.Mode == "workflow" && i.Phase != nil {
		switch *i.Phase {
		case "planning":
			state = "Planning"
		case "implementing":
			state = "Implementing"
		case "reviewing":
			state = "Reviewing changes"
		case "revising":
			state = "Revising after review"
		case "verifying":
			state = "Verifying changes"
		}
	}
	lines := []string{""}
	for _, line := range wrap(state, w) {
		lines = append(lines, accent.Render(line))
	}
	if !currentStepWorker(i) {
		return lines
	}
	previous := val(i.Current, "state") == "succeeded" || val(i.Current, "state") == "finished"
	if role := val(i.Current, "role"); previous && role != "" {
		lines = append(lines, wrap("Last run     "+role+" finished", w)...)
	}
	now, _ := time.Parse(time.RFC3339, asOf)
	for _, field := range []struct{ name, label string }{
		{"startedAt", "Started      "}, {"lastActivityAt", "Last update  "},
	} {
		if previous && field.name == "startedAt" {
			continue
		}
		at, err := time.Parse(time.RFC3339, val(i.Current, field.name))
		if err != nil {
			continue
		}
		value := at.Local().Format("15:04:05")
		if age := now.Sub(at); field.name == "lastActivityAt" && age >= 0 {
			value += "  (" + age.Truncate(time.Second).String() + " ago)"
		}
		lines = append(lines, wrap(field.label+value, w)...)
	}
	if tool := val(i.Current, "lastTool"); !previous && tool != "" {
		calls := val(i.Current, "toolCalls")
		label := " calls"
		if calls == "1" {
			label = " call"
		}
		lines = append(lines, wrap("Last tool    "+tool+"  ("+calls+label+")", w)...)
	}
	if hint := activityHint(i); hint != "" {
		lines = append(lines, wrap(hint, w)...)
	}
	if i.Operation != nil && i.Operation.Name == "drafting comment" {
		lines = append(lines, wrap("Private draft · nothing posted to GitHub", w)...)
	} else if reviewTask(i) {
		lines = append(lines, wrap("This reply can suggest changes. It cannot edit files or run tests.", w)...)
	}
	return lines
}

func activityLines(i client.Issue, d detail, loaded bool, w int) []string {
	if i.Current == nil || !currentStepWorker(i) || repeatedActivity(i, d, loaded) {
		return nil
	}
	role, state, summary := val(i.Current, "role"), val(i.Current, "state"), val(i.Current, "summary")
	if state == "succeeded" && (role == "planner" || role == "reviewer") && strings.Contains(summary, "success — {") {
		// The reader has the saved plan/verdict. Runs retains the raw event.
		return nil
	}
	label := role + " · " + state
	if when := val(i.Current, "lastActivityAt"); when != "" && (state == "working" || state == "quiet") {
		label += " · last update " + shortTime(when)
	}
	lines := append([]string{""}, wrap(label, w)...)
	if hint := activityHint(i); hint != "" {
		lines = append(lines, wrap(hint, w)...)
	}
	if loaded && clippedCompletion(summary) {
		lines = append(lines, wrap("Activity preview · full report unavailable", w)...)
	}
	if summary != "" && summary != "progress" {
		if i.Status == "in_progress" && (len(summary) > 320 || strings.Count(summary, "\n") > 2) {
			lines = append(lines, wrap("See Runs for tool output.", w)...)
		} else {
			lines = append(lines, markdownLines(summary, w)...)
		}
	}
	return lines
}
