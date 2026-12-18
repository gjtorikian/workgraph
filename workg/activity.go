package main

import (
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"github.com/charmbracelet/x/ansi"
	"github.com/gjtorikian/workgraph/workg/client"
	"os"
	"path/filepath"
	"strings"
	"syscall"
)

func digest(s string) string { return fmt.Sprintf("%x", sha256.Sum256([]byte(s))) }
func activityLock(host string) (*os.File, error) {
	if e := os.MkdirAll(client.State(), 0700); e != nil {
		return nil, e
	}
	f, e := os.OpenFile(filepath.Join(client.State(), "activity-"+digest(host)), os.O_CREATE|os.O_RDWR, 0600)
	if e != nil {
		return nil, e
	}
	if e = syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); e != nil {
		f.Close()
		return nil, e
	}
	return f, nil
}
func osc(s string) string { return "\x1b]7501;" + s + "\x1b\\" }
func field(s string) string {
	return base64.StdEncoding.EncodeToString([]byte(ansi.Truncate(flat(s), 45, "…")))
}

type records map[string]string

func badges(s client.Snapshot, offline bool) records {
	out := records{}
	type entry struct{ key, title, label, state string }
	var priority, regular []entry
	if offline {
		priority = append(priority, entry{"offline", "Workgraph", "Waiting for refresh · stale snapshot", "error"})
	}
	for _, i := range inboxItems(s.Issues, false) {
		label, state, key := i.Label(), "", i.Target.Ref()
		if i.Attention != nil {
			key += "/" + i.Attention.ID
		} else {
			key += "/" + val(i.Current, "traceId")
		}
		switch label {
		case "decision":
			state = "blocked:kind=question"
		case "plan":
			state = "blocked:kind=permission"
		case "review-ready", "delivered", "verified":
			state = "done"
		case "review-failed", "interrupted", "escalated", "halt unconfirmed", "failed":
			state = "error"
		case "planning", "implementing", "reviewing", "revising", "verifying":
			if i.Status == "in_progress" || i.Current["state"] == "working" {
				state = "working"
			}
		case "working":
			if i.Current["state"] == "working" || i.Task != nil && i.Task.State == "working" {
				state = "working"
			}
		}
		if state == "" {
			continue
		}
		x := entry{key, i.Target.IssueID, label, state}
		if state == "working" || state == "done" {
			regular = append(regular, x)
		} else {
			priority = append(priority, x)
		}
	}
	for _, n := range s.Notices {
		state := "error"
		if n["kind"] == "coordinator-input" {
			state = "blocked:kind=question"
		}
		priority = append(priority, entry{val(n, "noticeId"), s.Name(val(n, "projectId")), val(n, "kind"), state})
	}
	all := append(priority, regular...)
	if len(all) > 63 {
		all = append(all[:63], entry{"more", "Workgraph", fmt.Sprintf("%d more in inbox", len(all)-63), "blocked"})
	}
	for _, x := range all {
		if s.Demo {
			x.title = "Demo · " + x.title
		}
		id := "workg/" + digest(s.HostID + "\x00" + x.key)[:24]
		out[id] = osc("state=" + x.state + ":id=" + id + ":app=workg:title=" + field(x.title) + ":msg=" + field(x.label))
	}
	return out
}
func changes(prev, next records) string {
	var b strings.Builder
	for k := range prev {
		if next[k] == "" {
			b.WriteString(osc("state=clear:id=" + k))
		}
	}
	for k, v := range next {
		if prev[k] != v {
			b.WriteString(v)
		}
	}
	return b.String()
}
