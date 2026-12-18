package main

import (
	"regexp"
	"slices"
	"strings"

	"github.com/gjtorikian/workgraph/workg/client"
)

// Only translate the standard private workflow verdict. Leave free-form
// results, failures and the original JSON intact.
var passedReview = regexp.MustCompile(`^Checked and reviewed locally\. pass blocking=0 advisory=(\d+)(?: criteria=(\d+/\d+))?(?:: .+)?$`)

func taskResult(i client.Issue, raw string) string {
	if i.Task == nil || i.Task.State != "verified" {
		return raw
	}
	base, unchanged := strings.CutSuffix(raw, " No files changed.")
	fields := passedReview.FindStringSubmatch(base)
	if fields == nil {
		return raw
	}
	s := "Local checks and review passed"
	if fields[1] != "0" {
		s += " · " + fields[1] + " suggestion"
		if fields[1] != "1" {
			s += "s"
		}
	}
	if fields[2] != "" {
		s += " · " + fields[2] + " criteria met"
	}
	if unchanged {
		s += " · No files changed"
	}
	return s
}

// The host retains the last verdict while a retry waits or runs.
func (d detail) reviewHeading() string {
	if t := d.Issue.Task; t != nil && t.Mode == "workflow" && (t.State == "working" || t.State == "queued") {
		return "Previous verdict"
	}
	return "Review"
}

func (d detail) reviewNote() string {
	if d.Issue.Task != nil && d.Issue.Task.State == "verified" &&
		strings.TrimSuffix(d.Result, " No files changed.") == "Checked and reviewed locally. "+d.Review {
		return ""
	}
	return d.Review
}

// Executions arrive newest first. Only show the first paragraph from
// the worker whose changes were reviewed in the latest completed turn.
func (d detail) verifiedChange() string {
	if d.Issue.Task == nil || d.Issue.Task.State != "verified" || len(d.Turns) == 0 ||
		strings.HasSuffix(d.Result, " No files changed.") {
		return ""
	}
	turn := val(d.Turns[len(d.Turns)-1], "run")
	last := slices.IndexFunc(d.Executions, func(r obj) bool {
		return val(r, "role") == "agent"
	})
	if turn == "" || last < 0 || val(d.Executions[last], "runId") != turn || val(d.Executions[last], "state") != "succeeded" {
		return ""
	}
	var reviewed string
	for _, r := range d.Executions[:last] {
		switch val(r, "role") {
		case "reviewer":
			if val(r, "state") != "succeeded" {
				return ""
			}
			if reviewed == "" {
				reviewed = val(r, "runId")
			}
		case "implementer", "revision":
			if reviewed == "" || val(r, "runId") != reviewed || val(r, "state") != "succeeded" {
				return ""
			}
			summary := val(r, "summary")
			body, ok := strings.CutPrefix(summary, "Implementation worker finished: success — ")
			if !ok {
				body, ok = strings.CutPrefix(summary, "Revision worker finished: success — ")
			}
			first, _, _ := strings.Cut(strings.TrimSpace(body), "\n\n")
			if !ok || strings.HasPrefix(first, "{") || strings.HasPrefix(first, "```") || strings.HasSuffix(first, "…") {
				return ""
			}
			return clipped(flat(first), 320)
		}
	}
	return ""
}

// Host-generated review titles put the part that distinguishes adjacent PRs
// last. Keep the reference on the second line and the subject on the first.
func reviewSubject(i client.Issue) string {
	if i.PR == nil {
		return ""
	}
	title := flat(i.Title)
	if subject, ok := strings.CutPrefix(title, "Review "+i.PR.URL+" · "); ok {
		return strings.TrimSpace(subject)
	}
	if match := githubItem.FindStringSubmatch(i.PR.URL); match != nil {
		if subject, ok := strings.CutPrefix(title, "Review PR #"+match[2]+": "); ok {
			return strings.TrimSpace(subject)
		}
	}
	return ""
}

// Both review paths are private. A task keeps its read-only conversation
// even after the operator starts a separate editable checkout.
func reviewTask(i client.Issue) bool {
	return i.Task != nil && i.Task.Mode == "inspect" && i.PR != nil
}

// Omit only a repeated heading, never a first paragraph that includes a
// verdict or any other findings. Full context retains the original text.
func reviewBody(i client.Issue, result string) string {
	if title := reviewSubject(i); title != "" {
		heading := `**Private review of ` + inboxTitle(i.PR.URL) + `: "` + title + `"**`
		if first, rest, ok := strings.Cut(result, "\n\n"); ok && first == heading {
			return rest
		}
	}
	return result
}

func reviewScope(i client.Issue) []string {
	if !reviewTask(i) || i.PR.Head == "" {
		return nil
	}
	head := i.PR.Head[:min(8, len(i.PR.Head))]
	if len(i.Task.Paths) == 0 {
		return []string{"Patch only · " + head + " · no checkout"}
	}
	c := i.Task.ReviewContext
	if c == nil {
		return []string{"Patch " + head + " · read-only checkout"}
	}
	if c.Kind == "head" && c.Commit == i.PR.Head {
		return []string{"PR head " + head + " · read-only"}
	}
	where := map[string]string{"head": "PR head", "base": "PR base", "local": "local commit"}[c.Kind]
	if where == "" {
		where = "snapshot"
	}
	return []string{"Patch " + head + " · read-only", "Source · " + where + " " + c.Commit[:min(8, len(c.Commit))]}
}

func pullStatus(status []string, w int) []string {
	var lines []string
	for _, value := range status {
		mark := accent.Render("• ")
		switch {
		case strings.Contains(value, "failing"), value == "conflicts", value == "changes requested":
			mark = highlight.Render("× ")
		case value == "checks passing", value == "approved":
			mark = accent.Render("✓ ")
		}
		for _, line := range wrap(value, w-2) {
			lines = append(lines, mark+line)
			mark = "  "
		}
	}
	return lines
}

// Keep the same document in the Inbox and the focused reader. Keep prose
// at a readable width even when the terminal spans a whole monitor.
func (m model) contextLines(i client.Issue, width int) []string {
	w := min(width, 96)
	d := m.detail
	links := taskLinks(i, d)
	title := reviewSubject(i)
	if title == "" {
		title = linkedTitle(i.Title, links)
	}
	facts := pullDetails(i.PR)
	scope := reviewScope(i)
	compact := width < 55
	side := width >= 100 && len(facts.status) > 0 && len(links) == 1
	titleWidth := w
	if side {
		titleWidth = min(w, width-32)
	}

	var lines []string
	for _, line := range wrap(title, titleWidth) {
		lines = append(lines, heading.render(line))
	}
	if related, label := m.linkedCard(i); label != "" && (m.section == "issue" || m.section == "inbox") {
		message := "Original review"
		if related.Task.EditSource != nil {
			message = "Local edits · " + humanState(related)
		}
		for _, line := range wrap(message+" · "+related.Target.IssueID, titleWidth) {
			lines = append(lines, heading.render(line))
		}
	} else if saved, ok := m.savedEdit(i); ok {
		for _, line := range wrap("Verified locally · "+saved.Target.IssueID, titleWidth) {
			lines = append(lines, heading.render(line))
		}
		lines = append(lines, wrap("v  Saved diff in Archive", titleWidth)...)
	}
	// A review on an obsolete commit or with limited source access must
	// say so before the findings, even in the small stacked preview.
	if !compact {
		lines = append(lines, linkLines(links, titleWidth)...)
		links = nil
	} else if i.PR != nil && i.PR.Changed && i.PR.State == "OPEN" {
		lines = append(lines, pullStatus(facts.status[:1], w)...)
		facts.status = facts.status[1:]
	}
	if !compact || len(scope) > 1 || reviewTask(i) && len(i.Task.Paths) == 0 {
		for _, value := range scope {
			for _, line := range wrap(value, titleWidth) {
				lines = append(lines, dim.Render(line))
			}
		}
		scope = nil
	}
	switch {
	case side:
		lines = columns(lines, pullStatus(facts.status, 29), titleWidth)
		facts.status = nil
	case !compact:
		lines = append(lines, pullStatus(facts.status, w)...)
		facts.status = nil
	}
	if !m.offline && d.Issue.Target != i.Target {
		if m.detailError != "" {
			lines = append(lines, wrap(m.detailError, w)...)
		} else if m.pending != nil {
			lines = append(lines, dim.Render("Loading details…"))
		}
	}
	lines = append(lines, m.issueBody(i, w)...)
	if len(facts.state) > 0 || len(links) > 0 {
		lines = append(lines, "")
		lines = append(lines, linkLines(links, w)...)
		lines = append(lines, pullStatus(facts.status, w)...)
		for _, line := range scope {
			lines = append(lines, wrap(line, w)...)
		}
		if len(facts.state) > 0 {
			state := strings.Join(facts.state, " · ")
			if !strings.HasPrefix(state, "GitHub") {
				state = "GitHub · " + state
			}
			lines = append(lines, wrap(state, w)...)
			if len(facts.activity) > 0 {
				for _, line := range wrap(strings.Join(facts.activity, " · "), w) {
					lines = append(lines, dim.Render(line))
				}
			}
		}
	}
	return lines
}
