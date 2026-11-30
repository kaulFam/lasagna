package migrate

import (
	"bytes"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/vaibhavkaul/lasagna/internal/api"
	"github.com/vaibhavkaul/lasagna/internal/config"
	"github.com/vaibhavkaul/lasagna/internal/store"
)

func git(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
	cmd.Env = append(os.Environ(), "GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@t", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@t")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v: %s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

// legacyState builds an old state dir holding one work with a real worktree
// of a main checkout, and returns the state dir and the main checkout.
func legacyState(t *testing.T) (string, string) {
	t.Helper()
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	main := filepath.Join(root, "repo")
	if err := os.MkdirAll(main, 0o755); err != nil {
		t.Fatal(err)
	}
	git(t, main, "init", "-q", "-b", "main")
	if err := os.WriteFile(filepath.Join(main, "a.txt"), []byte("a\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	git(t, main, "add", ".")
	git(t, main, "commit", "-qm", "init")

	old := filepath.Join(root, "old")
	folder := filepath.Join(old, "work", "w-1")
	wt := filepath.Join(folder, "repo")
	if err := os.MkdirAll(folder, 0o755); err != nil {
		t.Fatal(err)
	}
	git(t, main, "worktree", "add", "-q", "-b", "w-1-x", wt)
	db, err := store.Open(config.DBPath(old))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Insert(api.Work{ID: "w-1", Summary: "Move me", Folder: folder, Session: "w-1"}); err != nil {
		t.Fatal(err)
	}
	if err := db.AddRepo("w-1", api.WorkRepo{Name: "repo", Path: main, Worktree: wt, Branch: "w-1-x"}); err != nil {
		t.Fatal(err)
	}
	db.Close()
	return old, main
}

func TestMovesStateAndRepairsWorktrees(t *testing.T) {
	old, main := legacyState(t)
	to := filepath.Join(filepath.Dir(old), "new")
	var out bytes.Buffer
	moved, err := Run(Options{From: old, To: to, Socket: fmt.Sprintf("lasagna-migrate-test-%d", os.Getpid())}, &out)
	if err != nil || !moved {
		t.Fatalf("moved=%v err=%v", moved, err)
	}
	if !strings.Contains(out.String(), "Moved Lasagna's state") {
		t.Fatalf("output = %q", out.String())
	}
	if _, err := os.Stat(old); !os.IsNotExist(err) {
		t.Fatalf("old state still there: %v", err)
	}
	db, err := store.Open(config.DBPath(to))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	w, err := db.Get("w-1")
	if err != nil {
		t.Fatal(err)
	}
	wantWT := filepath.Join(to, "work", "w-1", "repo")
	if w.Folder != filepath.Join(to, "work", "w-1") || w.Repos[0].Worktree != wantWT {
		t.Fatalf("paths not rewritten: folder %s, worktree %s", w.Folder, w.Repos[0].Worktree)
	}
	// The moved worktree works again, and its main checkout knows where it is.
	if got := git(t, wantWT, "rev-parse", "--abbrev-ref", "HEAD"); got != "w-1-x" {
		t.Fatalf("worktree branch = %q", got)
	}
	if list := git(t, main, "worktree", "list"); !strings.Contains(list, wantWT) {
		t.Fatalf("main checkout's worktree list doesn't name the new path:\n%s", list)
	}
	if b, err := os.ReadFile(filepath.Join(w.Folder, "CLAUDE.md")); err != nil || !strings.Contains(string(b), "Move me") {
		t.Fatalf("CLAUDE.md: %v", err)
	}
	// A second run finds the new state and does nothing.
	if moved, err := Run(Options{From: old, To: to}, &out); err != nil || moved {
		t.Fatalf("second run: moved=%v err=%v", moved, err)
	}
}

func TestRefusesWhileOldDaemonRuns(t *testing.T) {
	// A short dir: unix socket paths are limited to about 100 bytes.
	root, err := os.MkdirTemp("", "lm")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(root)
	old := filepath.Join(root, "old")
	if err := os.MkdirAll(old, 0o700); err != nil {
		t.Fatal(err)
	}
	ln, err := net.Listen("unix", config.HookSocket(old))
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	to := filepath.Join(root, "new")
	_, err = Run(Options{From: old, To: to, Socket: fmt.Sprintf("lasagna-migrate-test-%d", os.Getpid())}, &bytes.Buffer{})
	if err == nil || !strings.Contains(err.Error(), "pkill -f 'lasagna daemon'") {
		t.Fatalf("err = %v, want a refusal naming how to stop the old daemon", err)
	}
	if _, err := os.Stat(to); !os.IsNotExist(err) {
		t.Fatal("moved despite the old daemon running")
	}
}
