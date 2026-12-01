package commands

import (
	"os"
	"path/filepath"
	"testing"
)

func write(t *testing.T, path, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

// The user's, a project's and a plugin's commands and skills are listed
// with Claude Code's own; a name defined twice goes to the project, then
// the user, then the plugin, then the built-in.
func TestList(t *testing.T) {
	home, repo := t.TempDir(), t.TempDir()
	write(t, filepath.Join(home, ".claude/commands/deploy.md"), "---\ndescription: Deploy to staging\n---\nDo it.\n")
	write(t, filepath.Join(home, ".claude/commands/db/migrate.md"), "# Run the migrations\n\nSteps...\n")
	write(t, filepath.Join(home, ".claude/commands/review.md"), "---\ndescription: My own review\n---\n")
	write(t, filepath.Join(home, ".claude/skills/standup/SKILL.md"), "---\nname: standup\ndescription: \"Write today's standup\"\n---\n")
	write(t, filepath.Join(repo, ".claude/commands/deploy.md"), "---\ndescription: Deploy this service\n---\n")
	plugin := filepath.Join(home, ".claude/plugins/cache/acme/kit/1.0.0")
	write(t, filepath.Join(plugin, "commands/lint.md"), "---\ndescription: Lint the change\n---\n")
	write(t, filepath.Join(plugin, "skills/triage/SKILL.md"), "---\nname: triage\ndescription: Triage an alert\n---\n")
	write(t, filepath.Join(home, ".claude/plugins/installed_plugins.json"),
		`{"version":2,"plugins":{"kit@acme":[{"scope":"user","installPath":"`+plugin+`"}]}}`)

	got := map[string]string{}
	interactive := map[string]bool{}
	for _, c := range List(home, t.TempDir(), []string{repo}) {
		got[c.Name] = c.Source + " | " + c.Description
		interactive[c.Name] = c.Interactive
	}
	want := map[string]string{
		"deploy":     "project | Deploy this service",
		"db:migrate": "yours | Run the migrations",
		"review":     "yours | My own review",
		"standup":    "yours | Write today's standup",
		"kit:lint":   "kit | Lint the change",
		"kit:triage": "kit | Triage an alert",
		"compact":    "built-in | Summarise the conversation to free up context",
	}
	for name, w := range want {
		if got[name] != w {
			t.Errorf("%s = %q, want %q", name, got[name], w)
		}
	}
	if !interactive["model"] || interactive["compact"] {
		t.Errorf("interactive: model %v, compact %v", interactive["model"], interactive["compact"])
	}
}
