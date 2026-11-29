// Package work holds the pieces of a piece of work that don't need the
// daemon: reading ticket keys out of a summary, naming branches, writing the
// work folder's CLAUDE.md, and pre-trusting the folder for Claude Code.
package work

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/vaibhavkaul/lasagna/internal/api"
)

// keyPattern finds issue keys like B2B-3720 in free text.
var keyPattern = regexp.MustCompile(`\b[A-Z][A-Z0-9]+-\d+\b`)

// Keys returns the issue keys in text, in order, without repeats.
func Keys(text string) []string {
	var keys []string
	seen := map[string]bool{}
	for _, k := range keyPattern.FindAllString(text, -1) {
		if !seen[k] {
			seen[k] = true
			keys = append(keys, k)
		}
	}
	return keys
}

// IsKey reports whether s is exactly one issue key.
func IsKey(s string) bool {
	return keyPattern.MatchString(s) && keyPattern.FindString(s) == s
}

// NewID returns a short work id such as w-7f3a.
func NewID() string {
	b := make([]byte, 2)
	_, _ = rand.Read(b)
	return "w-" + hex.EncodeToString(b)
}

var nonSlug = regexp.MustCompile(`[^a-z0-9]+`)

// Slug turns a summary into a branch-friendly word list: lowercase, dashes,
// at most max characters, cut at a dash when it can be.
func Slug(text string, max int) string {
	s := strings.Trim(nonSlug.ReplaceAllString(strings.ToLower(text), "-"), "-")
	if len(s) <= max {
		return s
	}
	s = s[:max]
	if i := strings.LastIndex(s, "-"); i > max/2 {
		s = s[:i]
	}
	return strings.Trim(s, "-")
}

// Branch names the branch a work uses in every repo: the first ticket's key
// and the summary, else the work id and the summary. The key or id is left
// out of the slug so it isn't said twice.
func Branch(w api.Work) string {
	prefix := w.ID
	summary := w.Summary
	if len(w.Tickets) > 0 {
		prefix = w.Tickets[0].Key
	}
	summary = strings.ReplaceAll(summary, prefix, " ")
	slug := Slug(summary, 40)
	if slug == "" {
		return prefix
	}
	return prefix + "-" + slug
}

// RepoRef is a repo the work dir has, for CLAUDE.md.
type RepoRef struct {
	Name string
	Path string
}

// ClaudeMD is the work folder's CLAUDE.md: what the work is, what it is
// linked to, how the agent grows it, and the work dir's own CLAUDE.md.
func ClaudeMD(w api.Work, repos []RepoRef, workdirClaude string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "# Work %s\n\n", w.ID)
	b.WriteString("You are the lead agent for one piece of work. This folder is the work: each repo the work touches is a git worktree in a folder of its own here, on its own branch, and each repo gets its own PR.\n\n")
	b.WriteString("## Summary\n\n" + w.Summary + "\n\n")

	b.WriteString("## Tickets\n\n")
	if len(w.Tickets) == 0 {
		b.WriteString("None linked yet.\n\n")
	}
	for _, t := range w.Tickets {
		line := "- " + t.Key
		if t.Title != "" {
			line += ": " + t.Title
		}
		b.WriteString(line + "\n")
	}
	if len(w.Tickets) > 0 {
		b.WriteString("\n")
	}

	b.WriteString("## Repos in this work\n\n")
	if len(w.Repos) == 0 {
		b.WriteString("None yet. Add a repo before changing its code.\n\n")
	}
	for _, r := range w.Repos {
		fmt.Fprintf(&b, "- `%s/` (worktree of %s, branch `%s`)\n", r.Name, r.Path, r.Branch)
	}
	if len(w.Repos) > 0 {
		b.WriteString("\n")
	}

	if len(w.Attachments) > 0 {
		b.WriteString("## Attachments\n\nImages added to this work, in this folder. Read them when they bear on what you're doing.\n\n")
		for _, a := range w.Attachments {
			fmt.Fprintf(&b, "- `%s`\n", a.Path)
		}
		b.WriteString("\n")
	}

	b.WriteString("## Repos you can add\n\n")
	for _, r := range repos {
		fmt.Fprintf(&b, "- %s: %s\n", r.Name, r.Path)
	}
	if len(repos) == 0 {
		b.WriteString("None: run `lasagna setup` in the work dir.\n")
	}
	b.WriteString("\n## Growing the work\n\n")
	b.WriteString("- `lasagna work add-repo <repo>` makes a worktree of that repo here, in `./<repo>/`, on this work's branch. Do this before editing a repo; never edit the main checkouts listed above.\n")
	b.WriteString("- `lasagna work link-ticket <KEY>` links another ticket to this work.\n")
	b.WriteString("- `lasagna work show` prints the work: its tickets, repos, branches and PRs.\n")
	b.WriteString("- Commit in each repo's worktree and open one PR per repo from that worktree.\n")

	if strings.TrimSpace(workdirClaude) != "" {
		b.WriteString("\n## The work dir's CLAUDE.md\n\n")
		b.WriteString(strings.TrimSpace(workdirClaude) + "\n")
	}
	return b.String()
}

// WriteClaudeMD writes CLAUDE.md into the work's folder.
func WriteClaudeMD(w api.Work, repos []RepoRef, workdir string) error {
	var own string
	if workdir != "" {
		if b, err := os.ReadFile(filepath.Join(workdir, "CLAUDE.md")); err == nil {
			own = string(b)
		}
	}
	return os.WriteFile(filepath.Join(w.Folder, "CLAUDE.md"), []byte(ClaudeMD(w, repos, own)), 0o644)
}

// FirstPrompt is what the lead agent is asked first: the summary, and the
// images it should look at before anything else.
func FirstPrompt(w api.Work) string {
	p := w.Summary
	if len(w.Attachments) > 0 {
		paths := make([]string, 0, len(w.Attachments))
		for _, a := range w.Attachments {
			paths = append(paths, a.Path)
		}
		p += "\n\nScreenshots attached for this work: " + strings.Join(paths, ", ") + ". Read them first."
	}
	return p
}

// AttachedMessage is what is typed into a running agent when an image is
// added to its work.
func AttachedMessage(a api.Attachment) string {
	return "New screenshot attached: " + a.Path
}
