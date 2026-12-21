package main

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"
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
	// A PR list can have one open PR. Explicit links make a batch from two.
	list := ""
	if !slack {
		list = listRepository(description)
		if list == "" {
			list = namedRepository(description, items)
		}
		if list == "" {
			list = checkoutRepository(description)
		}
	}
	least := 2
	if list != "" {
		least = 1
	}
	if !ok || len(items) < least || len(items) > 20 || a["kind"] != "review-batch" || len(a) != 3 {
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
		// The request names the repository, not the PRs. Accept only PRs of
		// that repository.
		if list != "" {
			for _, url := range urls {
				if !strings.HasPrefix(strings.ToLower(url), "https://github.com/"+list+"/pull/") {
					return bad()
				}
			}
			return nil
		}
		for _, url := range urls {
			if !regexp.MustCompile(`(?i)(?:^|[\s(<\[])` + regexp.QuoteMeta(url) + `(?:$|[\s/>?#)\],!;:]|\.(?:\s|$))`).MatchString(description) {
				return bad()
			}
		}
	}
	return nil
}

// The link of the PR list of a repository, for example
// https://github.com/example/demo/pulls. The host reads the open PRs.
var pullList = regexp.MustCompile(`(?i)(?:^|[\s(<\[])https://github\.com/([\w-]+/[\w.-]+)/pulls(?:$|[\s/>?#)\],!;:]|\.(?:\s|$))`)
var pullLink = regexp.MustCompile(`(?i)https://github\.com/[\w-]+/[\w.-]+/pull/[1-9]`)

// listRepository returns the repository of a request that has one PR list
// link and no PR link. The result is in lower case.
func listRepository(description string) string {
	if pullLink.MatchString(description) {
		return ""
	}
	repo := ""
	for _, m := range pullList.FindAllStringSubmatch(description, -1) {
		name := strings.ToLower(m[1])
		if repo != "" && repo != name {
			return ""
		}
		repo = name
	}
	return repo
}

var itemRepository = regexp.MustCompile(`(?i)^https://github\.com/([\w-]+/[\w.-]+)/pull/[1-9]`)

// namedRepository returns the repository of the first item when the request
// names it in the short form OWNER/REPO and has no PR link. The host decides
// which words make a PR list. This check only makes sure that the operator
// wrote the name of the repository. The result is in lower case.
func namedRepository(description string, items []any) string {
	if pullLink.MatchString(description) || len(items) == 0 {
		return ""
	}
	row, _ := items[0].(obj)
	m := itemRepository.FindStringSubmatch(val(row, "url"))
	if m == nil {
		return ""
	}
	repo := strings.ToLower(m[1])
	if !regexp.MustCompile(`(?i)(?:^|[\s(<\[,])` + regexp.QuoteMeta(repo) + `(?:$|['\s>)\],.!?;:])`).MatchString(description) {
		return ""
	}
	return repo
}

var reviewCheckout = regexp.MustCompile(`(?:^|[\s(<\[,])("~?/[^"\r\n]+"|'~?/[^'\r\n]+'|~?/[^\s"'<>()[\],!?;:]+)`)
var reviewSet = regexp.MustCompile(`(?i)\b(?:prs|pull requests)\b|\b(?:all|each|every|open)\b[^.]*?\b(?:pr|pull request)\b`)

// The host decides which requests start reviews. Independently check the
// origin of the operator's checkout before accepting any PRs for that path.
func checkoutRepository(description string) string {
	if pullLink.MatchString(description) || pullList.MatchString(description) || !reviewSet.MatchString(description) {
		return ""
	}
	paths := reviewCheckout.FindAllStringSubmatch(description, 2)
	if len(paths) != 1 {
		return ""
	}
	root := strings.Trim(strings.TrimSuffix(paths[0][1], "."), "'\"")
	if rest, ok := strings.CutPrefix(root, "~/"); ok {
		home, err := os.UserHomeDir()
		if err != nil {
			return ""
		}
		root = filepath.Join(home, rest)
	}
	timeout, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	origin, err := exec.CommandContext(timeout, "git", "-C", root, "config", "--local", "--get", "remote.origin.url").Output()
	if err != nil {
		return ""
	}
	match := remote.FindStringSubmatch(strings.ToLower(strings.TrimSpace(string(origin))))
	if match == nil {
		return ""
	}
	return match[1]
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

// A request for each open PR of one repository. The host reads the list and
// leaves out a PR that has a review of its current commit.
var listURL = regexp.MustCompile(`^https://github\.com/[\w-]+/[\w.-]+/pulls/?$`)

func reviewList(link string) error {
	if opt.again || opt.ref != "" {
		return fail(2, "Choose one task reference for a re-review.")
	}
	if !slices.Contains(cli.Meta.Capabilities, "review-lists") {
		return fail(4, "Update workgraphd to review a PR list.")
	}
	plans, e := resolveTask(obj{"hostId": cli.Meta.HostID, "description": "review " + link})
	if e != nil {
		return e
	}
	if len(plans.Choices) != 1 || plans.Choices[0].Action["kind"] != "review-batch" {
		return fail(4, "Expected a private review batch. Nothing submitted.")
	}
	return reviewBatch(plans.Choices[0])
}

func reviewBatch(c taskChoice) error {
	text := batchText(c)
	if opt.preview {
		return listResult(c.Action, text)
	}
	show(text)
	return send(envelope(c.Action))
}
