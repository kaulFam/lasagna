package workpane

import (
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/vaibhavkaul/lasagna/internal/api"
)

func TestViewShowsTheWorksLinks(t *testing.T) {
	w := api.Work{ID: "w-1", Summary: "Speed up login", Status: api.StatusIdle,
		Tickets: []api.Ticket{{Key: "B2B-1", Status: "In Progress", Title: "Login is slow", URL: "https://j/B2B-1"}},
		Repos: []api.WorkRepo{{Name: "tb", Branch: "B2B-1-speed-up-login",
			PRs: []api.PR{{Number: 7, State: "OPEN", CI: "passing", Review: "APPROVED", URL: "https://g/7"}}}}}
	var m tea.Model = Model{id: "w-1", width: 46}
	m, _ = m.Update(eventMsg(api.Event{Type: "snapshot", Works: []api.Work{w}}))
	view := m.View()
	for _, want := range []string{"Speed up login", "B2B-1", "In Progress", "Login is slow", "tb", "B2B-1-speed-up-login", "tb #7", "✓", "approved"} {
		if !strings.Contains(view, want) {
			t.Fatalf("view lacks %q:\n%s", want, view)
		}
	}
	m, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("j")})
	if got := m.(Model).cursor; got != 1 {
		t.Fatalf("cursor after j = %d, want 1 (the PR)", got)
	}
	if ls := links(w); len(ls) != 2 || ls[1].url != "https://g/7" {
		t.Fatalf("links = %+v", ls)
	}
}

// Docs show between the PRs and the images, open to their URL, and d then
// y removes the one selected.
func TestDocs(t *testing.T) {
	w := api.Work{ID: "w-1", Summary: "Write the RFC", Status: api.StatusIdle,
		Links: []api.Link{
			{N: 1, URL: "https://claude.ai/artifact/abc", Title: "Plan", Kind: api.LinkArtifact},
			{N: 2, URL: "https://acme.atlassian.net/wiki/spaces/ENG/pages/9/RFC", Title: "RFC: Lasagna", Kind: api.LinkWiki},
		},
		Attachments: []api.Attachment{{N: 1, Path: "attachments/1-shot.png"}}}
	var removed []int
	var m tea.Model = Model{id: "w-1", width: 46, remove: func(_ string, n int) error { removed = append(removed, n); return nil }}
	m, _ = m.Update(eventMsg(api.Event{Type: "snapshot", Works: []api.Work{w}}))
	view := m.View()
	docs, shots := strings.Index(view, "Docs"), strings.Index(view, "Attachments")
	if docs < 0 || shots < docs || !strings.Contains(view, "◆ Plan") || !strings.Contains(view, "≡ RFC: Lasagna") {
		t.Fatalf("view:\n%s", view)
	}
	if ls := links(w); ls[1].url != "https://acme.atlassian.net/wiki/spaces/ENG/pages/9/RFC" || ls[1].doc != 2 {
		t.Fatalf("links = %+v", ls)
	}
	for _, k := range []string{"j", "d"} {
		m, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(k)})
	}
	if !strings.Contains(m.View(), "remove this doc? y/n") {
		t.Fatalf("no confirm after d:\n%s", m.View())
	}
	m, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("y")})
	if len(removed) != 1 || removed[0] != 2 {
		t.Fatalf("removed = %v, want [2]", removed)
	}
}
