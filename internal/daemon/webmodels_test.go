package daemon_test

import (
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/vaibhavkaul/lasagna/internal/daemon"
)

func TestWebClaudeModels(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	c, _, _ := startServer(t)

	get := func() daemon.ClaudeModels {
		t.Helper()
		resp := req(t, c, "GET", "/web/claude-models", "", true, nil)
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("GET /web/claude-models: %d", resp.StatusCode)
		}
		var m daemon.ClaudeModels
		if err := json.NewDecoder(resp.Body).Decode(&m); err != nil {
			t.Fatal(err)
		}
		return m
	}
	// No settings: no models, and an empty list rather than null.
	if m := get(); m.Model != "" || m.Available == nil || len(m.Available) != 0 {
		t.Fatalf("without settings: %+v", m)
	}
	dir := filepath.Join(home, ".claude")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	settings := `{"model": "claude-opus-5-5", "availableModels": ["sonnet", "", 7, "claude-haiku-4-5"], "theme": "dark"}`
	if err := os.WriteFile(filepath.Join(dir, "settings.json"), []byte(settings), 0o600); err != nil {
		t.Fatal(err)
	}
	m := get()
	if m.Model != "claude-opus-5-5" || strings.Join(m.Available, ",") != "sonnet,claude-haiku-4-5" {
		t.Fatalf("with settings: %+v", m)
	}
	// It only reads: the file is as it was.
	if b, _ := os.ReadFile(filepath.Join(dir, "settings.json")); string(b) != settings {
		t.Fatalf("settings changed: %s", b)
	}
	if resp := req(t, c, "GET", "/web/claude-models", "", false, nil); resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("without a token: %d, want 401", resp.StatusCode)
	}
}

// The bundle has the Mac app's features: build box pills, the Builds chip,
// the model and mode pickers, subagent and helper runs, and Settings with
// Machines and Models, on the routes and events the Mac app uses.
func TestWebBundleParity(t *testing.T) {
	c, _, _ := startServer(t)
	resp := req(t, c, "GET", "/app/main.js", "", false, nil)
	js, _ := io.ReadAll(resp.Body)
	for _, want := range []string{
		// routes
		"/machines", "/providers/", "/helpers", "/machines/new", "/machines/scan", "/machines/name", "/nodes/invite",
		"/machines/cloud/", "/web/claude-models", "/linked-prs", "/repos",
		// events and fields
		"box_activity", "build_box", "nodes",
		// build boxes in the chat and the header
		"Running on", "Waking ", "on this Mac", "building on ", "Builds run on", "Forwarded from ",
		// pickers
		"Use another model", "Switching", "Interrupt the agent?",
		// subagents and helpers
		"No tool calls", "earlier ", "Asking ",
		// settings
		"Lasagna machines", "Build boxes", "New build box", "Invite a machine", "Re-run setup", "Destroy",
		"Let Claude hand tasks to other models", "Check again", "Serve the web UI to other devices",
	} {
		if !strings.Contains(string(js), want) {
			t.Errorf("the bundle has no %q", want)
		}
	}
}
