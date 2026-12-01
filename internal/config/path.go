package config

import (
	"os"
	"path/filepath"
	"strings"
)

// ToolDirs are where the tools Lasagna runs (tmux, claude, gh, git-crypt,
// mise, acli and lasagna itself) are usually installed on a Mac.
func ToolDirs(home string) []string {
	return []string{
		filepath.Join(home, ".local", "bin"),
		"/opt/homebrew/bin",
		"/usr/local/bin",
		filepath.Join(home, ".local", "share", "mise", "shims"),
	}
}

// WithToolDirs returns path with each of ToolDirs that exists and is
// missing from it added at the end. A daemon started by the Mac app, by
// launchd or at login gets a bare PATH (/usr/bin:/bin:/usr/sbin:/sbin), so
// without this it can't find tmux, and its agents can't find claude.
// What the person's own PATH has keeps its place, ahead of these.
func WithToolDirs(path, home string, exists func(string) bool) string {
	have := map[string]bool{}
	parts := []string{}
	for _, p := range strings.Split(path, string(os.PathListSeparator)) {
		if p != "" {
			have[p] = true
			parts = append(parts, p)
		}
	}
	for _, d := range ToolDirs(home) {
		if !have[d] && exists(d) {
			parts = append(parts, d)
		}
	}
	return strings.Join(parts, string(os.PathListSeparator))
}

// FillPath adds the usual tool folders to this process's PATH.
func FillPath() {
	home, err := os.UserHomeDir()
	if err != nil {
		return
	}
	isDir := func(d string) bool {
		info, err := os.Stat(d)
		return err == nil && info.IsDir()
	}
	_ = os.Setenv("PATH", WithToolDirs(os.Getenv("PATH"), home, isDir))
}
