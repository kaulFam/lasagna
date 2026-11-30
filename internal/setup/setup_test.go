package setup

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func mkrepo(t *testing.T, path string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Join(path, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
}

func TestDiscover(t *testing.T) {
	w := t.TempDir()
	mkrepo(t, filepath.Join(w, "api"))
	mkrepo(t, filepath.Join(w, "org", "web"))              // depth 2
	mkrepo(t, filepath.Join(w, "a", "b", "deep"))          // depth 3: too deep
	mkrepo(t, filepath.Join(w, "api", "vendor", "nested")) // inside a checkout
	mkrepo(t, filepath.Join(w, ".hidden", "x"))            // hidden
	mkrepo(t, filepath.Join(w, "node_modules", "pkg"))     // node_modules
	os.MkdirAll(filepath.Join(w, "api-wt"), 0o755)         // a worktree: .git is a file
	os.WriteFile(filepath.Join(w, "api-wt", ".git"), []byte("gitdir: x\n"), 0o644)
	os.Symlink(filepath.Join(w, "api"), filepath.Join(w, "link"))

	repos, err := Discover(w, 2)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, r := range repos {
		names = append(names, r.Name)
	}
	if got := strings.Join(names, ","); got != "api,web" {
		t.Fatalf("repos = %s, want api,web", got)
	}
}

func TestChecks(t *testing.T) {
	w := t.TempDir()
	repo := filepath.Join(w, "svc")
	mkrepo(t, repo)
	os.WriteFile(filepath.Join(repo, "mise.toml"), []byte("[tools]\n"), 0o644)

	LookPath = func(string) (string, error) { return "/bin/true", nil }
	t.Cleanup(func() { LookPath = exec.LookPath })
	run := func(dir, name string, args ...string) (string, error) {
		switch name + " " + strings.Join(args, " ") {
		case "tmux -V":
			return "tmux 3.2a", nil
		case "claude auth status --json":
			return `{"loggedIn": false}`, nil
		case "gh auth status":
			return "", nil
		case "mise trust --show":
			return dir + ": untrusted", nil
		}
		return "", errors.New("unexpected")
	}
	failing := map[string]Check{}
	for _, c := range Checks(run, []Repo{{Name: "svc", Path: repo}}) {
		if !c.OK {
			failing[c.Name] = c
		}
	}
	// The fake run knows no acli command, so Jira reads as logged out.
	for _, want := range []string{"tmux", "claude login", "mise trust (svc)", "Jira login"} {
		if _, ok := failing[want]; !ok {
			t.Errorf("%s did not fail; failing = %v", want, failing)
		}
	}
	if _, ok := failing["gh login"]; ok {
		t.Error("gh login failed though gh auth status succeeded")
	}
	if c := failing["Jira login"]; strings.Join(c.Run, " ") != "acli jira auth login --web" {
		t.Errorf("Jira fix = %+v, want the acli web login", c)
	}
	if c := failing["mise trust (svc)"]; c.Dir != repo || strings.Join(c.Run, " ") != "mise trust" {
		t.Errorf("mise fix = %+v, want `mise trust` run in the repo", c)
	}
}
