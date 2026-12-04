package rail

import (
	"fmt"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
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
	for _, want := range []string{"▸ look", "…", "✻ working", "╔", "● done", "┏", "? approval: Bash"} {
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
	w := api.Work{ID: "w-1", Summary: "Drive the security PRs to merge", Status: api.StatusNeedsInput, StatusDetail: "asked you something"}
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

// rowsOf finds the screen lines each card takes, by asking cardAt about
// every line, so the test clicks where the card is drawn.
func rowsOf(m model, card int) []int {
	var rows []int
	for y := 0; y < 200; y++ {
		if i, ok := m.cardAt(y); ok && i == card {
			rows = append(rows, y)
		}
	}
	return rows
}

// A click on a card switches to that work, as Enter does; the wheel moves
// the cursor; and in a rail scrolled past its first cards, a click still
// lands on the card drawn there.
func TestClickAndWheel(t *testing.T) {
	var works []api.Work
	for i := 1; i <= 8; i++ {
		works = append(works, api.Work{ID: fmt.Sprintf("w-%d", i), Session: fmt.Sprintf("w-%d", i),
			Summary: fmt.Sprintf("Work number %d", i), Status: api.StatusIdle})
	}
	var shown []string
	m := model{width: 34, height: 22, works: works, open: func(w api.Work) error { shown = append(shown, w.ID); return nil }}
	rows := rowsOf(m, 1)
	if len(rows) == 0 {
		t.Fatalf("card 2 isn't on screen:\n%s", m.View())
	}
	// Check the rows against the drawing itself, not just cardAt: card 2's
	// summary is on one of the lines cardAt gives for it, and on no other.
	drawn := func(m model, card int, text string) {
		t.Helper()
		lines := strings.Split(ansi.Strip(m.View()), "\n")
		found := false
		for _, y := range rowsOf(m, card) {
			found = found || strings.Contains(lines[y], text)
		}
		if !found {
			t.Fatalf("%q isn't on the lines cardAt gives for card %d:\n%s", text, card+1, strings.Join(lines, "\n"))
		}
	}
	drawn(m, 1, "Work number 2")
	click := func(y int) {
		next, _ := m.Update(tea.MouseMsg{X: 5, Y: y, Button: tea.MouseButtonLeft, Action: tea.MouseActionPress})
		m = next.(model)
	}
	click(rows[len(rows)/2])
	if m.cursor != 1 || len(shown) != 1 || shown[0] != "w-2" {
		t.Fatalf("click on card 2: cursor %d, shown %v", m.cursor, shown)
	}
	click(0) // the header
	if len(shown) != 1 {
		t.Fatalf("a click on the header showed a work: %v", shown)
	}
	for range 5 {
		next, _ := m.Update(tea.MouseMsg{Button: tea.MouseButtonWheelDown, Action: tea.MouseActionPress})
		m = next.(model)
	}
	if m.cursor != 6 {
		t.Fatalf("cursor after 5 wheel steps down from 1 = %d, want 6", m.cursor)
	}
	// Scrolled now: the first cards are off screen, card 7 is on it.
	if len(rowsOf(m, 0)) != 0 {
		t.Fatalf("card 1 should be scrolled off:\n%s", ansi.Strip(m.View()))
	}
	rows = rowsOf(m, 5)
	if len(rows) == 0 {
		t.Fatalf("card 6 isn't on screen:\n%s", ansi.Strip(m.View()))
	}
	drawn(m, 5, "Work number 6")
	click(rows[0])
	if m.cursor != 5 || shown[len(shown)-1] != "w-6" {
		t.Fatalf("click on card 6 in a scrolled rail: cursor %d, shown %v", m.cursor, shown)
	}
}

// The header says when the web UI is on for other devices, and w is in the help.
func TestRailShowsWeb(t *testing.T) {
	var m tea.Model = model{width: 40, height: 30}
	if v := m.View(); strings.Contains(v, "web ●") || !strings.Contains(v, "w web") {
		t.Fatalf("off:\n%s", v)
	}
	m, _ = m.Update(eventMsg(api.Event{Type: "web", Status: "on"}))
	if v := m.View(); !strings.Contains(v, "web ●") {
		t.Fatalf("on:\n%s", v)
	}
	m, _ = m.Update(eventMsg(api.Event{Type: "web", Status: "off"}))
	if v := m.View(); strings.Contains(v, "web ●") {
		t.Fatalf("off again:\n%s", v)
	}
}

// Another machine's work shows whose it is and opens like a local one;
// while that machine is offline it greys out and Enter only shows its
// details.
func TestRemoteCard(t *testing.T) {
	var popped [][]string
	var shown []string
	m := model{width: 34, height: 30, works: []api.Work{
		{ID: "w-1", Summary: "Here", Status: api.StatusIdle},
		{ID: "mini:w-1", Node: "mini", Summary: "There", Status: api.StatusWorking},
	}, cursor: 1,
		open:  func(w api.Work) error { shown = append(shown, w.ID); return nil },
		popup: func(_ int, args ...string) { popped = append(popped, args) }}
	plain := ansi.Strip(m.View())
	if !strings.Contains(plain, "✻ working ⇢ mini") {
		t.Fatalf("no node badge:\n%s", plain)
	}
	next, _ := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = next.(model)
	if len(shown) != 1 || shown[0] != "mini:w-1" || len(popped) != 0 {
		t.Fatalf("enter on a connected remote work: shown %v, popups %v", shown, popped)
	}
	m.works[1].Offline = true
	if plain := ansi.Strip(m.View()); !strings.Contains(plain, "○ offline ⇢ mini") {
		t.Fatalf("offline card:\n%s", plain)
	}
	next, _ = m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = next.(model)
	if len(shown) != 1 || len(popped) != 1 || strings.Join(popped[0], " ") != "workpane mini:w-1" {
		t.Fatalf("enter on an offline remote work: shown %v, popups %v", shown, popped)
	}
	if !strings.Contains(m.err, "mini is offline") {
		t.Fatalf("message %q", m.err)
	}
}

// f fits the window to this terminal and says so until the next key.
func TestRailFit(t *testing.T) {
	fits := 0
	var m tea.Model = model{width: 34, height: 20, fit: func() error { fits++; return nil }}
	m, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("f")})
	if fits != 1 || !strings.Contains(m.View(), "fitted to this screen") {
		t.Fatalf("fits = %d, view:\n%s", fits, m.View())
	}
	m, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("j")})
	if strings.Contains(m.View(), "fitted to this screen") {
		t.Fatal("the note stayed after the next key")
	}
}

// The rail and the work pane (which folds events with Apply) skip event
// types they don't know, such as a work's chat and dialogs, leaving the
// works as they were.
func TestApplySkipsUnknownEvents(t *testing.T) {
	works := []api.Work{{ID: "w-1", Status: api.StatusWorking, StatusDetail: ""}}
	for _, ev := range []api.Event{
		{Type: "chat", ID: "w-1", Items: []api.ChatItem{{ID: "u1", Kind: api.ChatUser, Text: "hi"}}},
		{Type: "prompt", ID: "w-1", Prompt: &api.Prompt{Kind: api.PromptPermission, Tool: "Bash"}},
		{Type: "prompt", ID: "w-1"},
		{Type: "something-later", ID: "w-1", Status: api.StatusEnded},
	} {
		got := Apply(append([]api.Work{}, works...), ev)
		if len(got) != 1 || got[0].ID != "w-1" || got[0].Status != api.StatusWorking {
			t.Fatalf("after a %s event: %+v", ev.Type, got)
		}
	}
}

// Pinned works come first, and the cursor stays on its work when a pin
// moves it.
func TestPinnedFirst(t *testing.T) {
	works := []api.Work{{ID: "w-1"}, {ID: "w-2", Pinned: true}, {ID: "w-3"}, {ID: "w-4", Pinned: true}}
	var ids []string
	for _, w := range Pinned(works) {
		ids = append(ids, w.ID)
	}
	if got := strings.Join(ids, " "); got != "w-2 w-4 w-1 w-3" {
		t.Fatalf("order %s", got)
	}
	m := model{works: []api.Work{{ID: "w-1"}, {ID: "w-2"}, {ID: "w-3"}}, cursor: 2}
	next, _ := m.Update(eventMsg(api.Event{Type: "updated", Work: &api.Work{ID: "w-3", Pinned: true}}))
	m = next.(model)
	if m.shown()[0].ID != "w-3" || m.cursor != 0 {
		t.Fatalf("works %v, cursor %d", m.shown(), m.cursor)
	}
	if card := Card(m.shown()[0], 40, false, false, ""); !strings.Contains(card, "pinned") {
		t.Fatalf("card doesn't say pinned:\n%s", card)
	}
	// A status too long for the word still shows the pin.
	queued := api.Work{ID: "w-5", Summary: "Audit the api rate limits", Status: api.StatusQueued, Pinned: true}
	if card := ansi.Strip(Card(queued, 34, false, false, "")); !strings.Contains(card, "⇡") {
		t.Fatalf("queued card hides its pin:\n%s", card)
	}
}

// The rail keeps the daemon's order, pinned works first: a status change
// moves nothing, and an unpinned work goes back to where it was made.
func TestOrderIsStable(t *testing.T) {
	order := func(m model) string {
		var ids []string
		for _, w := range m.shown() {
			ids = append(ids, w.ID)
		}
		return strings.Join(ids, " ")
	}
	step := func(m model, ev api.Event) model {
		next, _ := m.Update(eventMsg(ev))
		return next.(model)
	}
	m := step(model{}, api.Event{Type: "snapshot", Works: []api.Work{{ID: "w-1"}, {ID: "w-2"}, {ID: "w-3"}}})
	m = step(m, api.Event{Type: "status", ID: "w-3", Status: api.StatusNeedsInput})
	m = step(m, api.Event{Type: "updated", Work: &api.Work{ID: "w-3", Pinned: true}})
	if got := order(m); got != "w-3 w-1 w-2" {
		t.Fatalf("pinned: %s", got)
	}
	m = step(m, api.Event{Type: "updated", Work: &api.Work{ID: "w-3"}})
	if got := order(m); got != "w-1 w-2 w-3" {
		t.Fatalf("unpinned: %s", got)
	}
}

// A work that builds on a box says so on its card, and what the box is
// doing for it as "box" events say: waking it, or running its commands.
func TestCardShowsItsBuildBox(t *testing.T) {
	box := &api.BuildBox{Provider: "daytona", ID: "bx-1", Name: "crispy-rigatoni"}
	var m tea.Model = model{width: 40, works: []api.Work{
		{ID: "w-1", Summary: "Retry failed invoices", Status: api.StatusWorking, BuildBox: box},
		{ID: "w-2", Summary: "Fix the PIN OTP", Status: api.StatusIdle},
	}}
	if plain := ansi.Strip(m.View()); !strings.Contains(plain, "▣ builds on crispy-rigatoni") || strings.Count(plain, "▣") != 1 {
		t.Fatalf("no box line, or one on the wrong card:\n%s", plain)
	}
	for _, tc := range []struct {
		a    api.BoxActivity
		want string
	}{
		{api.BoxActivity{Box: "crispy-rigatoni", Waking: true}, "▣ waking crispy-rigatoni…"},
		{api.BoxActivity{Box: "crispy-rigatoni", Running: 2}, "▣ building on crispy-rigatoni · 2"},
		{api.BoxActivity{Box: "crispy-rigatoni"}, "▣ builds on crispy-rigatoni"},
	} {
		m, _ = m.Update(eventMsg(api.Event{Type: "box", ID: "w-1", BoxActivity: &tc.a}))
		if plain := ansi.Strip(m.View()); !strings.Contains(plain, tc.want) {
			t.Fatalf("%+v: %q missing:\n%s", tc.a, tc.want, plain)
		}
	}
}

// / searches the rail as it's typed; enter keeps the search, esc drops it.
func TestRailSearch(t *testing.T) {
	var m tea.Model = model{width: 40, height: 40, works: []api.Work{
		{ID: "w-1", Summary: "Retry failed invoices", Status: api.StatusIdle, Tickets: []api.Ticket{{Key: "BIL-77"}}},
		{ID: "w-2", Summary: "Fix the PIN OTP", Status: api.StatusIdle},
	}}
	for _, k := range []string{"/", "b", "i", "l"} {
		m, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(k)})
	}
	m, _ = m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	plain := ansi.Strip(m.View())
	if !strings.Contains(plain, "Retry failed") || strings.Contains(plain, "PIN OTP") || !strings.Contains(plain, "/bil · esc clears") {
		t.Fatalf("search by ticket:\n%s", plain)
	}
	m, _ = m.Update(tea.KeyMsg{Type: tea.KeyEsc})
	if plain := ansi.Strip(m.View()); !strings.Contains(plain, "PIN OTP") {
		t.Fatalf("esc didn't clear the search:\n%s", plain)
	}
}

// p pins the work under the cursor, or unpins it, and says which.
func TestRailPin(t *testing.T) {
	var got []string
	pin := func(id string, pinned bool) error { got = append(got, fmt.Sprintf("%s %v", id, pinned)); return nil }
	var m tea.Model = model{width: 34, height: 20, pin: pin, works: []api.Work{{ID: "w-1", Summary: "Speed up login", Status: api.StatusIdle}}}
	m, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("p")})
	if len(got) != 1 || got[0] != "w-1 true" || !strings.Contains(m.View(), "pinned to the top") {
		t.Fatalf("pins = %v, view:\n%s", got, m.View())
	}
	mm := m.(model)
	mm.works[0].Pinned = true
	m, _ = tea.Model(mm).Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("p")})
	if len(got) != 2 || got[1] != "w-1 false" {
		t.Fatalf("pins = %v", got)
	}
}

// A waiting work's card says what it wants in the Mac app's words, and
// the header counts the works waiting.
func TestNeedsWords(t *testing.T) {
	m := model{width: 40, works: []api.Work{
		{ID: "w-1", Status: api.StatusNeedsInput}, {ID: "w-2", Status: api.StatusIdle},
		{ID: "mini:w-3", Node: "mini", Offline: true, Status: api.StatusNeedsInput},
	}}
	if head := ansi.Strip(m.layout().head); !strings.Contains(head, "1 waiting") {
		t.Fatalf("header: %q", head)
	}
	for detail, want := range map[string]string{
		"asks permission: Bash":              "? approval: Bash",
		"needs your OK: create ticket in AP": "? approval: create ticket in AP",
		"has a question for you":             "? asked a question",
		"asked you something":                "? asked you something",
		"needs your answer":                  "? needs your answer",
		"":                                   "? needs you",
	} {
		if got := Label(api.Work{Status: api.StatusNeedsInput, StatusDetail: detail}); got != want {
			t.Errorf("%q: got %q, want %q", detail, got, want)
		}
	}
}

// A theme other than Lasagna draws the rail in the 16 colours each
// viewer's terminal takes from the theme's palette, and Lasagna's comes
// back unchanged.
func TestCardFollowsTheTheme(t *testing.T) {
	lipgloss.SetColorProfile(termenv.ANSI256)
	t.Cleanup(func() { lipgloss.SetColorProfile(termenv.Ascii); ApplyTheme("lasagna") })
	w := api.Work{ID: "w-1", Summary: "Retry failed invoice webhooks", Status: api.StatusWorking}
	ApplyTheme("Solarized")
	for _, card := range []string{Card(w, 34, true, true, ""), Card(w, 34, true, false, "")} {
		if strings.Contains(card, "38;5;") || strings.Contains(card, "48;5;") {
			t.Fatalf("a themed card uses 256 colours:\n%q", card)
		}
	}
	ApplyTheme("lasagna")
	if shown := Card(w, 34, true, true, ""); !strings.Contains(shown, "48;5;236") || !strings.Contains(shown, "38;5;214") {
		t.Fatalf("Lasagna's card changed:\n%q", shown)
	}
}

// W opens the Workflows popup, and a workflow's notice shows until the
// next key.
func TestWorkflowsKeyAndNotice(t *testing.T) {
	var popped [][]string
	m := model{works: []api.Work{{ID: "w-1", Summary: "Here"}},
		popup: func(_ int, args ...string) { popped = append(popped, args) }}
	next, _ := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("W")})
	m = next.(model)
	if len(popped) != 1 || strings.Join(popped[0], " ") != "dialog workflows" {
		t.Fatalf("popups %v", popped)
	}
	next, _ = m.Update(eventMsg(api.Event{Type: "notify", ID: "w-1", Notice: &api.Notice{Title: "Codex review", Body: "3 findings on api #815"}}))
	m = next.(model)
	if plain := ansi.Strip(m.View()); !strings.Contains(plain, "Codex review: 3 findings") {
		t.Fatalf("no notice:\n%s", plain)
	}
}

// T opens the Teammates popup.
func TestTeammatesKey(t *testing.T) {
	var popped [][]string
	m := model{works: []api.Work{{ID: "w-1", Summary: "Here"}},
		popup: func(_ int, args ...string) { popped = append(popped, args) }}
	m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("T")})
	if len(popped) != 1 || strings.Join(popped[0], " ") != "dialog teammates" {
		t.Fatalf("popups %v", popped)
	}
}
