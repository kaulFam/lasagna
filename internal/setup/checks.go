package setup

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"github.com/vaibhavkaul/lasagna/internal/worktree"
)

// Check is one thing the machine needs. Fix is the command that fixes it;
// Run, when set, is that command as argv that setup may run for the person
// (it needs their terminal, e.g. a login).
type Check struct {
	Name   string
	OK     bool
	Detail string
	Fix    string
	Run    []string
	Dir    string // where Run runs
}

// Runner runs a command and returns its output; tests replace it.
type Runner func(dir string, name string, args ...string) (string, error)

// Exec is the real Runner.
func Exec(dir, name string, args ...string) (string, error) {
	cmd := exec.Command(name, args...)
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	return strings.TrimSpace(string(out)), err
}

// LookPath is swapped in tests.
var LookPath = exec.LookPath

var tmuxVersion = regexp.MustCompile(`(\d+)\.(\d+)`)

// MinTmux is the oldest tmux whose popups and options the UI relies on.
const MinTmux = "3.4"

func atLeast(version, min string) bool {
	v := tmuxVersion.FindStringSubmatch(version)
	m := tmuxVersion.FindStringSubmatch(min)
	if v == nil || m == nil {
		return false
	}
	vMaj, _ := strconv.Atoi(v[1])
	vMin, _ := strconv.Atoi(v[2])
	mMaj, _ := strconv.Atoi(m[1])
	mMin, _ := strconv.Atoi(m[2])
	return vMaj > mMaj || (vMaj == mMaj && vMin >= mMin)
}

// Checks runs every check for the machine and the repos.
func Checks(run Runner, repos []Repo) []Check {
	var checks []Check
	tool := func(name, install string) bool {
		if _, err := LookPath(name); err != nil {
			checks = append(checks, Check{Name: name, Detail: "not installed", Fix: install})
			return false
		}
		return true
	}

	if tool("tmux", "brew install tmux") {
		out, _ := run("", "tmux", "-V")
		ok := atLeast(out, MinTmux)
		checks = append(checks, Check{Name: "tmux", OK: ok, Detail: out + " (needs " + MinTmux + " or newer)", Fix: "brew upgrade tmux"})
	}
	if tool("git", "brew install git") {
		checks = append(checks, Check{Name: "git", OK: true})
	}
	if tool("claude", "curl -fsSL https://claude.ai/install.sh | bash") {
		out, err := run("", "claude", "auth", "status", "--json")
		var st struct {
			LoggedIn bool `json:"loggedIn"`
		}
		ok := err == nil && json.Unmarshal([]byte(out), &st) == nil && st.LoggedIn
		checks = append(checks, Check{Name: "claude login", OK: ok, Detail: "Claude Code is not logged in", Fix: "claude auth login", Run: []string{"claude", "auth", "login"}})
	}
	if tool("gh", "brew install gh") {
		_, err := run("", "gh", "auth", "status")
		checks = append(checks, Check{Name: "gh login", OK: err == nil, Detail: "GitHub CLI is not logged in", Fix: "gh auth login", Run: []string{"gh", "auth", "login"}})
	}
	// Tickets are read, linked and created through acli.
	if tool("acli", "brew tap atlassian/homebrew-acli && brew install acli") {
		_, err := run("", "acli", "jira", "auth", "status")
		checks = append(checks, Check{Name: "Jira login", OK: err == nil,
			Detail: "acli is not logged in to Jira, so tickets can't be read or created",
			Fix:    "acli jira auth login --web", Run: []string{"acli", "jira", "auth", "login", "--web"}})
	}

	_, miseErr := LookPath("mise")
	for _, r := range repos {
		if miseErr == nil && hasMiseConfig(r.Path) {
			out, _ := run(r.Path, "mise", "trust", "--show")
			trusted := !strings.Contains(out, "untrusted")
			checks = append(checks, Check{
				Name: "mise trust (" + r.Name + ")", OK: trusted,
				Detail: "its mise config is not trusted, so its tools won't run",
				Fix:    "cd " + r.Path + " && mise trust", Run: []string{"mise", "trust"}, Dir: r.Path,
			})
		}
		if repo, err := worktree.Open(r.Path); err == nil && repo.UsesGitCrypt() {
			checks = append(checks, Check{
				Name: "git-crypt (" + r.Name + ")", OK: repo.Unlocked(),
				Detail: "its secrets are locked, so worktrees would get encrypted files",
				Fix:    fmt.Sprintf("cd %s && git-crypt unlock <key file>", r.Path),
			})
		}
	}
	return checks
}

func hasMiseConfig(dir string) bool {
	for _, f := range []string{".mise.toml", "mise.toml", ".tool-versions", ".config/mise.toml", "mise/config.toml"} {
		if _, err := os.Stat(filepath.Join(dir, f)); err == nil {
			return true
		}
	}
	return false
}
