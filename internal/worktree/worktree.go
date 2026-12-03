// Package worktree makes the git worktree a space works in, without touching
// the repo's main checkout.
package worktree

import (
	"bufio"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
)

// ValidKey is what a space key (and so its branch) may look like.
var ValidKey = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.-]{0,63}$`)

// ErrLocked means the repo encrypts files with git-crypt and its main
// checkout has not been unlocked, so a worktree would get ciphertext.
var ErrLocked = errors.New("uses git-crypt and its main checkout is locked; run `git-crypt unlock` there first")

func git(dir string, args ...string) (string, error) {
	cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
	out, err := cmd.CombinedOutput()
	if err != nil {
		return "", fmt.Errorf("git %s: %w: %s", strings.Join(args, " "), err, strings.TrimSpace(string(out)))
	}
	return strings.TrimSpace(string(out)), nil
}

// Repo is a main checkout.
type Repo struct {
	Root      string // the checkout's top directory
	CommonDir string // its .git directory
	Name      string // the directory's name
}

// Open checks that dir is a repo's main checkout (not a worktree, not bare).
func Open(dir string) (Repo, error) {
	root, err := git(dir, "rev-parse", "--show-toplevel")
	if err != nil {
		return Repo{}, fmt.Errorf("%s is not a git checkout: %w", dir, err)
	}
	common, err := git(root, "rev-parse", "--path-format=absolute", "--git-common-dir")
	if err != nil {
		return Repo{}, err
	}
	gitDir, err := git(root, "rev-parse", "--path-format=absolute", "--git-dir")
	if err != nil {
		return Repo{}, err
	}
	if gitDir != common {
		return Repo{}, fmt.Errorf("%s is a worktree; give the repo's main checkout", root)
	}
	return Repo{Root: root, CommonDir: common, Name: filepath.Base(root)}, nil
}

// UsesGitCrypt reports whether any tracked .gitattributes asks for git-crypt.
func (r Repo) UsesGitCrypt() bool {
	files, err := git(r.Root, "ls-files", "--", ".gitattributes", "*/.gitattributes")
	if err != nil || files == "" {
		return false
	}
	for _, f := range strings.Split(files, "\n") {
		fh, err := os.Open(filepath.Join(r.Root, f))
		if err != nil {
			continue
		}
		sc := bufio.NewScanner(fh)
		for sc.Scan() {
			if strings.Contains(sc.Text(), "filter=git-crypt") {
				fh.Close()
				return true
			}
		}
		fh.Close()
	}
	return false
}

// Unlocked reports whether git-crypt keys are in the repo's .git.
func (r Repo) Unlocked() bool {
	st, err := os.Stat(filepath.Join(r.CommonDir, "git-crypt"))
	return err == nil && st.IsDir()
}

// base is the commit a new branch starts from: origin's default branch,
// freshly fetched, else the main checkout's HEAD (a repo with no remote).
func (r Repo) base() string {
	if _, err := git(r.Root, "remote", "get-url", "origin"); err != nil {
		return "HEAD"
	}
	branch := ""
	if ref, err := git(r.Root, "symbolic-ref", "--short", "refs/remotes/origin/HEAD"); err == nil {
		branch = strings.TrimPrefix(ref, "origin/")
	} else {
		for _, b := range []string{"main", "master"} {
			if _, err := git(r.Root, "rev-parse", "--verify", "--quiet", "refs/remotes/origin/"+b); err == nil {
				branch = b
				break
			}
		}
	}
	if branch == "" {
		return "HEAD"
	}
	// Offline is fine: the worktree then starts from what was last fetched.
	_, _ = git(r.Root, "fetch", "--quiet", "--no-recurse-submodules", "origin", branch)
	return "refs/remotes/origin/" + branch
}

// Check reports why a worktree can't be made, before anything is created.
func (r Repo) Check() error {
	if r.UsesGitCrypt() && !r.Unlocked() {
		return fmt.Errorf("%s %w", r.Name, ErrLocked)
	}
	return nil
}

// Create makes the worktree for key at path on branch key, reusing the
// branch when it exists. It returns the branch.
func (r Repo) Create(key, path string) (string, error) {
	if !ValidKey.MatchString(key) {
		return "", fmt.Errorf("invalid key %q", key)
	}
	if err := r.Check(); err != nil {
		return "", err
	}
	if _, err := os.Stat(path); err == nil {
		return "", fmt.Errorf("%s already exists", path)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return "", err
	}
	args := []string{"worktree", "add"}
	crypt := r.Unlocked()
	if crypt {
		// git-crypt reads its key from the worktree's own git dir, so the files
		// are checked out only after the key has been copied there.
		args = append(args, "--no-checkout")
	}
	if _, err := git(r.Root, "rev-parse", "--verify", "--quiet", "refs/heads/"+key); err == nil {
		args = append(args, path, key)
	} else {
		args = append(args, "-b", key, path, r.base())
	}
	if _, err := git(r.Root, args...); err != nil {
		return "", err
	}
	if crypt {
		wtGitDir, err := git(path, "rev-parse", "--path-format=absolute", "--git-dir")
		if err == nil {
			err = exec.Command("cp", "-R", filepath.Join(r.CommonDir, "git-crypt"), filepath.Join(wtGitDir, "git-crypt")).Run()
		}
		if err == nil {
			_, err = git(path, "reset", "--hard", "--quiet", "HEAD")
		}
		if err != nil {
			_, _ = git(r.Root, "worktree", "remove", "--force", path)
			return "", fmt.Errorf("checking out with git-crypt: %w", err)
		}
	}
	return key, nil
}

// FetchBranch brings branch from origin into a local branch of the same
// name, for a work moved from another machine, which pushed it. A local
// branch already there is moved forward to it; one that has commits origin
// doesn't is refused rather than overwritten.
func (r Repo) FetchBranch(branch string) error {
	if !ValidKey.MatchString(branch) {
		return fmt.Errorf("invalid branch %q", branch)
	}
	if _, err := git(r.Root, "remote", "get-url", "origin"); err != nil {
		return fmt.Errorf("%s has no origin remote to fetch %s from", r.Name, branch)
	}
	if _, err := git(r.Root, "fetch", "--quiet", "--no-recurse-submodules", "origin", "refs/heads/"+branch+":refs/remotes/origin/"+branch); err != nil {
		return fmt.Errorf("fetching %s in %s: %w", branch, r.Name, err)
	}
	remote := "refs/remotes/origin/" + branch
	if _, err := git(r.Root, "rev-parse", "--verify", "--quiet", "refs/heads/"+branch); err != nil {
		_, err := git(r.Root, "branch", "--track", branch, remote)
		return err
	}
	if _, err := git(r.Root, "merge-base", "--is-ancestor", "refs/heads/"+branch, remote); err != nil {
		return fmt.Errorf("%s here already has a branch %s with commits that aren't on origin; push or delete it first", r.Name, branch)
	}
	_, err := git(r.Root, "update-ref", "refs/heads/"+branch, remote)
	return err
}

// Remove deletes the worktree (the branch stays).
func (r Repo) Remove(path string) error {
	_, err := git(r.Root, "worktree", "remove", "--force", path)
	return err
}

// Unsaved says why removing a work's worktree of a repo would lose work,
// or "" when it wouldn't: uncommitted changes in the worktree, or commits
// on its branch that no remote and no other local branch has. A branch
// that is pushed, or merged into another branch, loses nothing. main is the
// repo's main checkout.
func Unsaved(main, path, branch string) string {
	if path != "" {
		if _, err := os.Stat(path); err == nil {
			if out, _ := git(path, "status", "--porcelain"); strings.TrimSpace(out) != "" {
				return "uncommitted changes"
			}
		}
	}
	if out, err := git(main, "rev-parse", "--verify", "--quiet", "refs/heads/"+branch); err != nil || strings.TrimSpace(out) == "" {
		return "" // no branch, nothing on it to lose
	}
	refs, _ := git(main, "for-each-ref", "--format=%(refname)", "refs/heads", "refs/remotes")
	args := []string{"rev-list", "--count", "refs/heads/" + branch, "--not"}
	for _, ref := range strings.Fields(refs) {
		if ref != "refs/heads/"+branch {
			args = append(args, ref)
		}
	}
	if n, err := git(main, args...); err == nil && strings.TrimSpace(n) != "0" {
		return strings.TrimSpace(n) + " commit(s) not pushed or on any other branch"
	}
	return ""
}
