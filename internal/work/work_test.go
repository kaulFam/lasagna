package work

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/vaibhavkaul/lasagna/internal/api"
)

func TestKeysAndBranch(t *testing.T) {
	if got := Keys("B2B-3720 and PLAT-12, again B2B-3720, not utf-8 or UTF-8"); strings.Join(got, ",") != "B2B-3720,PLAT-12,UTF-8" {
		t.Fatalf("Keys = %v", got)
	}
	w := api.Work{ID: "w-1a2b", Summary: "B2B-3720 Speed up the tts-business login!"}
	if got := Branch(w); got != "w-1a2b-b2b-3720-speed-up-the-tts-business-login" {
		t.Fatalf("Branch without a ticket = %q", got)
	}
	w.Tickets = []api.Ticket{{Key: "B2B-3720"}}
	if got := Branch(w); got != "B2B-3720-speed-up-the-tts-business-login" {
		t.Fatalf("Branch with a ticket = %q", got)
	}
	if got := Slug(strings.Repeat("word ", 20), 40); len(got) > 40 || strings.HasSuffix(got, "-") {
		t.Fatalf("Slug = %q", got)
	}
}

// Pre-trust changes only its own entry, keeps every other byte, and is a
// no-op the second time.
func TestPreTrustKeepsTheRestOfTheFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), ".claude.json")
	orig := `{
  "numStartups": 12,
  "projects": {
    "/existing": {
      "allowedTools": ["Bash(ls:*)"],
      "hasTrustDialogAccepted": true
    },
    "/half": {"hasTrustDialogAccepted": false, "x": "a\"}b"}
  },
  "tail": [1, {"projects": {}}]
}
`
	os.WriteFile(path, []byte(orig), 0o600)

	if err := PreTrust(path, "/w/new"); err != nil {
		t.Fatal(err)
	}
	if err := PreTrust(path, "/half"); err != nil {
		t.Fatal(err)
	}
	got, _ := os.ReadFile(path)
	var doc struct {
		Projects map[string]map[string]any `json:"projects"`
	}
	if err := json.Unmarshal(got, &doc); err != nil {
		t.Fatalf("not JSON any more: %v\n%s", err, got)
	}
	for _, p := range []string{"/w/new", "/half", "/existing"} {
		if doc.Projects[p]["hasTrustDialogAccepted"] != true {
			t.Fatalf("%s not trusted:\n%s", p, got)
		}
	}
	want := strings.Replace(orig, `"projects": {`, `"projects": {"/w/new": {"hasTrustDialogAccepted": true},`, 1)
	want = strings.Replace(want, `"hasTrustDialogAccepted": false`, `"hasTrustDialogAccepted": true`, 1)
	if string(got) != want {
		t.Fatalf("other bytes changed:\n%s\nwant:\n%s", got, want)
	}
	if st, _ := os.Stat(path); st.Mode().Perm() != 0o600 {
		t.Fatalf("mode = %v", st.Mode().Perm())
	}
	if out, changed, _ := WithTrust(got, "/w/new"); changed || string(out) != string(got) {
		t.Fatal("second pre-trust changed the file")
	}
}

func TestPreTrustNewFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), ".claude.json")
	if err := PreTrust(path, "/w/a"); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(path)
	if !strings.Contains(string(b), `"/w/a":{"hasTrustDialogAccepted":true}`) {
		t.Fatalf("new file = %s", b)
	}
	if _, _, err := WithTrust([]byte("not json"), "/w/a"); err == nil {
		t.Fatal("invalid JSON was rewritten")
	}
}

func TestClaudeMD(t *testing.T) {
	w := api.Work{ID: "w-1", Summary: "Fix login",
		Tickets: []api.Ticket{{Key: "B2B-1", Title: "Login is slow"}},
		Repos:   []api.WorkRepo{{Name: "tb", Path: "/code/tb", Branch: "B2B-1-fix-login"}}}
	md := ClaudeMD(w, []RepoRef{{Name: "tb", Path: "/code/tb"}, {Name: "as", Path: "/code/as"}}, "Use acli for Jira.")
	for _, want := range []string{"Fix login", "B2B-1: Login is slow", "`tb/`", "B2B-1-fix-login", "- as: /code/as", "lasagna work add-repo", "lasagna work link-ticket", "Use acli for Jira."} {
		if !strings.Contains(md, want) {
			t.Fatalf("CLAUDE.md lacks %q:\n%s", want, md)
		}
	}
}

func TestAttachmentsInClaudeMDAndFirstPrompt(t *testing.T) {
	w := api.Work{ID: "w-1", Summary: "Login is cut off"}
	if got := FirstPrompt(w); got != "Login is cut off" {
		t.Fatalf("FirstPrompt without images = %q", got)
	}
	w.Attachments = []api.Attachment{{N: 1, Path: "attachments/1-shot.png"}, {N: 2, Path: "attachments/2-more.png"}}
	if got := FirstPrompt(w); !strings.Contains(got, "Screenshots attached for this work: attachments/1-shot.png, attachments/2-more.png. Read them first.") {
		t.Fatalf("FirstPrompt = %q", got)
	}
	if md := ClaudeMD(w, nil, ""); !strings.Contains(md, "## Attachments") || !strings.Contains(md, "`attachments/2-more.png`") {
		t.Fatalf("CLAUDE.md does not list the attachments:\n%s", md)
	}
}
