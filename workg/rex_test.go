package main

import (
	"encoding/json"
	"path/filepath"
	"testing"

	"github.com/gjtorikian/workgraph/workg/client"
)

func TestRehearsalProfile(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	profile := filepath.Join(t.TempDir(), "profile.json")
	b := binding{Session: "session:temporary", Blocks: map[string]string{"inbox": "block:one"}}
	save := func(name string) {
		t.Helper()
		data, err := json.Marshal(b)
		if err != nil {
			t.Fatal(err)
		}
		if err = client.Private(filepath.Join(client.State(), "rex-"+name+".json"), data); err != nil {
			t.Fatal(err)
		}
	}
	reject := func(session string) {
		t.Helper()
		if _, err := rehearsalProfile(session); err == nil {
			t.Fatalf("accepted unbound or ambiguous rehearsal %q", session)
		}
	}
	save("host")
	reject(b.Session)
	b.RehearsalProfile = "relative"
	save("host")
	reject(b.Session)
	b.RehearsalProfile = profile
	save("host")
	reject("")
	reject("session:permanent")
	if got, err := rehearsalProfile(b.Session); err != nil || got != profile {
		t.Fatal(got, err)
	}
	save("duplicate")
	reject(b.Session)
}
