package main

import (
	"encoding/json"
	"github.com/gjtorikian/workgraph/workg/client"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

func TestUsageReport(t *testing.T) {
	connectTestHost(t, httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v1/meta":
			json.NewEncoder(w).Encode(client.Meta{HostID: "local", APIMajor: 1, Capabilities: []string{"usage", "brief"}})
		case "/api/v1/usage":
			if r.URL.Query().Get("model") != "vendor/a+b" {
				t.Error("incorrect model filter", r.URL)
			}
			w.Write([]byte(`{"hostId":"local","asOf":"2026-12-01T00:00:00Z","summary":{"calls":1,"aggregates":1,"unpriced":1,"tokens":42,"usd":0.00033},"breakdown":[{"stage":"planner","model":"vendor/a+b","usd":0.00033,"aggregates":1}],"entries":[{"kind":"call","at":"2026-12-01T00:00:00Z","model":"a+b","provider":"vendor","stage":"reviewer","projectId":"tasks","issueId":"t-1","input":4,"cacheRead":30,"tokens":34,"usd":null},{"kind":"aggregate","stage":"planner","projectId":"tasks","issueId":"t-1","usd":0.00033,"model":"vendor/a+b"}],"nextBefore":12}`))
		default:
			t.Error(r.URL)
		}
	})))
	r, err := readUsage(url.Values{"model": {"vendor/a+b"}})
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"$0.000330", "1 unpriced", "reviewer · vendor/a+b", "tasks/t-1", "4 in", "30 cache read", "run total", "--before 12"} {
		if !strings.Contains(r.text(), want) {
			t.Errorf("missing %q in %s", want, r.text())
		}
	}
	if r.Rows[len(r.Rows)-2].Ref != "tasks/t-1" {
		t.Fatal("Missing task link")
	}
}
