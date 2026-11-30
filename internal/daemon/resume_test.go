package daemon_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/vaibhavkaul/lasagna/internal/api"
)

// An ended agent restarts in its folder with the same flags: it carries
// on Claude's last conversation there when one was kept, and otherwise
// starts afresh with the first prompt.
func TestResumeEndedWork(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	c, _, srv := startServer(t)
	w, err := c.Create(api.CreateWork{Summary: "Tidy the logs", Command: "claude"})
	if err != nil {
		t.Fatal(err)
	}
	argsFile := filepath.Join(stateDir[c.Base], "claude-args")
	end := func() {
		t.Helper()
		claudeArgs(t, c)
		_ = os.Remove(argsFile)
		if _, err := srv.Tmux.Run("kill-session", "-t", "="+w.Session); err != nil {
			t.Fatal(err)
		}
		srv.Reap()
		if got, _ := c.Get(w.ID); got.Status != api.StatusEnded {
			t.Fatalf("status = %q, want ended", got.Status)
		}
	}
	end()
	if _, err := c.Start(w.ID); err != nil {
		t.Fatal(err)
	}
	time.Sleep(200 * time.Millisecond)
	if _, err := os.Stat(argsFile); err == nil {
		t.Fatal("start restarted an ended work; only resume should")
	}

	// No conversation kept: the first prompt again.
	if _, err := c.Resume(w.ID); err != nil {
		t.Fatal(err)
	}
	got := claudeArgs(t, c)
	if strings.Contains(got, "--continue") || !strings.Contains(got, "Tidy the logs") || !strings.Contains(got, "--settings") {
		t.Fatalf("fresh resume args:\n%s", got)
	}
	if _, err := c.Resume(w.ID); err == nil {
		t.Fatal("resumed a work whose agent is running")
	}

	// A conversation kept for the folder: --continue, no prompt.
	end()
	enc := strings.NewReplacer("/", "-", ".", "-").Replace(w.Folder)
	proj := filepath.Join(home, ".claude", "projects", enc)
	if err := os.MkdirAll(proj, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(proj, "x.jsonl"), []byte("{}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := c.Resume(w.ID); err != nil {
		t.Fatal(err)
	}
	got = claudeArgs(t, c)
	if !strings.Contains(got, "--continue") || strings.Contains(got, "Tidy the logs") ||
		!strings.Contains(got, "--settings") || !strings.Contains(got, "--mcp-config") {
		t.Fatalf("continued resume args:\n%s", got)
	}
}
