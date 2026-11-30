package rail

import (
	"fmt"
	"strings"
	"testing"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"github.com/muesli/termenv"

	"github.com/vaibhavkaul/lasagna/internal/api"
)

func TestApply(t *testing.T) {
	works := Apply(nil, api.Event{Type: "snapshot", Works: []api.Work{{ID: "w-1", Summary: "a"}}})
	works = Apply(works, api.Event{Type: "created", Work: &api.Work{ID: "w-1", Summary: "a"}}) // already there
	works = Apply(works, api.Event{Type: "created", Work: &api.Work{ID: "w-2", Summary: "b"}})
	works = Apply(works, api.Event{Type: "updated", Work: &api.Work{ID: "w-1", Summary: "a2"}})
	works = Apply(works, api.Event{Type: "status", ID: "w-2", Status: api.StatusWorking})
	if len(works) != 2 || works[0].Summary != "a2" || works[1].Status != api.StatusWorking {
		t.Fatalf("works = %+v", works)
	}
	if works = Apply(works, api.Event{Type: "removed", ID: "w-1"}); len(works) != 1 || works[0].ID != "w-2" {
		t.Fatalf("after remove: %+v", works)
	}
	if got := Truncate("Speed up the login page", 10); got != "Speed up …" {
		t.Fatalf("Truncate = %q", got)
	}
}

// Each work is a card: a heavy border when it needs the user, a double one
// when selected, its summary cut at five lines with …, its status in words,
// and no line wider than the rail.
func TestCards(t *testing.T) {
	long := strings.Repeat("look at the terraform PRs and see which ones still need a review ", 4)
	m := model{width: 34, current: "w-1", cursor: 1, works: []api.Work{
		{ID: "w-1", Summary: long, Status: api.StatusWorking},
		{ID: "w-2", Summary: "Fix the PIN OTP", Status: api.StatusIdle},
		{ID: "w-3", Summary: "Rekey git-crypt", Status: api.StatusNeedsInput, StatusDetail: "asks permission: Bash"},
	}}
	view := m.View()
	plain := ansi.Strip(view)
	for _, line := range strings.Split(view, "\n") {
		if w := lipgloss.Width(line); w > 34 {
			t.Fatalf("line is %d cells wide, rail is 34:\n%s", w, ansi.Strip(line))
		}
	}
	for _, want := range []string{"▸ look", "…", "✻ working", "╔", "● done", "┏", "? asks permission: Bash"} {
		if !strings.Contains(plain, want) {
			t.Fatalf("%q missing from the rail:\n%s", want, plain)
		}
	}
	card := ansi.Strip(Card(m.works[0], 34, false, true, ""))
	if n := strings.Count(card, "\n") + 1; n != 2+summaryLines+1 {
		t.Fatalf("long summary card is %d lines, want %d:\n%s", n, 2+summaryLines+1, card)
	}
}

// With more cards than fit, the selected one is still drawn, with markers
// for what is out of view.
func TestRailScrollsToTheCursor(t *testing.T) {
	m := model{width: 34, height: 20}
	for i := range 10 {
		m.works = append(m.works, api.Work{ID: fmt.Sprintf("w-%d", i), Summary: fmt.Sprintf("work number %d", i), Status: api.StatusIdle})
	}
	m.cursor = 9
	plain := ansi.Strip(m.View())
	if !strings.Contains(plain, "work number 9") || !strings.Contains(plain, "↑") || strings.Contains(plain, "work number 0") {
		t.Fatalf("cursor card not scrolled into view:\n%s", plain)
	}
	if n := strings.Count(plain, "\n") + 1; n > 20 {
		t.Fatalf("rail drew %d lines in a 20-line pane", n)
	}
}

// A work whose PRs are all merged or closed says it's ready to complete,
// unless it needs the user; one with an open PR, or none, doesn't.
func TestReadyToComplete(t *testing.T) {
	repo := func(states ...string) []api.WorkRepo {
		r := api.WorkRepo{Name: "tb"}
		for i, s := range states {
			r.PRs = append(r.PRs, api.PR{Number: i + 1, State: s})
		}
		return []api.WorkRepo{r}
	}
	for _, tc := range []struct {
		w    api.Work
		want string
	}{
		{api.Work{Status: api.StatusIdle, Repos: repo("MERGED", "CLOSED")}, "✓ ready to complete"},
		{api.Work{Status: api.StatusNeedsInput, Repos: repo("MERGED")}, "? needs you"},
		{api.Work{Status: api.StatusIdle, Repos: repo("MERGED", "OPEN")}, "● done"},
		{api.Work{Status: api.StatusIdle}, "● done"},
	} {
		if got := Label(tc.w); got != tc.want {
			t.Errorf("Label(%+v) = %q, want %q", tc.w.Repos, got, tc.want)
		}
	}
}

// A queued work spun off from another says so, and where it came from.
func TestQueuedCard(t *testing.T) {
	m := model{width: 34, works: []api.Work{
		{ID: "w-1", Summary: "Lock down Parameter Store", Status: api.StatusIdle},
		{ID: "w-2", Summary: "Audit the other roles", Status: api.StatusQueued, ParentID: "w-1"},
	}}
	plain := ansi.Strip(m.View())
	for _, want := range []string{"▷ queued", "from: Lock down Parameter"} {
		if !strings.Contains(plain, want) {
			t.Fatalf("%q missing:\n%s", want, plain)
		}
	}
}

// The work on screen is a filled card with a heavy border, the cursor on
// another card has a white double border, and the rest are thin, even when
// every card needs the user.
func TestCardShowsWhichWorkIsOnScreen(t *testing.T) {
	lipgloss.SetColorProfile(termenv.ANSI256)
	t.Cleanup(func() { lipgloss.SetColorProfile(termenv.Ascii) })
	w := api.Work{ID: "w-1", Summary: "Drive the security PRs to merge", Status: api.StatusNeedsInput, StatusDetail: "waiting for your reply"}
	shown := Card(w, 34, true, true, "")
	cursor := Card(w, 34, true, false, "")
	other := Card(w, 34, false, false, "")
	if !strings.HasPrefix(ansi.Strip(shown), "┏") || !strings.Contains(shown, "48;5;236") {
		t.Fatalf("the work on screen isn't a filled card with a heavy border:\n%s", shown)
	}
	if !strings.HasPrefix(ansi.Strip(cursor), "╔") {
		t.Fatalf("the cursor's card isn't double:\n%s", ansi.Strip(cursor))
	}
	if !strings.HasPrefix(ansi.Strip(other), "╭") || strings.Contains(other, "48;5;236") {
		t.Fatalf("another card isn't thin and plain:\n%s", ansi.Strip(other))
	}
	for _, line := range strings.Split(shown, "\n") {
		if lipgloss.Width(line) != 34 {
			t.Fatalf("a line of the filled card is %d cells, want 34", lipgloss.Width(line))
		}
	}
}
