package main

import (
	"fmt"
	"regexp"
	"slices"
	"strings"

	"github.com/gjtorikian/workgraph/workg/client"
	"github.com/spf13/cobra"
)

// A narrow, whole-message instruction. A sentence mentioning a PR is
// ordinary feedback. The match opens a preview and never confirms it.
var requestPR = regexp.MustCompile("(?i)^(please )?(make|open|create) (a |the )?(pr|pull request)( please)?[.!?]*$")

func wantsPR(s string) bool {
	return requestPR.MatchString(strings.Join(strings.Fields(s), " "))
}

type deliveryPlan struct {
	HostID string `json:"hostId"`
	Action obj    `json:"action"`
	Stat   string `json:"stat"`
}

func (p deliveryPlan) text() string {
	a := p.Action
	return fmt.Sprintf("Push a new branch and open a PR?\n%s → %s\n%s\nReviewed tree %.12s\n\nCommit\n%s\n\nPull request\n%s\n\n%s\n\n%s",
		flat(val(a, "repository")), flat(val(a, "baseBranch")), flat(val(a, "branch")), flat(val(a, "tree")),
		safe(val(a, "commitMessage")), flat(val(a, "title")), safe(val(a, "body")), safe(p.Stat))
}

func (p deliveryPlan) matches(t client.Target) bool {
	a := p.Action
	b, _ := a["target"].(obj)
	for _, field := range []string{"baseCommit", "tree", "repository", "baseBranch", "branch", "commitMessage", "title", "body"} {
		value, _ := a[field].(string)
		if strings.TrimSpace(value) == "" {
			return false
		}
	}
	return cli != nil && p.HostID != "" && p.HostID == cli.Meta.HostID && a["kind"] == "deliver" && a["confirmed"] == true && b["projectId"] == t.ProjectID && b["issueId"] == t.IssueID && b["version"] == t.Version
}
func previewDelivery(i client.Issue) (deliveryPlan, error) {
	var p deliveryPlan
	if !slices.Contains(i.Actions, "deliver") && slices.Contains(cli.Meta.Commands, "deliver") {
		var fresh detail
		if err := cli.Get(ctx, i.Target.Path(), &fresh); err != nil {
			return p, err
		}
		if fresh.Issue.Target.Ref() != i.Target.Ref() {
			return p, fail(4, "Result changed. Refresh first.")
		}
		i = fresh.Issue
	}
	if !slices.Contains(i.Actions, "deliver") || !slices.Contains(cli.Meta.Commands, "deliver") {
		return p, fail(4, "This item has no verified change ready for a new PR.")
	}
	if err := cli.Get(ctx, i.Target.Path()+"/delivery", &p); err != nil {
		return p, err
	}
	if !p.matches(i.Target) {
		return p, fail(4, "The delivery target changed. Inspect the result again.")
	}
	return p, nil
}

type localDiff struct {
	HostID string        `json:"hostId"`
	Target client.Target `json:"target"`
	Diff   string        `json:"diff"`
}

func hasLocalDiff(i client.Issue) bool {
	return i.Attention != nil && i.Attention.Kind == "verified" ||
		i.Task != nil && i.Task.Mode == "workflow" && i.Task.State == "verified" ||
		editSource(i) != nil && i.Task.State == "delivered" && i.PR != nil
}

func readLocalDiff(t client.Target) (localDiff, error) {
	var d localDiff
	if err := cli.Get(ctx, t.Path()+"/diff", &d); err != nil {
		return d, err
	}
	if d.HostID != cli.Meta.HostID || d.Target != t {
		return d, fail(4, "The selected result changed. Refresh first.")
	}
	return d, nil
}
func deliver(i client.Issue, preview bool) error {
	p, err := previewDelivery(i)
	if err != nil {
		return err
	}
	if preview {
		return listResult(p, p.text())
	}
	show(p.text())
	return send(envelope(p.Action))
}
func deliveryCommand() *cobra.Command {
	var preview bool
	c := &cobra.Command{Use: "deliver REF", Short: "Push the verified change and open a PR", Args: cobra.ExactArgs(1), RunE: func(_ *cobra.Command, args []string) error {
		s, err := cli.Work(ctx, true)
		if err != nil {
			return err
		}
		i, err := s.Resolve(args[0])
		if err != nil {
			return err
		}
		return deliver(i, preview)
	}}
	c.Flags().BoolVar(&preview, "preview", false, "draft the commit and PR with Pi and inspect the destination and files without publishing")
	return c
}
