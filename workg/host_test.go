package main

import (
	"fmt"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
	"github.com/gjtorikian/workgraph/workg/client"
)

func TestActiveProjectReviews(t *testing.T) {
	review := func(state string) client.Issue {
		return client.Issue{State: "reviewing", Current: client.Object{"role": "pr-reviewer", "state": state}}
	}
	task := review("working")
	task.Task = &client.Task{State: "working"}
	issues := []client.Issue{
		review("working"), review("queued"), review("quiet"), review("succeeded"), review("failed"), task,
		{State: "reviewing"}, {Current: client.Object{"role": "reviewer", "state": "working"}},
	}
	if got := activeProjectReviews(issues); got != 3 {
		t.Fatalf("got %d active project reviews, want 3", got)
	}
}

func TestPhoneProjects(t *testing.T) {
	var projects []client.Project
	for i := range 30 {
		projects = append(projects, client.Project{ID: fmt.Sprintf("long-internal-id-%048d", i), Group: fmt.Sprintf("Group %d", i%4), Name: fmt.Sprintf("client-library-%02d", i), Coordinator: "stopped", Repository: fmt.Sprintf("example/repo-%02d", i)})
	}
	projects[0].Name = "terraform-provider-sample"
	projects[1].Paused = true
	projects[2].Stale = true
	projects[3].Name = "å日\x1b[2J\nname"
	text := projectList(projects, false)
	if strings.Contains(text, "long-internal") || strings.Contains(text, "\x1b") || strings.Count(text, "\n") != 33 || strings.Count(text, "idle") != 28 || !strings.Contains(text, "unavailable") || !strings.Contains(text, "paused") {
		t.Fatal(text)
	}
	if !strings.Contains(projectList(projects, true), projects[1].ID) {
		t.Fatal("Missing full ID")
	}
	if len(filterProjects(projects, "GROUP 0")) != 8 || len(filterProjects(projects, "Repo-23")) != 1 || len(filterProjects(projects, "client-library-29")) != 1 {
		t.Fatal("Project filter")
	}
	for _, width := range []int{49, 37} {
		for _, line := range strings.Split(text, "\n") {
			if ansi.StringWidth(line) >= width {
				t.Fatal("Wrapped project", line)
			}
		}
		p := pager{text: text}
		p.resize(width, 16)
		for _, start := range []int{0, 15, 30} {
			if p.offset != start || len(strings.Split(p.View(), "\n")) != 16 {
				t.Fatal(p.offset, p.View())
			}
			for _, line := range strings.Split(p.View(), "\n") {
				if ansi.StringWidth(line) >= width {
					t.Fatal("Pager overflow", line)
				}
			}
			if start < 30 {
				m, _ := p.Update(tea.KeyMsg{Type: tea.KeyEnter})
				p = m.(pager)
			}
		}
		if _, quit := p.Update(tea.KeyMsg{Type: tea.KeyEnter}); quit == nil {
			t.Fatal("Return on last page must close")
		}
		m, _ := p.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'b'}})
		if m.(pager).offset != 15 {
			t.Fatal("Back skipped a page")
		}
		m, _ = p.Update(tea.WindowSizeMsg{Width: 49, Height: 42})
		if m.(pager).offset != 0 || !strings.Contains(m.View(), "Group 0") {
			t.Fatal("Lost top on resize")
		}
	}
}
func TestStandaloneReactionStatus(t *testing.T) {
	at := time.Date(2026, 12, 15, 14, 12, 0, 0, time.UTC)
	seen := at.Format(time.RFC3339)
	a := obj{"seenAt": seen, "mode": "live", "review": "custom", "last": obj{"action": "review", "outcome": "accepted", "at": seen}}
	lines := reactionStatus(a, seen, at.Add(time.Minute))
	if len(lines) != 3 || !strings.Contains(lines[0], "live") || !strings.Contains(lines[1], ":custom:") || !strings.Contains(lines[2], "review accepted") {
		t.Fatal(lines)
	}
	now := at.Add(150 * time.Second)
	if lines := reactionStatus(a, seen, now); len(lines) != 1 || !strings.Contains(lines[0], "Standalone listener") {
		t.Fatal(lines)
	}
	// A fresh Slack read does not prove which triggers the current bot has.
	for _, status := range []obj{nil, a} {
		if lines := reactionStatus(status, now.Format(time.RFC3339), now); len(lines) != 0 {
			t.Fatal(lines)
		}
	}
}

func TestGuideOffline(t *testing.T) {
	for _, cmd := range []string{"projects add", "projects remove", "workspaces add", "workspaces remove", "discover --reviews", "discover --assigned", "status", "guide setup", "inbox --all"} {
		if !strings.Contains(dailyGuide, "workg "+cmd) {
			t.Fatal("Missing daily command", cmd)
		}
	}
	saved := opt
	t.Cleanup(func() { opt = saved })
	t.Setenv("WORKG_PROFILE", t.TempDir()+"/missing")
	root := rootCommand()
	guide, args, err := root.Find([]string{"guide", "setup"})
	if err != nil || guide.Name() != "guide" || guide.ValidateArgs(args) != nil {
		t.Fatal("missing setup guide", err, args)
	}
	if err := root.PersistentPreRunE(guide, args); err != nil {
		t.Fatal("guide should be available without a profile", err)
	}
	if guide.ValidateArgs(nil) != nil || guide.ValidateArgs([]string{"typo"}) == nil || guide.ValidateArgs([]string{"setup", "setup"}) == nil {
		t.Fatal("expected either the daily guide or a single setup argument")
	}
	for _, step := range []string{"Connect another device", "After a restart", "Fresh Mac host", "workgraphd config export", "--active --port 4517", "workg rex open", "Replacing a host"} {
		if !strings.Contains(setupGuide, step) {
			t.Fatal("missing setup step", step)
		}
	}
}

func TestDiscoveryFilter(t *testing.T) {
	for _, query := range []string{"demo", "Missing", "/pull/21"} {
		d := discovery{Items: []discoveredItem{
			{Project: "Demo", Title: "Fix missing test", URL: "https://github.com/example/lib/pull/21"},
			{Project: "Other", Title: "Update docs", URL: "https://github.com/example/other/pull/8"},
		}, Warnings: []string{"incomplete"}}
		d.filter(query)
		if len(d.Items) != 1 || d.Items[0].Project != "Demo" || len(d.Warnings) != 1 {
			t.Fatal(query, d)
		}
	}
}
