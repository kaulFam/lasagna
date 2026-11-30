package uninstall

import (
	"bytes"
	"fmt"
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

// machine builds a Lasagna install in a temp dir: a state dir with one work
// whose worktree branches off a main checkout, a trusted entry for it, and
// the binary in the install folder.
func machine(t *testing.T) (Options, api.WorkRepo) {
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

	home := filepath.Join(root, ".lasagna")
	folder := filepath.Join(home, "work", "w-1")
	wt := filepath.Join(folder, "repo")
	if err := os.MkdirAll(folder, 0o755); err != nil {
		t.Fatal(err)
	}
	git(t, main, "worktree", "add", "-q", "-b", "w-1-x", wt)
	db, err := store.Open(config.DBPath(home))
	if err != nil {
		t.Fatal(err)
	}
	repo := api.WorkRepo{Name: "repo", Path: main, Worktree: wt, Branch: "w-1-x"}
	if _, err := db.Insert(api.Work{ID: "w-1", Summary: "Try it", Folder: folder, Session: "w-1"}); err != nil {
		t.Fatal(err)
	}
	if err := db.AddRepo("w-1", repo); err != nil {
		t.Fatal(err)
	}
	db.Close()

	claude := filepath.Join(root, "claude.json")
	cfg := fmt.Sprintf(`{"projects": {%q: {"hasTrustDialogAccepted": true}, "/elsewhere": {"hasTrustDialogAccepted": true}}}`, folder)
	if err := os.WriteFile(claude, []byte(cfg), 0o600); err != nil {
		t.Fatal(err)
	}
	bin := filepath.Join(root, "bin")
	if err := os.MkdirAll(bin, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(bin, "lasagna"), []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	return Options{
		Home: home, Socket: fmt.Sprintf("lasagna-uninstall-test-%d", os.Getpid()), ClaudeConfig: claude,
		Binary: filepath.Join(bin, "lasagna"), BinDir: bin,
	}, repo
}

func TestRemovesEverythingLasagnaMade(t *testing.T) {
	o, repo := machine(t)
	plan, err := Prepare(o)
	if err != nil {
		t.Fatal(err)
	}
	if len(plan.Unsafe) != 0 || !plan.RemoveBinary || len(plan.Works) != 1 {
		t.Fatalf("plan = %+v", plan)
	}
	var out bytes.Buffer
	if err := Run(plan, &out); err != nil {
		t.Fatalf("%v\n%s", err, out.String())
	}
	for _, gone := range []string{o.Home, repo.Worktree, o.Binary} {
		if _, err := os.Stat(gone); !os.IsNotExist(err) {
			t.Fatalf("%s still there", gone)
		}
	}
	if branches := git(t, repo.Path, "branch", "--list", repo.Branch); branches != "" {
		t.Fatalf("branch %s kept though it was merged", repo.Branch)
	}
	b, _ := os.ReadFile(o.ClaudeConfig)
	if strings.Contains(string(b), o.Home) || !strings.Contains(string(b), "/elsewhere") {
		t.Fatalf("claude.json = %s, want only Lasagna's entry gone", b)
	}
	// The main checkout itself is untouched.
	if _, err := os.Stat(filepath.Join(repo.Path, "a.txt")); err != nil {
		t.Fatal(err)
	}
}

func TestRefusesWhenAWorkHoldsUnsavedChanges(t *testing.T) {
	o, repo := machine(t)
	if err := os.WriteFile(filepath.Join(repo.Worktree, "new.txt"), []byte("mine\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	git(t, repo.Worktree, "add", ".")
	git(t, repo.Worktree, "commit", "-qm", "only here")
	plan, err := Prepare(o)
	if err != nil {
		t.Fatal(err)
	}
	if len(plan.Unsafe) != 1 || !strings.Contains(plan.Unsafe[0], "not pushed") {
		t.Fatalf("unsafe = %v, want the worktree with an unpushed commit", plan.Unsafe)
	}
	err = Run(plan, &bytes.Buffer{})
	if err == nil || !strings.Contains(err.Error(), repo.Worktree) {
		t.Fatalf("err = %v, want a refusal naming the worktree", err)
	}
	if _, err := os.Stat(o.Home); err != nil {
		t.Fatal("state removed despite the refusal")
	}
	// --keep-works leaves the works and removes the rest.
	o.KeepWorks = true
	plan, _ = Prepare(o)
	if err := Run(plan, &bytes.Buffer{}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(repo.Worktree, "new.txt")); err != nil {
		t.Fatal("--keep-works removed the work")
	}
	if _, err := os.Stat(config.DBPath(o.Home)); !os.IsNotExist(err) {
		t.Fatal("--keep-works kept the database")
	}
}
