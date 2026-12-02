package helpers

import (
	"testing"

	"github.com/vaibhavkaul/lasagna/internal/api"
)

// A helper's status puts its CLI first: brigade calls a helper free even
// when its CLI is missing or logged out.
func TestWithStatus(t *testing.T) {
	yes, no := true, false
	tools := []api.HelperTool{
		{Name: Brigade, Installed: true},
		{Name: Codex, Installed: true, LoggedIn: &no},
		{Name: Agy},
	}
	roster := []api.HelperAgent{
		{Name: "opus", Harness: "claude", Free: true, State: "free"},
		{Name: "sol", Harness: "codex", Free: true, State: "free"},
		{Name: "neon", Harness: "agy", Free: true, State: "free"},
		{Name: "sonnet", Harness: "claude", Free: false, State: "full"},
		{Name: "haiku", Harness: "claude", Free: false, State: "limited until 15:00"},
		{Name: "fable", Harness: "claude", Free: true, State: "free", Running: 2},
	}
	got := map[string]string{}
	for _, a := range WithStatus(roster, tools) {
		got[a.Name] = a.Status + "|" + a.Detail
	}
	want := map[string]string{
		"opus": "ready|", "sol": "not_signed_in|", "neon": "not_installed|",
		"sonnet": "busy|", "haiku": "limited|limited until 15:00", "fable": "ready|2 running",
	}
	for k, w := range want {
		if got[k] != w {
			t.Errorf("%s: got %q, want %q", k, got[k], w)
		}
	}
	tools[1].LoggedIn = &yes
	if s := WithStatus(roster[1:2], tools)[0].Status; s != "ready" {
		t.Errorf("signed-in codex: %s", s)
	}
}

func TestOlderThan(t *testing.T) {
	for _, c := range []struct {
		a    string
		want bool
	}{{"0.15.0", true}, {"0.18.0", false}, {"0.18.1", false}, {"1.0.0", false}, {"v0.17.9", true}, {"garbled", false}} {
		if got := OlderThan(c.a, MinBrigade); got != c.want {
			t.Errorf("OlderThan(%q) = %v", c.a, got)
		}
	}
}
