package client

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"
)

func TestWorkTimeoutBeforeAndAfterResponseHeaders(t *testing.T) {
	for _, status := range []int{0, 200, 503} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if status != 0 {
				w.WriteHeader(status)
				w.(http.Flusher).Flush()
			}
			<-r.Context().Done()
		}))
		c := Client{Profile: Profile{Endpoint: srv.URL}, http: srv.Client()}
		ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
		_, err := c.Work(ctx, false)
		cancel()
		srv.Close()
		var failure *Failure
		if !errors.Is(err, context.DeadlineExceeded) || !errors.As(err, &failure) || failure.Exit != 5 || failure.Problem["code"] != "unavailable" {
			t.Fatalf("status %d lost timeout: %v", status, err)
		}
		_, err = c.Work(context.Background(), false)
		if err == nil || errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("connection refused: %v", err)
		}
	}
}

func TestCommandTimeoutStillRequiresReceipt(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body Object
		_ = json.NewDecoder(r.Body).Decode(&body)
		<-r.Context().Done()
	}))
	defer srv.Close()
	c := Client{Profile: Profile{Endpoint: srv.URL}, Meta: Meta{HostID: "h", Commands: []string{"answer"}}, http: srv.Client()}
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	id := UUID()
	_, err := c.Send(ctx, Object{"hostId": "h", "commandId": id, "action": Object{"kind": "answer"}})
	var failure *Failure
	if !errors.As(err, &failure) || failure.Exit != 6 || failure.Problem["code"] != "uncertain" {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(State(), "pending", id)); err != nil {
		t.Fatal(err)
	}
}

func TestPendingReplyWaitsForAnswerWithoutResubmitting(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	id := UUID()
	var sent atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Method + " " + r.URL.Path {
		case "POST /commands":
			sent.Add(1)
			w.WriteHeader(http.StatusAccepted)
			json.NewEncoder(w).Encode(Object{"hostId": "h", "commandId": id, "state": "pending"})
		case "GET /commands/" + id:
			json.NewEncoder(w).Encode(Object{"hostId": "h", "commandId": id, "state": "applied", "summary": "The original answer"})
		default:
			t.Error("Unexpected request", r.URL.Path)
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	c := Client{Profile: Profile{Endpoint: srv.URL}, Meta: Meta{HostID: "h", Commands: []string{"follow-up"}}, http: srv.Client()}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	result, err := c.Send(ctx, Object{"hostId": "h", "commandId": id, "action": Object{"kind": "follow-up", "replyOnly": true}})
	if err != nil || result["summary"] != "The original answer" || sent.Load() != 1 {
		t.Fatalf("reply %v, error %v, submissions %d", result, err, sent.Load())
	}
	if _, err := os.Stat(filepath.Join(State(), "pending", id)); !os.IsNotExist(err) {
		t.Fatal("Pending marker left after reply")
	}
}

func TestArchiveLabelUsesIssueOutcome(t *testing.T) {
	phase := "escalated"
	for _, state := range []string{"", "unknown", "finished", "failed", "working"} {
		i := Issue{State: "done", Phase: &phase, PR: &PR{State: "MERGED"}}
		if state != "" {
			i.Current = Object{"state": state}
		}
		if got := i.Label(); got != "merged" {
			t.Fatalf("archived merge with attempt %q was labeled %q", state, got)
		}
		i.PR = nil
		if got := i.Label(); got != "done" {
			t.Fatalf("archived result with attempt %q was labeled %q", state, got)
		}
	}
	i := Issue{State: "working", PR: &PR{State: "MERGED"}, Current: Object{"state": "working"}}
	if got := i.Label(); got != "working" {
		t.Fatal("active follow-up hidden", got)
	}
	i.State, i.Attention = "done", &Attention{Kind: "decision"}
	if got := i.Label(); got != "decision" {
		t.Fatal("pending decision hidden", got)
	}
	i.Unconfirmed = true
	if got := i.Label(); got != "halt unconfirmed" {
		t.Fatal("unconfirmed stop hidden", got)
	}
}

func TestBindingAndRecovery(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("XDG_STATE_HOME", dir)
	id := UUID()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer test" {
			t.Error("token")
		}
		if r.URL.Path == "/api/v1/meta" {
			json.NewEncoder(w).Encode(Meta{HostID: "h", APIMajor: 1, Commands: []string{"answer"}})
			return
		}
		if r.Method != "POST" {
			t.Error("method")
		}
		if data, err := os.ReadFile(filepath.Join(State(), "pending", id)); err != nil || string(data) != "h" {
			t.Error("pending ID missing")
		}
		w.WriteHeader(409)
		json.NewEncoder(w).Encode(Object{"code": "stale_target", "message": "refresh", "receipt": Object{"state": "partial"}})
	}))
	defer srv.Close()
	file := filepath.Join(dir, "profile")
	token := filepath.Join(dir, "token")
	Private(token, []byte("test"))
	ctx := context.Background()
	connect := func(h string) (*Client, error) {
		b, _ := json.Marshal(Profile{HostID: h, Endpoint: srv.URL + "/api/v1", TokenPath: token})
		Private(file, b)
		return Connect(ctx, file)
	}
	if _, e := connect("wrong"); e == nil {
		t.Fatal("host mismatch")
	}
	c, e := connect("h")
	if e != nil {
		t.Fatal(e)
	}
	_, e = c.Send(ctx, Object{"commandId": id, "hostId": "h", "action": Object{"kind": "answer"}})
	if f, ok := e.(*Failure); !ok || f.Exit != 6 {
		t.Fatal(e)
	}
	os.Chmod(token, 0644)
	if _, e = connect("h"); e == nil {
		t.Fatal("unsafe token")
	}
}
