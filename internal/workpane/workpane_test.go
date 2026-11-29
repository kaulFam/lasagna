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
