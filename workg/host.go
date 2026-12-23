package main

import (
	_ "embed"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/charmbracelet/x/ansi"
	"github.com/gjtorikian/workgraph/workg/client"
	"github.com/spf13/cobra"
)

//go:embed docs/daily-use.md
var dailyGuide string

//go:embed docs/setup.md
var setupGuide string

func registerHostCommands(root *cobra.Command) {
	var ids, reviews, assigned bool
	var filter, query string
	projects := &cobra.Command{Use: "subscriptions", Aliases: []string{"projects"}, Short: "List or manage registered checkouts", Args: cobra.NoArgs, RunE: func(*cobra.Command, []string) error {
		s, e := cli.Work(ctx, false)
		if e != nil {
			return e
		}
		matches := filterProjects(s.Projects, filter)
		return listResult(matches, projectList(matches, ids))
	}}
	projects.Flags().BoolVar(&ids, "ids", false, "show full project IDs")
	projects.Flags().StringVarP(&filter, "filter", "f", "", "match a name, group or GitHub repository")
	subscribe := func(_ *cobra.Command, a []string) error {
		path, e := filepath.Abs(a[0])
		if e != nil || a[0] == "" {
			return fail(2, "Expected a checkout path")
		}
		return send(envelope(obj{"kind": "project-add", "path": path}))
	}
	unsubscribe := func(_ *cobra.Command, a []string) error {
		s, e := cli.Work(ctx, false)
		if e != nil {
			return e
		}
		p, e := s.Project(a[0])
		if e != nil {
			return e
		}
		return send(envelope(obj{"kind": "project-remove", "projectId": p.ID, "version": p.Version, "confirmed": true}))
	}
	addCmd := func(use string) *cobra.Command {
		return &cobra.Command{Use: use, Short: "Watch a trusted Git checkout", Args: cobra.ExactArgs(1), RunE: subscribe}
	}
	removeCmd := func(use string) *cobra.Command {
		return &cobra.Command{Use: use, Short: "Stop watching a project and keep its checkout and history", Args: cobra.ExactArgs(1), RunE: unsubscribe}
	}
	projects.AddCommand(addCmd("add PATH"), removeCmd("remove PROJECT"))
	root.AddCommand(taskCommand(), deliveryCommand(), workspaceCommand(), addCmd("subscribe PATH"), removeCmd("unsubscribe PROJECT"))
	discover := &cobra.Command{Use: "discover", Short: "Find GitHub requests in registered projects without starting work", Args: cobra.NoArgs, RunE: func(*cobra.Command, []string) error {
		kind := "all"
		if reviews != assigned {
			if reviews {
				kind = "reviews"
			} else {
				kind = "assigned"
			}
		}
		return discoverWork(kind, query)
	}}
	discover.Flags().StringVarP(&query, "filter", "f", "", "match a project, title or GitHub URL")
	discover.Flags().BoolVar(&reviews, "reviews", false, "open PRs requesting your review")
	discover.Flags().BoolVar(&assigned, "assigned", false, "open issues assigned to you")
	root.AddCommand(projects, discover,
		&cobra.Command{Use: "status", Short: "Summarize this host, Inbox, Rex and Slack activity", Args: cobra.NoArgs, RunE: func(*cobra.Command, []string) error { return hostStatus() }},
		&cobra.Command{
			Use:       "guide [setup]",
			Short:     "Read the daily guide or new machine setup offline",
			ValidArgs: []string{"setup"},
			Args:      cobra.MatchAll(cobra.MaximumNArgs(1), cobra.OnlyValidArgs),
			RunE: func(_ *cobra.Command, args []string) error {
				guide := dailyGuide
				if len(args) == 1 {
					guide = setupGuide
				}
				return listResult(obj{"markdown": guide}, strings.TrimSpace(guide))
			},
		})
}

type namedWorkspace struct {
	Name       string `json:"name"`
	Path       string `json:"path"`
	Repository string `json:"githubRepository,omitempty"`
	Available  bool   `json:"available"`
	Review     bool   `json:"review"`
	Version    string `json:"version"`
}

func namedWorkspaces() ([]namedWorkspace, error) {
	var data struct {
		HostID     string           `json:"hostId"`
		Workspaces []namedWorkspace `json:"workspaces"`
	}
	if err := cli.Get(ctx, "/workspaces", &data); err != nil {
		return nil, err
	}
	if data.HostID != cli.Meta.HostID {
		return nil, fail(4, "Workspace host changed. Reconnect first.")
	}
	return data.Workspaces, nil
}

func workspaceCommand() *cobra.Command {
	cmd := &cobra.Command{Use: "workspaces", Aliases: []string{"workspace"}, Short: "Name checkouts for tasks and read-only PR reviews without subscribing", Args: cobra.NoArgs, RunE: func(_ *cobra.Command, _ []string) error {
		rows, err := namedWorkspaces()
		if err != nil {
			return err
		}
		var lines []string
		for _, row := range rows {
			note := "local only"
			switch {
			case !row.Available:
				note = "checkout unavailable"
			case row.Review:
				note = row.Repository + " · read-only reviews"
			case row.Repository != "":
				note = row.Repository + " · multiple matches"
			}
			lines = append(lines, flat(row.Name), "  "+flat(note))
		}
		if len(rows) == 0 {
			lines = append(lines, "No named checkouts. Use workg workspaces add PATH.")
		}
		return listResult(rows, strings.Join(lines, "\n"))
	}}
	var name string
	add := &cobra.Command{Use: "add PATH", Short: "Remember a trusted checkout on the host. Enables read-only review context.", Args: cobra.ExactArgs(1), RunE: func(_ *cobra.Command, args []string) error {
		root := args[0]
		if root == "" {
			return fail(2, "Expected a checkout path")
		}
		if !strings.HasPrefix(root, "~/") {
			path, err := filepath.Abs(root)
			if err != nil {
				return err
			}
			root = path
		}
		if name == "" {
			name = filepath.Base(root)
		}
		return send(envelope(obj{"kind": "workspace-add", "path": root, "name": name}))
	}}
	add.Flags().StringVar(&name, "name", "", "name to use in requests (default directory name)")
	remove := &cobra.Command{Use: "remove NAME", Short: "Forget a workspace name and keep the checkout", Args: cobra.ExactArgs(1), RunE: func(_ *cobra.Command, args []string) error {
		rows, err := namedWorkspaces()
		if err != nil {
			return err
		}
		for _, row := range rows {
			if row.Name == args[0] {
				return send(envelope(obj{"kind": "workspace-remove", "name": row.Name, "version": row.Version}))
			}
		}
		return fail(2, "Unknown workspace name. Check workg workspaces.")
	}}
	cmd.AddCommand(add, remove)
	return cmd
}

func projectState(p client.Project) string {
	switch {
	case p.Stale:
		return "unavailable"
	case p.Paused:
		return "paused"
	case p.Coordinator == "stopped":
		return "idle"
	default:
		return p.Coordinator
	}
}
func filterProjects(in []client.Project, query string) []client.Project {
	query = strings.ToLower(strings.TrimSpace(query))
	out := make([]client.Project, 0, len(in))
	for _, p := range in {
		if strings.Contains(strings.ToLower(p.Name+" "+p.Group+" "+p.Repository), query) {
			out = append(out, p)
		}
	}
	return out
}
func projectList(projects []client.Project, ids bool) string {
	if len(projects) == 0 {
		return "No matching projects."
	}
	groups := map[string][]client.Project{}
	var order []string
	names := map[string]int{}
	width := 0
	for _, p := range projects {
		group := flat(p.Group)
		if group == "" {
			group = "Other"
		}
		if _, ok := groups[group]; !ok {
			order = append(order, group)
		}
		groups[group] = append(groups[group], p)
		names[flat(p.Name)]++
		width = max(width, min(25, ansi.StringWidth(flat(p.Name))))
	}
	lines := []string{}
	for _, g := range order {
		lines = append(lines, fmt.Sprintf("%s · %d", g, len(groups[g])))
		for _, p := range groups[g] {
			name := flat(p.Name)
			state := flat(projectState(p))
			// Trim padding before letting a longer state wrap on a phone.
			column := min(width, 32-ansi.StringWidth(state))
			line := "  " + name + strings.Repeat(" ", max(2, column-ansi.StringWidth(name)+2)) + state
			if ids || names[name] > 1 {
				line += "  " + p.ID
			}
			lines = append(lines, line)
		}
	}
	return strings.Join(lines, "\n")
}

func taskCapacityLines(c *client.TaskCapacity, issues []client.Issue) []string {
	if c == nil {
		return nil
	}
	queued := 0
	for _, i := range issues {
		if i.Task != nil && i.Task.State == "queued" {
			queued++
		}
	}
	lines := []string{fmt.Sprintf("Host tasks · %d/%d running · %d queued", c.Running, c.Maximum, queued)}
	if c.CPU != nil && c.Memory != nil {
		lines = append(lines, fmt.Sprintf("CPU %d%% · memory %d%% · target %d%%", *c.CPU, *c.Memory, c.Budget))
	}
	if len(c.PausedFor) > 0 {
		reason := strings.ReplaceAll(strings.Join(c.PausedFor, " and "), "cpu", "CPU")
		lines = append(lines, fmt.Sprintf("New starts paused · waiting for %s to fall to %d%%", reason, c.Resume))
	}
	return lines
}

// Automatic PR reviews use a separate queue. Neither the project coordinator
// count nor the host task capacity includes them. A card can stay in Reviewing
// after the reviewer exits, so count only its current execution.
func activeProjectReviews(issues []client.Issue) int {
	count := 0
	for _, i := range issues {
		if i.Task != nil || val(i.Current, "role") != "pr-reviewer" {
			continue
		}
		switch val(i.Current, "state") {
		case "queued", "working", "quiet":
			count++
		}
	}
	return count
}

func hostStatus() error {
	s, e := cli.Work(ctx, false)
	if e != nil {
		return e
	}
	mode := "active"
	if slices.Contains(cli.Meta.Capabilities, "observer") {
		mode = "observer"
	}
	if slices.Contains(cli.Meta.Capabilities, "review-session") {
		mode = "PR session"
	}
	running, paused, stale, attention := 0, 0, 0, 0
	needs, ready := 0, 0
	for _, p := range s.Projects {
		if p.Coordinator == "running" || p.Coordinator == "starting" {
			running++
		}
		if p.Paused {
			paused++
		}
		if p.Stale {
			stale++
		}
	}
	items := inboxItems(s.Issues, false)
	reviews := activeProjectReviews(s.Issues)
	for _, i := range items {
		switch group(i) {
		case "Needs you":
			needs++
		case "Ready":
			ready++
		}
		if i.Attention != nil {
			attention++
		}
	}
	rexState := "unavailable"
	if b, _, err := rexBinding(); err == nil {
		rexState = "no Workgraph session"
		if b.Session != "" {
			rexState = "Workgraph session open"
		}
	}
	slack := "no contact since startup"
	if !slices.Contains(cli.Meta.Capabilities, "slack-last-seen") {
		slack = "unknown"
	}
	if at, err := time.Parse(time.RFC3339, cli.Meta.SlackLastSeen); err == nil {
		slack = "last seen " + max(time.Duration(0), time.Since(at).Round(time.Second)).String() + " ago"
	}
	lines := []string{
		"workgraphd · " + mode,
		fmt.Sprintf("%d projects · %d unavailable", len(s.Projects), stale),
		fmt.Sprintf("Project coordinators · %d running · %d paused", running, paused),
		fmt.Sprintf("Project PR reviews · %d queued or running", reviews),
		fmt.Sprintf("Inbox · %d items · %d need you · %d ready", len(items), needs, ready),
		fmt.Sprintf("%d notices", len(s.Notices)), "Rex · " + rexState, "Slack bot · " + slack,
	}
	lines = append(lines, taskCapacityLines(s.Capacity, s.Issues)...)
	lines = append(lines, reactionStatus(cli.Meta.SlackReactions, cli.Meta.SlackLastSeen, time.Now())...)
	if slices.Contains(cli.Meta.Capabilities, "slack-review-links") {
		lines = append(lines, "Slack links · Pi MCP on demand")
	}
	return listResult(obj{
		"hostId": s.HostID, "mode": mode, "projects": len(s.Projects),
		"running": running, "activeReviews": reviews, "paused": paused, "unavailable": stale,
		"items": len(items), "attention": attention, "needsYou": needs, "ready": ready, "notices": len(s.Notices),
		"hostNotices": s.Notices, "taskCapacity": s.Capacity,
		"rex": rexState, "slackLastSeen": cli.Meta.SlackLastSeen, "slackReactions": cli.Meta.SlackReactions, "lines": lines,
	}, strings.Join(lines, "\n"))
}

// Only the standalone listener reports trigger names and outcomes. The full
// bot also reads the Inbox, so a later Slack read can outlive that listener.
func reactionStatus(a obj, lastSeen string, now time.Time) []string {
	if a == nil {
		return nil
	}
	const recent = 150 * time.Second
	at, err := time.Parse(time.RFC3339, val(a, "seenAt"))
	if err != nil || now.Sub(at) >= recent {
		if read, err := time.Parse(time.RFC3339, lastSeen); err == nil && read.After(at) && now.Sub(read) < recent {
			return nil
		}
		return []string{"Standalone listener · no recent contact"}
	}
	lines := []string{"Reactions · " + val(a, "mode") + " · no Slack replies"}
	for _, name := range []string{"review", "work"} {
		if emoji := val(a, name); emoji != "" {
			lines = append(lines, "  :"+emoji+":  "+name)
		}
	}
	if last, ok := a["last"].(obj); ok {
		lines = append(lines, "Last reaction · "+val(last, "action")+" "+val(last, "outcome")+" · "+shortTime(val(last, "at")))
	}
	return lines
}

type discovery struct {
	HostID   string           `json:"hostId"`
	Items    []discoveredItem `json:"items"`
	Warnings []string         `json:"warnings"`
}
type discoveredItem struct {
	Kind      string `json:"kind"`
	ProjectID string `json:"projectId"`
	Project   string `json:"project"`
	Title     string `json:"title"`
	URL       string `json:"url"`
}

func (d *discovery) filter(query string) {
	q := strings.ToLower(strings.TrimSpace(query))
	d.Items = slices.DeleteFunc(d.Items, func(i discoveredItem) bool {
		return !strings.Contains(strings.ToLower(i.Project+" "+i.Title+" "+i.URL), q)
	})
}

func discoverWork(kind, query string) error {
	if !slices.Contains(cli.Meta.Capabilities, "discover") {
		return fail(4, "Discovery requires an active workgraphd with GitHub discovery support.")
	}
	var data discovery
	if e := cli.Get(ctx, "/discover?kind="+kind, &data); e != nil {
		return e
	}
	if data.HostID != cli.Meta.HostID {
		return fail(4, "Workgraph host changed")
	}
	data.filter(query)
	lines := []string{}
	for _, item := range data.Items {
		label := "Review"
		if item.Kind == "assigned" {
			label = "Assigned"
		}
		lines = append(lines, label+" · "+flat(item.Project)+"  "+flat(item.Title), "  "+item.URL)
	}
	if len(lines) == 0 {
		lines = append(lines, "No matches in registered projects.")
	}
	for _, w := range data.Warnings {
		lines = append(lines, "! "+flat(w))
	}
	return listResult(data, strings.Join(lines, "\n"))
}
