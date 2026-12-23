package main

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"github.com/gjtorikian/workgraph/workg/client"
	"github.com/spf13/cobra"
)

type readCursor struct {
	Through      int64 `json:"through"`
	UsageThrough int64 `json:"usageThrough"`
}

type reportRow struct {
	Title    string `json:"title"`
	Subtitle string `json:"subtitle,omitempty"`
	Ref      string `json:"ref,omitempty"`
}
type report struct {
	Kind   string      `json:"kind"`
	Host   string      `json:"hostId"`
	Rows   []reportRow `json:"rows"`
	Cursor *readCursor `json:"cursor,omitempty"`
	data   any
}

func (r *report) line(title string) { r.Rows = append(r.Rows, reportRow{Title: flat(title)}) }
func (r *report) item(title, subtitle, ref string) {
	r.Rows = append(r.Rows, reportRow{flat(title), flat(subtitle), ref})
}
func (r report) text() string {
	var parts []string
	for _, row := range r.Rows {
		parts = append(parts, row.Title)
		if row.Subtitle != "" {
			parts = append(parts, "  "+row.Subtitle)
		}
	}
	return strings.Join(parts, "\n")
}

type costSummary struct {
	USD              *float64
	Tokens           *int
	Priced, Unpriced int
}
type briefItem struct {
	ProjectID, IssueID, Project, Title, Kind, Summary, At string
	Changes                                               []struct{ Kind, Summary string }
}

func (c briefItem) ref() string   { return c.ProjectID + "/" + c.IssueID }
func (c briefItem) label() string { return c.Project + " / " + c.IssueID + " · " + c.Title }

type briefData struct {
	HostID, AsOf, Since                  string
	Cursor                               readCursor
	Needs, Updates                       []briefItem
	Working, Notices, Stale, Unavailable int
	Cost                                 costSummary
}
type statsData struct {
	Breakdown []usageGroup
	HostID    string
	Totals    struct{ Workflows, Reviewed, FirstPass, Revisions, Planned, VerificationFailures, Asked, Intervened, FollowUps, Clean, NeededFixes int }
	Reviews   struct{ Completed, Failed int }
	Shortcuts struct {
		Evaluated, Flagged, Pending int
		Examples                    []struct {
			ProjectID, IssueID string
			Reasons            []string
		}
	}
	Cost   costSummary
	Merges struct {
		Changes, Priced, Partial int
		MeanUSD                  *float64
	}
	Pairs []struct {
		Implementer, Reviewer          string
		Reviewed, FirstPass, Revisions int
	}
	Unavailable, Stale int
}

func money(n *float64) string {
	if n == nil {
		return "unavailable"
	}
	if *n > 0 && *n < .01 {
		return "under $0.01"
	}
	return fmt.Sprintf("$%.2f", *n)
}
func spendLine(c costSummary) string {
	text := "Recorded cost · " + money(c.USD)
	if c.Tokens != nil {
		text += fmt.Sprintf(" · %d tokens", *c.Tokens)
	}
	if c.Unpriced > 0 {
		text += fmt.Sprintf(" · %d unpriced records", c.Unpriced)
	}
	return text
}
func shortTime(s string) string {
	if t, err := time.Parse(time.RFC3339, s); err == nil {
		return t.Local().Format("Jan 2 15:04")
	}
	return "unknown"
}
func (r *report) warning(stale, unavailable int) {
	if stale+unavailable > 0 {
		r.line(fmt.Sprintf("Incomplete · %d stale projects · %d missing histories", stale, unavailable))
	}
}
func (r *report) brief(b briefData, hours int) {
	since := "Since tracking began"
	if b.Since != "" {
		since = "Since " + shortTime(b.Since)
	}
	if hours > 0 {
		since = fmt.Sprintf("Last %dh", hours)
	} else {
		r.Cursor = &b.Cursor
	}
	r.line(since + fmt.Sprintf(" · %d in progress or queued", b.Working))
	r.warning(b.Stale, b.Unavailable)
	if b.Notices > 0 {
		r.line(fmt.Sprintf("%d host notices · see Inbox", b.Notices))
	}
	bySection := map[string][]briefItem{}
	for _, item := range b.Needs {
		section := attentionGroup(item.Kind)
		bySection[section] = append(bySection[section], item)
	}
	for _, section := range []string{"Needs you", "Ready"} {
		items := bySection[section]
		if len(items) == 0 {
			continue
		}
		r.line(fmt.Sprintf("%s · %d", section, len(items)))
		for _, item := range items {
			r.item(item.label(), item.Summary, item.ref())
		}
	}
	if len(b.Updates) == 0 {
		r.line("No new changes")
	} else {
		r.line(fmt.Sprintf("Changed · %d", len(b.Updates)))
		for _, item := range b.Updates {
			var facts []string
			for _, change := range item.Changes {
				facts = append(facts, change.Summary)
			}
			r.item(item.label(), strings.Join(facts, " · "), item.ref())
		}
	}
	if b.Cost.Priced+b.Cost.Unpriced > 0 || len(b.Updates) > 0 {
		r.line(spendLine(b.Cost))
	}
}
func ratio(n, d int) string {
	if d == 0 {
		return "no observations"
	}
	return fmt.Sprintf("%d/%d", n, d)
}
func (r *report) stats(s statsData) {
	t := s.Totals
	r.line(fmt.Sprintf("Implementation · %d workflows", t.Workflows))
	r.warning(s.Stale, s.Unavailable)
	r.line("First review passed · " + ratio(t.FirstPass, t.Reviewed))
	r.line(fmt.Sprintf("%d revisions · %d failed checks", t.Revisions, t.VerificationFailures))
	r.line("Requested a decision · " + ratio(t.Asked, t.Workflows))
	r.line("You intervened · " + ratio(t.Intervened, t.Workflows))
	r.line(fmt.Sprintf("%d written plans · %d follow-ups", t.Planned, t.FollowUps))
	r.line(fmt.Sprintf("Private PR reviews · %d complete · %d failed", s.Reviews.Completed, s.Reviews.Failed))
	r.line("System One · skipped plans")
	r.item("Needed another look · "+ratio(s.Shortcuts.Flagged, s.Shortcuts.Evaluated), fmt.Sprintf("%d pending. Rework or help is a signal to inspect.", s.Shortcuts.Pending), "")
	for _, e := range s.Shortcuts.Examples {
		r.item(e.IssueID, strings.Join(e.Reasons, ", "), e.ProjectID+"/"+e.IssueID)
	}
	r.line("Implementer → reviewer")
	if len(s.Pairs) == 0 {
		r.line("No recorded pairs yet")
	}
	for _, p := range s.Pairs {
		if p.Reviewed == 0 {
			continue
		}
		r.item(p.Implementer+" → "+p.Reviewer, fmt.Sprintf("%s first pass · %.2f revisions per workflow", ratio(p.FirstPass, p.Reviewed), float64(p.Revisions)/float64(p.Reviewed)), "")
	}
	r.line(fmt.Sprintf("After delivery · %d clean · %d needed fixes", t.Clean, t.NeededFixes))
	r.item("Cost per merged change · "+money(s.Merges.MeanUSD), fmt.Sprintf("%d of %d changes priced · %d partial", s.Merges.Priced, s.Merges.Changes, s.Merges.Partial), "")
	r.line(spendLine(s.Cost))
	r.usageGroups(s.Breakdown)
	r.line("Pi estimates only. Use workg usage for individual calls.")
}

// The terminal gives each check, review decision and merge blocker its own
// line. Plain-text reports still use the same facts in a single summary.
type pullInfo struct {
	state, status, activity []string
}

func prFacts(pr *client.PR) string {
	f := pullDetails(pr)
	return strings.Join(append(append(f.state, f.status...), f.activity...), " · ")
}

func pullDetails(pr *client.PR) (f pullInfo) {
	if pr == nil {
		return f
	}
	if pr.State == "UNKNOWN" && pr.CheckedAt == "" {
		f.state = []string{"GitHub status pending"}
		return f
	}
	f.state = []string{strings.ToLower(pr.State)}
	if pr.State == "OPEN" && pr.Draft {
		f.state = append(f.state, "draft")
	}
	if pr.Changed && pr.State == "OPEN" {
		f.status = append(f.status, "new commits · review again")
	}
	if pr.Checks == "failing" && pr.ChecksFailed == 1 {
		f.status = append(f.status, "1 check failing")
	} else if pr.Checks == "failing" && pr.ChecksFailed > 1 {
		f.status = append(f.status, fmt.Sprintf("%d checks failing", pr.ChecksFailed))
	} else if pr.Checks != "" {
		f.status = append(f.status, "checks "+pr.Checks)
	}
	// GitHub may still report REVIEW_REQUIRED after the PR has merged.
	if pr.State == "OPEN" {
		if pr.ReviewDecision != "" {
			f.status = append(f.status, strings.ToLower(strings.ReplaceAll(pr.ReviewDecision, "_", " ")))
		}
		switch pr.MergeState {
		case "DIRTY":
			f.status = append(f.status, "conflicts")
		case "BEHIND":
			f.status = append(f.status, "behind base")
		case "BLOCKED":
			f.status = append(f.status, "merge blocked")
		}
	}
	addCount := func(n int, noun string) {
		if n > 0 {
			if n != 1 {
				noun += "s"
			}
			f.activity = append(f.activity, fmt.Sprintf("%d %s", n, noun))
		}
	}
	addCount(pr.Comments, "comment")
	addCount(pr.Reviews, "review")
	if pr.CheckedAt != "" {
		f.activity = append(f.activity, "checked "+shortTime(pr.CheckedAt))
	} else {
		f.activity = append(f.activity, "awaiting GitHub")
	}
	return f
}
func (r *report) pulls(s client.Snapshot, all bool) {
	var issues []client.Issue
	for _, i := range s.Issues {
		if i.PR != nil && (all || i.PR.State != "MERGED" && (i.State != "done" || i.Attention != nil)) {
			issues = append(issues, i)
		}
	}
	if issues == nil {
		issues = []client.Issue{}
	}
	r.data = obj{"hostId": s.HostID, "asOf": s.AsOf, "issues": issues}
	r.line(fmt.Sprintf("Linked PRs · %d", len(issues)))
	for _, i := range issues {
		r.item(prLabel(i.PR)+" · "+i.Target.IssueID, prFacts(i.PR), i.Target.Ref())
	}
	if !all && len(issues) == 0 {
		r.line("No active linked PRs. Use --all for history.")
	}
}

func readReport(kind string, hours int, refresh, all bool) (report, error) {
	r := report{Kind: kind, Host: cli.Meta.HostID}
	if kind == "usage" {
		return readUsage(nil)
	}
	if kind == "prs" {
		var s client.Snapshot
		var err error
		if refresh {
			err = cli.Post(ctx, "/pull-requests/refresh", obj{"hostId": r.Host}, &s)
		} else {
			s, err = cli.Work(ctx, true)
		}
		if err != nil {
			return r, err
		}
		if s.HostID != r.Host {
			return r, fail(5, "Workgraph host changed")
		}
		r.pulls(s, all)
		return r, nil
	}
	if kind != "brief" && kind != "stats" {
		return r, fail(2, "Unknown report")
	}
	path := "/" + kind
	if hours > 0 {
		path += fmt.Sprintf("?hours=%d", hours)
	}
	var raw json.RawMessage
	if e := cli.Get(ctx, path, &raw); e != nil {
		return r, e
	}
	r.data = raw
	if kind == "brief" {
		var b briefData
		if json.Unmarshal(raw, &b) != nil || b.HostID != r.Host || b.AsOf == "" {
			return r, fail(5, "Invalid brief or changed host")
		}
		r.brief(b, hours)
	} else {
		var s statsData
		if json.Unmarshal(raw, &s) != nil || s.HostID != r.Host {
			return r, fail(5, "Invalid quality report or changed host")
		}
		r.stats(s)
	}
	return r, nil
}
func markRead(host string, cursor *readCursor) error {
	if host != cli.Meta.HostID || cursor == nil {
		return fail(4, "Refresh this brief first")
	}
	var received struct {
		HostID string
		Marked bool
	}
	if e := cli.Post(ctx, "/brief/read", obj{"hostId": host, "cursor": cursor}, &received); e != nil {
		return e
	}
	if received.HostID != host || !received.Marked {
		return fail(5, "Could not confirm read position")
	}
	return nil
}
func registerReports(root *cobra.Command) {
	var since time.Duration
	var peek, mark, refresh bool
	brief := &cobra.Command{Use: "brief", Short: "Catch up since the last brief on this host", Args: cobra.NoArgs, RunE: func(c *cobra.Command, _ []string) error {
		if c.Flags().Changed("since") && (since < time.Hour || since > 720*time.Hour || since%time.Hour != 0) {
			return fail(2, "Use a whole number of hours from 1h to 720h")
		}
		if mark && (peek || since != 0) {
			return fail(2, "Cannot mark a time range or preview read")
		}
		r, err := readReport("brief", int(since/time.Hour), false, false)
		if err != nil {
			return err
		}
		complete, err := displayList(r.data, r.text())
		if err == nil && complete && r.Cursor != nil && (mark || tty() && !opt.json && !peek) {
			return markRead(r.Host, r.Cursor)
		}
		return err
	}}
	brief.Flags().DurationVar(&since, "since", 0, "look back for a duration such as 24h without marking read")
	brief.Flags().BoolVar(&peek, "peek", false, "leave changes unread")
	brief.Flags().BoolVar(&mark, "mark-read", false, "mark read even with JSON or piped output")
	prs := &cobra.Command{Use: "prs", Short: "See linked PR checks, reviews and new commits", Args: cobra.NoArgs, RunE: func(_ *cobra.Command, _ []string) error {
		r, e := readReport("prs", 0, refresh, opt.all)
		if e != nil {
			return e
		}
		return listResult(r.data, r.text())
	}}
	prs.Flags().BoolVar(&refresh, "refresh", false, "check linked PRs now and show the last successful observations")
	root.AddCommand(brief, prs, usageCommand(), &cobra.Command{Use: "stats", Short: "See workflow quality, model pairs and recorded cost", Args: cobra.NoArgs, RunE: func(_ *cobra.Command, _ []string) error {
		r, e := readReport("stats", 0, false, false)
		if e != nil {
			return e
		}
		return listResult(r.data, r.text())
	}})
}
func rexReports(r *cobra.Command) {
	r.AddCommand(&cobra.Command{Use: "report KIND", Hidden: true, Args: cobra.ExactArgs(1), RunE: func(_ *cobra.Command, a []string) error {
		data, e := readReport(a[0], 0, false, false)
		if e != nil {
			return e
		}
		return emit(data)
	}}, &cobra.Command{Use: "read-brief", Hidden: true, Args: cobra.NoArgs, RunE: func(_ *cobra.Command, _ []string) error {
		var q struct {
			HostID string
			Cursor *readCursor
		}
		decoder := json.NewDecoder(io.LimitReader(os.Stdin, 4096))
		decoder.DisallowUnknownFields()
		if decoder.Decode(&q) != nil {
			return fail(2, "Invalid brief")
		}
		if e := markRead(q.HostID, q.Cursor); e != nil {
			return e
		}
		return emit(obj{"hostId": q.HostID, "marked": true})
	}})
}
