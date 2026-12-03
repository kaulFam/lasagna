package daemon_test

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/vaibhavkaul/lasagna/internal/api"
	"github.com/vaibhavkaul/lasagna/internal/daemon"
	"github.com/vaibhavkaul/lasagna/internal/setup"
	"github.com/vaibhavkaul/lasagna/internal/tmux"
)

// withTmux gives a test daemon a tmux server of its own.
func withTmux(t *testing.T, srv *daemon.Server, name string) {
	tm := tmux.Tmux{Socket: fmt.Sprintf("lasagna-test-%d-%s-%s", os.Getpid(), t.Name(), name), Config: "/dev/null"}
	srv.Tmux = tm
	t.Cleanup(func() {
		_, _ = tm.Run("kill-server")
		tmpdir := os.Getenv("TMUX_TMPDIR")
		if tmpdir == "" {
			tmpdir = "/tmp"
		}
		_ = os.Remove(filepath.Join(tmpdir, fmt.Sprintf("tmux-%d", os.Getuid()), tm.Socket))
	})
}

// A work moves from this Mac to a joined machine and back: its branch is
// pushed and checked out there with what was committed, the work keeps
// its summary, tickets, docs and pin, a fresh agent is told it moved, and
// the copy it left is completed with its folder kept. Uncommitted changes
// stop a move before anything happens.
func TestMoveWork(t *testing.T) {
	if _, err := exec.LookPath("tmux"); err != nil {
		t.Skip("tmux not installed")
	}
	t.Setenv("GIT_CONFIG_GLOBAL", "/dev/null")
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	mainDir, nodeDir := t.TempDir(), t.TempDir()
	stubs(t, mainDir)
	repo := gitRepo(t, t.TempDir(), "tb")
	nodeRepo := filepath.Join(t.TempDir(), "tb")
	gitIn(t, filepath.Dir(repo), "clone", "-q", repo+"-origin", nodeRepo)
	for dir, r := range map[string]string{mainDir: repo, nodeDir: nodeRepo} {
		if err := setup.Save(dir, setup.Config{Workdir: filepath.Dir(r), Repos: []setup.Repo{{Name: "tb", Path: r}}}); err != nil {
			t.Fatal(err)
		}
	}
	main := nodeDaemon(t, mainDir, "", nil)
	node := nodeDaemon(t, nodeDir, "", nil)
	withTmux(t, main, "main")
	withTmux(t, node, "node")
	join(t, main, node)
	c := clientOf(main)

	w, err := c.Create(api.CreateWork{Summary: "B2B-1 Speed up login", Queue: true})
	if err != nil {
		t.Fatal(err)
	}
	if w, err = c.AddRepo(w.ID, "tb"); err != nil {
		t.Fatal(err)
	}
	// As if its agent ran and is now idle.
	if _, err := main.Store.SetStatus(w.ID, api.StatusIdle, ""); err != nil {
		t.Fatal(err)
	}
	if _, err := c.AddLink(w.ID, api.AddLink{URL: "https://claude.ai/artifact/abc", Title: "Plan", Source: api.SourceUser}); err != nil {
		t.Fatal(err)
	}
	if _, err := c.SetPinned(w.ID, true); err != nil {
		t.Fatal(err)
	}
	tree := w.Repos[0].Worktree
	os.WriteFile(filepath.Join(tree, "login.txt"), []byte("faster\n"), 0o644)
	if _, err := c.MoveWork(w.ID, "mini"); err == nil || !strings.Contains(err.Error(), "uncommitted changes in tb") {
		t.Fatalf("a dirty work moved: %v", err)
	}
	gitIn(t, tree, "add", ".")
	gitIn(t, tree, "commit", "-q", "-m", "faster login")

	moved, err := c.MoveWork(w.ID, "mini")
	if err != nil {
		t.Fatal(err)
	}
	local := strings.TrimPrefix(moved.ID, "mini:")
	there, err := node.Store.Get(local)
	if err != nil || moved.Node != "mini" || there.Summary != w.Summary || !there.Pinned || len(there.Links) != 1 ||
		len(there.Tickets) != 1 || there.Tickets[0].Key != "B2B-1" || len(there.Repos) != 1 || there.Repos[0].Branch != w.Repos[0].Branch {
		t.Fatalf("on the node: %+v %v", there, err)
	}
	if b, err := os.ReadFile(filepath.Join(there.Repos[0].Worktree, "login.txt")); err != nil || string(b) != "faster\n" {
		t.Fatalf("the commit didn't move: %q %v", b, err)
	}
	if md, _ := os.ReadFile(filepath.Join(there.Folder, "CLAUDE.md")); !strings.Contains(string(md), "## Moved from "+daemon.MachineName()) ||
		!strings.Contains(string(md), tree+" -> "+there.Repos[0].Worktree) {
		t.Fatalf("CLAUDE.md there:\n%s", md)
	}
	left, _ := main.Store.Get(w.ID)
	if left.Status != api.StatusCompleted || !strings.HasPrefix(left.StatusDetail, "moved to mini as ") {
		t.Fatalf("left here: %s %q", left.Status, left.StatusDetail)
	}
	if _, err := os.Stat(tree); err != nil {
		t.Fatalf("the worktree here went: %v", err)
	}

	// Back again, once its agent there is idle: the copy left here gives
	// up the branch.
	if _, err := c.MoveWork(moved.ID, daemon.MachineName()); err == nil || !strings.Contains(err.Error(), "once it's idle") {
		t.Fatalf("moved while its agent ran: %v", err)
	}
	if _, err := node.Store.SetStatus(local, api.StatusIdle, ""); err != nil {
		t.Fatal(err)
	}
	back, err := c.MoveWork(moved.ID, daemon.MachineName())
	if err != nil || back.Node != "" || back.Repos[0].Branch != w.Repos[0].Branch {
		t.Fatalf("back: %+v %v", back, err)
	}
	if gone, _ := node.Store.Get(local); gone.Status != api.StatusCompleted {
		t.Fatalf("still on the node: %s", gone.Status)
	}
}
