package main

import (
	"bufio"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/spf13/cobra"
)

type taskChoice struct {
	Label    string `json:"label"`
	Location string `json:"location"`
	Action   obj    `json:"action"`
}
type taskPlans struct {
	HostID  string       `json:"hostId"`
	Choices []taskChoice `json:"choices"`
}

func taskCommand() *cobra.Command {
	var paths, after []string
	var scratch, readOnly, preview bool
	cmd := &cobra.Command{Use: "run [TEXT]", Short: "Start a task with or without a project", RunE: func(_ *cobra.Command, args []string) error {
		if !slices.Contains(cli.Meta.Commands, "run") {
			return fail(4, "Task execution requires an active work host.")
		}
		description, err := input(args, "What should Pi do?")
		if err != nil {
			return err
		}
		if wantsPR(description) {
			return fail(2, "Choose the verified result first. Use workg deliver REF.")
		}
		if strings.TrimSpace(description) == "" {
			return fail(2, "Describe a task.")
		}
		req := obj{"hostId": cli.Meta.HostID, "description": description, "readOnly": readOnly, "scratch": scratch}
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
		if !scratch && len(paths) == 0 && !confirm(lines[choice]+"\nStart this task?") {
			f := fail(2, "No task submitted. Use --preview to inspect the plan or --cwd or --scratch for an explicit workspace.")
			f.Problem["choices"] = plans.Choices
			return f
		}
		return send(envelope(plans.Choices[choice].Action))
	}}
	f := cmd.Flags()
	f.StringArrayVar(&paths, "cwd", nil, "workspace on the host (repeat for a read-only comparison)")
	f.StringArrayVar(&after, "after", nil, "wait for a host task's result (repeatable)")
	f.BoolVar(&scratch, "scratch", false, "use a private task directory without inferring a repository")
	f.BoolVar(&readOnly, "read-only", false, "inspect files with read-only Pi tools")
	f.BoolVar(&preview, "preview", false, "resolve workspaces without starting work")
	cmd.MarkFlagsMutuallyExclusive("scratch", "cwd")
	return cmd
}

func resolveTask(req obj) (taskPlans, error) {
	var plans taskPlans
	if err := cli.Post(ctx, "/task-plans", req, &plans); err != nil {
		return plans, err
	}
	if plans.HostID != cli.Meta.HostID || len(plans.Choices) == 0 {
		return plans, fail(4, "No matching task plan on this host.")
	}
	description := val(req, "description")
	for _, c := range plans.Choices {
		switch c.Action["kind"] {
		case "review":
			url := val(c.Action, "url")
			if url == "" || !strings.HasSuffix(strings.ToLower(strings.TrimSpace(description)), strings.ToLower(url)) || val(c.Action, "headSha") == "" {
				return plans, fail(4, "Review target changed.")
			}
		case "run":
			if c.Action["description"] != description {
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
