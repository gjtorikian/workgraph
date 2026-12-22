package main

import (
	"bufio"
	"context"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/spf13/cobra"
)

type taskChoice struct {
	confirm  string // Set only by the client for a separate operator confirmation.
	Label    string `json:"label"`
	Location string `json:"location"`
	Action   obj    `json:"action"`
}
type taskPlans struct {
	HostID  string       `json:"hostId"`
	Via     string       `json:"via,omitempty"`
	Choices []taskChoice `json:"choices"`
}

// Only a pasted Slack permalink can resolve to a different URL. Keep this
// intent check in sync with workgraphd's slackReviewRequest. The host parses
// the permalink, reads the exact message and verifies the PR through GitHub.
var slackReviewText = regexp.MustCompile(`(?i)^(?:review(?:\s+this)?(?:\s+pr)?\s+)?https?://(?:[^\s/]*\.)?slack\.com(?:[/:?#]|$)`)
var reviewURL = regexp.MustCompile(`^https://github\.com/[\w-]+/[\w.-]+/pull/[1-9]\d*$`)

// A review request copied from a browser can end in the PR's files tab.
// A request can also name the PR in the short form OWNER/REPO#N.
// Check the whole request before accepting the host's canonical URL.
var singleReview = regexp.MustCompile(`(?i)^(?:(?:(?:can|could|would) you )?(?:please )?review\s+)?(?:(https://github\.com/[\w-]+/[\w.-]+/pull/[1-9]\d*)(?:/(?:changes|files))?/?|([\w-]+/[\w.-]*[\w-])\s?#([1-9]\d*))\s*[?!.]?$`)

// singleReviewURL returns the PR link of a request that is one PR and
// nothing more. The result is empty for each other request.
func singleReviewURL(description string) string {
	m := singleReview.FindStringSubmatch(strings.TrimSpace(description))
	if m == nil {
		return ""
	}
	if m[1] != "" {
		return m[1]
	}
	return "https://github.com/" + m[2] + "/pull/" + m[3]
}

var reviewHead = regexp.MustCompile(`^[a-f0-9]{40}([a-f0-9]{24})?$`)

func taskCommand() *cobra.Command {
	var paths, after []string
	var scratch, readOnly, shell, preview bool
	cmd := &cobra.Command{Use: "run [TEXT]", Short: "Start a task with or without a project", RunE: func(_ *cobra.Command, args []string) error {
		if !slices.Contains(cli.Meta.Commands, "run") {
			return fail(4, "Task execution requires an active work host.")
		}
		description, err := input(args, "What should Pi do?")
		if err != nil {
			return err
		}
		if err := checkUnboundRequest(description); err != nil {
			return err
		}
		if strings.TrimSpace(description) == "" {
			return fail(2, "Describe a task.")
		}
		req := obj{"hostId": cli.Meta.HostID, "description": description, "readOnly": readOnly, "scratch": scratch}
		// A read-only task reads files only. The shell is a separate choice.
		if shell {
			if !readOnly {
				return fail(2, "Use --shell with --read-only. A task that can edit has a shell.")
			}
			if !slices.Contains(cli.Meta.Capabilities, "read-only-shell") {
				return fail(4, "Update workgraphd for a read-only task with a shell.")
			}
			req["shell"] = true
		}
		for j, p := range paths {
			if p == "" {
				return fail(2, "Expected a workspace path.")
			}
			if !strings.HasPrefix(p, "~/") {
				p, err = filepath.Abs(p)
				if err != nil {
					return err
				}
			}
			paths[j] = p
		}
		if len(paths) > 0 {
			req["paths"] = paths
		}
		for j, id := range after {
			after[j] = strings.TrimPrefix(id, "tasks/")
		}
		if len(after) > 0 {
			req["after"] = after
		}
		plans, err := resolveTask(req)
		if err != nil {
			return err
		}
		var lines []string
		for j, c := range plans.Choices {
			if c.Action["kind"] == "review-batch" {
				lines = append(lines, batchText(c))
				continue
			}
			lines = append(lines, fmt.Sprintf("%d. %s\n   %s", j+1, flat(c.Label), flat(c.Location)))
		}
		if preview {
			return listResult(plans, strings.Join(lines, "\n"))
		}
		choice := 0
		if len(plans.Choices) > 1 {
			if opt.json || !tty() {
				f := fail(4, "Several workspaces match. Choose one with --cwd.")
				f.Problem["choices"] = plans.Choices
				return f
			}
			fmt.Fprintln(os.Stderr, strings.Join(lines, "\n"))
			fmt.Fprint(os.Stderr, "Workspace number (Return cancels) ")
			answer, _ := bufio.NewReader(os.Stdin).ReadString('\n')
			n, e := strconv.Atoi(strings.TrimSpace(answer))
			if e != nil || n < 1 || n > len(plans.Choices) {
				return fail(2, "No task submitted.")
			}
			choice = n - 1
		}
		if !scratch && len(paths) == 0 {
			// The host inferred the workspace. Show it with the result.
			show(lines[choice])
		}
		return send(envelope(plans.Choices[choice].Action))
	}}
	f := cmd.Flags()
	f.StringArrayVar(&paths, "cwd", nil, "workspace on the host (repeat for a read-only comparison)")
	f.StringArrayVar(&after, "after", nil, "wait for a host task's result (repeatable)")
	f.BoolVar(&scratch, "scratch", false, "use a private task directory without inferring a repository")
	f.BoolVar(&readOnly, "read-only", false, "keep the workspace unchanged and read files only")
	f.BoolVar(&shell, "shell", false, "with --read-only, run commands in a private copy of the checkout")
	f.BoolVar(&preview, "preview", false, "resolve workspaces without starting work")
	cmd.MarkFlagsMutuallyExclusive("scratch", "cwd")
	return cmd
}

func resolveTask(req obj) (taskPlans, error) {
	return resolveTaskContext(ctx, req)
}

// A directory supplied by the operator is a host path, not a name for Pi
// to guess. Preserve the original text so Rex can check the returned plan.
// Only accept a labelled suffix or an explicit --cwd. Never evaluate shell
// syntax or treat a path mentioned in an issue as a workspace by itself.
const workspaceLiteral = `("(?:~/|/)[^"\r\n]*"|'(?:~/|/)[^'\r\n]*'|(?:~/|/)[^\s"']*)`

var workspaceSuffix = regexp.MustCompile(`(?i)(?:^|\s)(?:(?:dir(?:ectory)?|cwd|workspace|checkout|repo(?:sitory)?)(?:\s+is)?(?:\s+at\s+|\s*[:=]\s*|\s+)|--cwd(?:=|\s+))` + workspaceLiteral + `$`)
var workspacePrefix = regexp.MustCompile(`^--cwd(?:=|\s+)` + workspaceLiteral + `\s+`)
var diagnosticQuestion = regexp.MustCompile(`(?i)^why\s+(?:is|are|did|does|do|has|have|was|were)\b`)

func workspaceHint(description string) (string, string) {
	for _, re := range []*regexp.Regexp{workspaceSuffix, workspacePrefix} {
		if m := re.FindStringSubmatchIndex(description); m != nil {
			return strings.Trim(description[m[2]:m[3]], "'\""), strings.TrimSpace(description[:m[0]] + description[m[1]:])
		}
	}
	return "", description
}

func resolveTaskContext(ctx context.Context, req obj) (taskPlans, error) {
	var plans taskPlans
	description := strings.TrimSpace(val(req, "description"))
	slack := req["scratch"] != true && req["paths"] == nil && req["after"] == nil && slackReviewText.MatchString(description)
	if slack && !slices.Contains(cli.Meta.Capabilities, "slack-review-links") {
		return plans, fail(4, "Update workgraphd for Slack links or paste the GitHub PR URL.")
	}
	if !slack && req["scratch"] != true && req["paths"] == nil {
		if path, rest := workspaceHint(description); path != "" {
			if rest == "" {
				return plans, fail(2, "Describe what to do in this workspace.")
			}
			req = maps.Clone(req)
			req["paths"] = []string{path}
			if diagnosticQuestion.MatchString(rest) {
				req["readOnly"] = true
			}
		}
	}
	if err := cli.Post(ctx, "/task-plans", req, &plans); err != nil {
		return plans, err
	}
	if plans.HostID != cli.Meta.HostID || len(plans.Choices) == 0 {
		return plans, fail(4, "No matching task plan on this host.")
	}
	if len(plans.Choices) == 1 && plans.Choices[0].Action["kind"] == "review-batch" {
		if req["scratch"] == true || req["paths"] != nil || req["after"] != nil || !slices.Contains(cli.Meta.Capabilities, "review-batches") {
			return plans, fail(4, "Unexpected review batch.")
		}
		return plans, validateBatch(plans, val(req, "description"), slack)
	}
	if slack {
		if plans.Via != "slack" || len(plans.Choices) != 1 {
			return plans, fail(4, "Expected one private review from the linked Slack message.")
		}
		choice := &plans.Choices[0]
		a := choice.Action
		url, head := val(a, "url"), val(a, "headSha")
		if a["kind"] != "review" || !reviewURL.MatchString(url) || !reviewHead.MatchString(head) || val(a, "projectId") == "" || a["instructions"] != nil {
			return plans, fail(4, "Invalid Slack review target.")
		}
		choice.Location = inboxTitle(url) + " · " + head[:8] + " · via Slack"
		return plans, nil
	}
	if plans.Via != "" {
		return plans, fail(4, "Unexpected review source.")
	}
	for _, c := range plans.Choices {
		switch c.Action["kind"] {
		case "review":
			url := val(c.Action, "url")
			want := singleReviewURL(description)
			if want == "" || !strings.EqualFold(want, url) || val(c.Action, "headSha") == "" {
				return plans, fail(4, "Review target changed.")
			}
		case "run":
			if c.Action["description"] != req["description"] {
				return plans, fail(4, "Task changed while resolving the workspace.")
			}
		default:
			return plans, fail(4, "Unsupported task proposal.")
		}
	}
	return plans, nil
}

// Rex Lua encodes a decoded empty JSON array as an empty object. Repair
// only this known field, before validation and receipt hashing.
func normalizeTaskEnvelope(env obj) {
	a, ok := env["action"].(obj)
	if !ok || a["kind"] != "run" {
		return
	}
	if paths, ok := a["paths"].(obj); ok && len(paths) == 0 {
		a["paths"] = []string{}
	}
}
