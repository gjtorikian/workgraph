package main

import (
	"encoding/json"
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/spf13/cobra"
)

type usageGroup struct {
	costSummary
	Stage, Provider, Model string
	Calls, Aggregates      int
}

type usageEntry struct {
	Seq                                                                    int64
	At, CalledAt, Stage, Provider, Model, Kind, Status, ProjectID, IssueID string
	Tokens, Input, Output, CacheRead, CacheWrite                           *int
	USD                                                                    *float64
}
type usageData struct {
	HostID, AsOf string
	Summary      usageGroup
	Breakdown    []usageGroup
	Entries      []usageEntry
	NextBefore   int64
}

func modelLabel(provider, name string) string {
	if name == "" {
		return "unknown model"
	}
	if provider != "" && !strings.HasPrefix(name, provider+"/") {
		return provider + "/" + name
	}
	return name
}

func usagePrice(n *float64) string {
	if n == nil {
		return "unpriced"
	}
	if *n > 0 && *n < .000001 {
		return "under $0.000001"
	}
	return "$" + strconv.FormatFloat(*n, 'f', 6, 64)
}

func counted(n int, noun string) string {
	if n != 1 {
		noun += "s"
	}
	return fmt.Sprintf("%d %s", n, noun)
}
func (g usageGroup) coverage() string {
	var parts []string
	if g.Calls != 0 || g.Aggregates == 0 {
		parts = append(parts, counted(g.Calls, "call"))
	}
	if g.Aggregates > 0 {
		parts = append(parts, counted(g.Aggregates, "run total"))
	}
	if g.Tokens != nil {
		parts = append(parts, counted(*g.Tokens, "token"))
	}
	if g.Unpriced > 0 {
		parts = append(parts, fmt.Sprintf("%d unpriced", g.Unpriced))
	}
	return strings.Join(parts, " · ")
}

func (r *report) usageGroups(groups []usageGroup) {
	if len(groups) == 0 {
		return
	}
	r.line("Recorded spend by stage and model")
	for _, g := range groups {
		r.item(usagePrice(g.USD)+" · "+g.Stage+" · "+modelLabel(g.Provider, g.Model), g.coverage(), "")
	}
}

func (r *report) usage(u usageData) {
	r.item("Recorded spend · "+usagePrice(u.Summary.USD), u.Summary.coverage(), "")
	if len(u.Entries) == 0 {
		r.line("No model usage recorded for this selection.")
		return
	}
	r.line("Pi estimates in USD · unpriced calls excluded from cost")
	r.usageGroups(u.Breakdown)
	r.line("Recent model activity · newest recorded first")
	for _, e := range u.Entries {
		at := e.CalledAt
		if at == "" {
			at = e.At
		}
		if t, err := time.Parse(time.RFC3339, at); err == nil {
			at = t.Local().Format("Jan 02 15:04:05")
		}
		where, ref := e.ProjectID, ""
		if e.IssueID != "" {
			ref = e.ProjectID + "/" + e.IssueID
			where = ref
		}
		detail := []string{where}
		if e.Kind == "aggregate" {
			detail = append(detail, "run total")
		} else if e.Status != "" {
			detail = append(detail, e.Status)
		}
		if e.Tokens != nil {
			detail = append(detail, counted(*e.Tokens, "token"))
		}
		for _, part := range []struct {
			label string
			n     *int
		}{{"in", e.Input}, {"out", e.Output}, {"cache read", e.CacheRead}, {"cache write", e.CacheWrite}} {
			if part.n != nil && *part.n > 0 {
				detail = append(detail, fmt.Sprintf("%d %s", *part.n, part.label))
			}
		}
		r.item(strings.Join([]string{at, usagePrice(e.USD), e.Stage, modelLabel(e.Provider, e.Model)}, " · "), strings.Join(detail, " · "), ref)
	}
	if u.NextBefore > 0 {
		r.line(fmt.Sprintf("For older entries add --before %d to workg usage.", u.NextBefore))
	}
}

func readUsage(q url.Values) (report, error) {
	r := report{Host: cli.Meta.HostID, Kind: "usage"}
	var raw json.RawMessage
	if err := cli.Get(ctx, "/usage?"+q.Encode(), &raw); err != nil {
		return r, err
	}
	var result usageData
	if json.Unmarshal(raw, &result) != nil || result.HostID != r.Host || result.AsOf == "" {
		return r, fail(5, "Invalid usage report or changed host")
	}
	r.data = raw
	r.usage(result)
	return r, nil
}

func usageCommand() *cobra.Command {
	var stage, model, run, project string
	var limit int
	var before int64
	var since time.Duration
	cmd := &cobra.Command{Use: "usage [PROJECT/ISSUE]", Short: "See model calls, tokens and estimated spend by stage", Args: cobra.MaximumNArgs(1), RunE: func(cmd *cobra.Command, args []string) error {
		q := url.Values{}
		if len(args) > 0 {
			p, i, ok := strings.Cut(args[0], "/")
			if !ok || p == "" || i == "" || strings.Contains(i, "/") || project != "" && project != p {
				return fail(2, "Choose one PROJECT/ISSUE reference.")
			}
			project = p
			q.Set("issueId", i)
		}
		for k, v := range map[string]string{"projectId": project, "runId": run, "stage": stage, "model": model} {
			if v != "" {
				q.Set(k, v)
			}
		}
		if before < 0 || limit < 1 || limit > 500 {
			return fail(2, "Use a limit of 1 to 500 and a positive cursor.")
		}
		if since < 0 || since%time.Hour != 0 || since > 87600*time.Hour {
			return fail(2, "Use whole hours for --since, such as 24h.")
		}
		if since > 0 {
			q.Set("hours", strconv.Itoa(int(since/time.Hour)))
		}
		if before > 0 {
			q.Set("before", strconv.FormatInt(before, 10))
		}
		q.Set("limit", strconv.Itoa(limit))
		r, err := readUsage(q)
		if err != nil {
			return err
		}
		return listResult(r.data, r.text())
	}}
	f := cmd.Flags()
	f.StringVar(&project, "project", "", "filter by project ID")
	f.StringVar(&stage, "stage", "", "filter by stage, such as planner or reviewer")
	f.StringVar(&model, "model", "", "filter by recorded model ID")
	f.StringVar(&run, "run", "", "filter by workflow run ID")
	f.DurationVar(&since, "since", 0, "look back a whole number of hours, such as 24h")
	f.IntVar(&limit, "limit", 30, "number of entries to show (1 to 500)")
	f.Int64Var(&before, "before", 0, "show entries before this sequence number")
	return cmd
}
