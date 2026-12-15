package main

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
)

// Validate the action before presenting it. In particular, a Slack lookup
// may return canonical GitHub URLs, never a prompt copied out of Slack.
func validateBatch(plans taskPlans, description string, slack bool) error {
	bad := func() error { return fail(4, "Invalid private review batch. Nothing submitted.") }
	if len(plans.Choices) != 1 || (slack && plans.Via != "slack") || (!slack && plans.Via != "") {
		return bad()
	}
	a := plans.Choices[0].Action
	items, ok := a["items"].([]any)
	if !ok || len(items) < 2 || len(items) > 20 || a["kind"] != "review-batch" || len(a) != 3 {
		return bad()
	}
	seen := map[string]bool{}
	var urls []string
	for _, x := range items {
		row, ok := x.(obj)
		if !ok {
			return bad()
		}
		url, head := val(row, "url"), val(row, "headSha")
		_, title := row["title"].(string)
		key := strings.ToLower(url)
		if !reviewURL.MatchString(url) || !reviewHead.MatchString(head) || !title || seen[key] {
			return bad()
		}
		seen[key] = true
		urls = append(urls, url)
	}
	for _, x := range items {
		row := x.(obj)
		if parent := val(row, "after"); parent != "" && (!seen[strings.ToLower(parent)] || strings.EqualFold(parent, val(row, "url"))) {
			return bad()
		}
	}
	if slack {
		if !strings.EqualFold(val(a, "description"), "review "+strings.Join(urls, "\n")) {
			return bad()
		}
	} else {
		if val(a, "description") != description {
			return bad()
		}
		for _, url := range urls {
			if !regexp.MustCompile(`(?i)(?:^|[\s(<\[])` + regexp.QuoteMeta(url) + `(?:$|[\s/>?#)\],!;:]|\.(?:\s|$))`).MatchString(description) {
				return bad()
			}
		}
	}
	return nil
}

func batchText(c taskChoice) string {
	lines := []string{flat(c.Label), flat(c.Location)}
	items, _ := c.Action["items"].([]any)
	for j, x := range items {
		i, _ := x.(obj)
		head := val(i, "headSha")
		line := fmt.Sprintf("%d. %s · %s", j+1, inboxTitle(val(i, "url")), head[:min(len(head), 8)])
		if title := flat(val(i, "title")); title != "" {
			line += "\n   " + title
		}
		if after := val(i, "after"); after != "" {
			line += "\n   after " + inboxTitle(after)
		}
		lines = append(lines, line)
	}
	return strings.Join(lines, "\n")
}

func reviewLinks(args []string) error {
	if opt.again || opt.ref != "" {
		return fail(2, "Choose one task reference for a re-review.")
	}
	if !slices.Contains(cli.Meta.Capabilities, "review-batches") {
		return fail(4, "Update workgraphd for private review batches.")
	}
	urls := make([]string, 0, len(args))
	seen := map[string]bool{}
	for _, arg := range args {
		if !reviewURL.MatchString(arg) {
			return fail(2, "Supply exact GitHub PR URLs, one per argument.")
		}
		if key := strings.ToLower(arg); !seen[key] {
			urls = append(urls, arg)
			seen[key] = true
		}
	}
	if len(urls) < 2 {
		return fail(2, "Give two distinct PR URLs or review the single URL.")
	}
	plans, e := resolveTask(obj{"hostId": cli.Meta.HostID, "description": "review " + strings.Join(urls, "\n")})
	if e != nil {
		return e
	}
	if len(plans.Choices) != 1 || plans.Choices[0].Action["kind"] != "review-batch" {
		return fail(4, "Expected a private review batch. Nothing submitted.")
	}
	items, _ := plans.Choices[0].Action["items"].([]any)
	if len(items) != len(urls) {
		return fail(4, "Review targets changed. Nothing submitted.")
	}
	for j, item := range items {
		row, _ := item.(obj)
		if !strings.EqualFold(val(row, "url"), urls[j]) {
			return fail(4, "Review targets changed. Nothing submitted.")
		}
	}
	return reviewBatch(plans.Choices[0])
}

func reviewBatch(c taskChoice) error {
	text := batchText(c)
	if opt.preview {
		return listResult(c.Action, text)
	}
	if !confirm(text + "\nStart these private reviews?") {
		return fail(2, "No reviews submitted. Use --preview to inspect or --yes to start.")
	}
	return send(envelope(c.Action))
}
