package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/charmbracelet/x/ansi"
	"github.com/gjtorikian/workgraph/workg/client"
)

func TestUnarchiveMovesACardBackWithNoText(t *testing.T) {
	var sent atomic.Value
	card := client.Issue{
		Target: client.Target{ProjectID: "tasks", IssueID: "t-1", Version: "v1"},
		Title:  "why does this fail https://github.com/example/demo/pull/7", Status: "closed", State: "done",
		Task:    &client.Task{State: "failed", Mode: "workflow"},
		Actions: []string{"follow-up", "reopen"},
	}
	connectTestHost(t, httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Method + " " + r.URL.Path {
		case "GET /api/v1/meta":
			json.NewEncoder(w).Encode(client.Meta{HostID: "local", APIMajor: 1, Commands: []string{"follow-up", "reopen"}})
		case "GET /api/v1/work":
			json.NewEncoder(w).Encode(client.Snapshot{HostID: "local", Issues: []client.Issue{card}})
		case "POST /api/v1/commands":
			var req obj
			if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
				t.Error(err)
			}
			sent.Store(req)
			json.NewEncoder(w).Encode(obj{"hostId": "local", "commandId": req["commandId"], "state": "applied", "summary": "Task moved back from the archive", "results": []obj{}, "warnings": []string{}})
		default:
			t.Errorf("unexpected request %s %s", r.Method, r.URL)
			http.NotFound(w, r)
		}
	})))
	check := func() {
		t.Helper()
		req, _ := sent.Load().(obj)
		a, _ := req["action"].(obj)
		target, _ := a["target"].(obj)
		if a["kind"] != "reopen" || target["issueId"] != "t-1" || target["version"] != "v1" || len(a) != 2 {
			t.Fatal(req)
		}
	}
	// The archive view shows the key. The key sends the action at once: it
	// opens no text field and asks no question.
	m := &model{section: "inbox", archive: true, s: client.Snapshot{HostID: "local", Issues: []client.Issue{card}}, w: 100, h: 24}
	m.selectFirst()
	if view := ansi.Strip(m.View()); !strings.Contains(view, "u Unarchive") {
		t.Fatal(view)
	}
	cmd := press(m, "u")
	if cmd == nil || !m.busy || m.editing != "" || m.section != "inbox" {
		t.Fatal(m.section, m.editing, m.notice)
	}
	next, _ := m.Update(cmd())
	*m = next.(model)
	check()
	if m.busy || !strings.Contains(m.notice, "moved back from the archive") {
		t.Fatal(m.notice)
	}
	// The action list has the same action.
	m = &model{section: "inbox", archive: true, s: client.Snapshot{HostID: "local", Issues: []client.Issue{card}}, w: 100, h: 24}
	m.selectFirst()
	press(m, "?")
	if !slices.Contains(m.actions, "reopen") || m.menuName("reopen") != "Move back from archive" {
		t.Fatal(m.actions)
	}
	// A card that is not in the archive ignores the key.
	active := card
	active.Status, active.State, active.Actions = "blocked", "escalated", []string{"follow-up", "resume", "close"}
	m = &model{section: "inbox", s: client.Snapshot{HostID: "local", Issues: []client.Issue{active}}, w: 100, h: 24}
	m.selectFirst()
	if cmd := press(m, "u"); cmd != nil || m.busy {
		t.Fatal("sent for an active card")
	}
	// The command does the same.
	saved := opt
	t.Cleanup(func() { opt = saved })
	opt.json = true
	sent = atomic.Value{}
	if err := write("reopen", []string{"tasks/t-1"}); err != nil {
		t.Fatal(err)
	}
	check()
}
