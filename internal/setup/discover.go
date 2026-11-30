package setup

import (
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// Discover finds the main checkouts (a .git directory) in dir, down to depth
// levels. It skips worktrees (.git is a file), bare repos, hidden
// directories, node_modules, symlinks, and anything inside a checkout.
func Discover(dir string, depth int) ([]Repo, error) {
	var repos []Repo
	var walk func(d string, level int) error
	walk = func(d string, level int) error {
		if level > depth {
			return nil
		}
		entries, err := os.ReadDir(d)
		if err != nil {
			return err
		}
		for _, e := range entries {
			name := e.Name()
			if !e.IsDir() || e.Type()&os.ModeSymlink != 0 || strings.HasPrefix(name, ".") || name == "node_modules" {
				continue
			}
			p := filepath.Join(d, name)
			if st, err := os.Stat(filepath.Join(p, ".git")); err == nil {
				if st.IsDir() {
					repos = append(repos, Repo{Name: name, Path: p})
				}
				continue // a checkout or a worktree: never look inside
			}
			if err := walk(p, level+1); err != nil {
				return err
			}
		}
		return nil
	}
	if err := walk(dir, 1); err != nil {
		return nil, err
	}
	sort.Slice(repos, func(i, j int) bool { return repos[i].Path < repos[j].Path })
	return repos, nil
}
