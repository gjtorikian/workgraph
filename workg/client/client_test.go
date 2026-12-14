package client

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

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
