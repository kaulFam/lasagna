package workpane

import (
	"fmt"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"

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
	for _, want := range []string{"Speed up login", "B2B-1", "In Progress", "Login is slow", "tb", "B2B-1-speed-up-login", "tb\n    ✓ #7", "✓", "approved"} {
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

// A waiting approval shows on top and takes the cursor first; y and n
// answer the one selected.
func TestApprovalsAnsweredWithYAndN(t *testing.T) {
	w := api.Work{ID: "w-1", Summary: "Speed up login", Status: api.StatusNeedsInput,
		Tickets: []api.Ticket{{Key: "B2B-1", Status: "To Do"}},
		Approvals: []api.Approval{
			{ID: "a-1", Work: "w-1", Kind: api.ApprovalTicket, Summary: `Create a Story in B2B: "Login is slow"`},
			{ID: "a-2", Work: "w-1", Kind: api.ApprovalPR, Summary: `Open a PR in tb from B2B-1-x: "B2B-1 Speed up"`},
		}}
	var answers []string
	var m tea.Model = Model{id: "w-1", width: 60, decide: func(id string, ok bool) error {
		answers = append(answers, fmt.Sprintf("%s=%v", id, ok))
		return nil
	}}
	m, _ = m.Update(eventMsg(api.Event{Type: "snapshot", Works: []api.Work{w}}))
	view := m.View()
	if i, j := strings.Index(view, "Needs your OK"), strings.Index(view, "Tickets"); i < 0 || j < i {
		t.Fatalf("approvals not above the tickets:\n%s", view)
	}
	for _, want := range []string{`Create a Story in B2B: "Login is slow"`, "Open a PR in tb", "y approve · n decline"} {
		if !strings.Contains(view, want) {
			t.Fatalf("view lacks %q:\n%s", want, view)
		}
	}
	m, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("y")})
	m, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("j")})
	m, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("n")})
	if got := strings.Join(answers, " "); got != "a-1=true a-2=false" {
		t.Fatalf("answers = %s", got)
	}
}

// Long items wrap to at most two lines under their text, the second cut
// with …; no line is wider than the pane; j still moves one item.
func TestItemsWrapToTwoLines(t *testing.T) {
	long := "[PLAT-5882] Deny Parameter Store reads for the platform role in every account except the shared services one, and log the denials"
	w := api.Work{ID: "w-1", Summary: "Lock down Parameter Store", Status: api.StatusIdle,
		Repos: []api.WorkRepo{{Name: "terraform", Branch: "PLAT-5882",
			PRs: []api.PR{{Number: 6948, State: "OPEN", Title: long, URL: "https://g/6948"}}}},
		Links: []api.Link{{N: 1, Kind: api.LinkWiki, Title: long, URL: "https://w/1"}}}
	var m tea.Model = Model{id: "w-1", width: 46}
	m, _ = m.Update(eventMsg(api.Event{Type: "snapshot", Works: []api.Work{w}}))
	view := m.View()
	for _, line := range strings.Split(view, "\n") {
		if lw := lipgloss.Width(line); lw > 46 {
			t.Fatalf("line is %d cells wide, pane is 46:\n%s", lw, ansi.Strip(line))
		}
	}
	plain := ansi.Strip(view)
	for _, start := range []string{"· #6948", "≡ [PLAT-5882]"} {
		i := strings.Index(plain, start)
		if i < 0 {
			t.Fatalf("%q missing:\n%s", start, plain)
		}
		rest := strings.SplitN(plain[i:], "\n", 4)
		if !strings.HasSuffix(strings.TrimSpace(rest[1]), "…") || !strings.HasPrefix(rest[1], "    ") {
			t.Fatalf("item starting %q isn't two indented lines ending with …:\n%s", start, strings.Join(rest[:3], "\n"))
		}
	}
	m, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("j")})
	if got := m.(Model).cursor; got != 1 {
		t.Fatalf("cursor after j = %d, want 1 (the doc)", got)
	}
}

// A spun-off work shows its handoff; Related lists its parent and children,
// and Enter on a queued child asks before starting and showing it.
func TestRelatedWorks(t *testing.T) {
	parent := api.Work{ID: "w-1", Summary: "Lock down Parameter Store", Status: api.StatusIdle}
	child := api.Work{ID: "w-2", Summary: "Audit the other roles", Status: api.StatusQueued, ParentID: "w-1", Handoff: "Start with infra/iam.tf"}
	var started []string
	var m tea.Model = Model{id: "w-1", width: 46, switchTo: func(id string, start bool) error {
		if start {
			started = append(started, id)
		}
		return nil
	}}
	m, _ = m.Update(eventMsg(api.Event{Type: "snapshot", Works: []api.Work{parent, child}}))
	plain := ansi.Strip(m.View())
	if !strings.Contains(plain, "Related") || !strings.Contains(plain, "↳ Audit the other roles ▷ queued") {
		t.Fatalf("no related child:\n%s", plain)
	}
	m, _ = m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if !strings.Contains(ansi.Strip(m.View()), "start this work and show it? y/n") || len(started) != 0 {
		t.Fatalf("Enter didn't ask first (started %v)", started)
	}
	m, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("y")})
	if len(started) != 1 || started[0] != "w-2" {
		t.Fatalf("started = %v, want w-2", started)
	}

	var c tea.Model = Model{id: "w-2", width: 46}
	c, _ = c.Update(eventMsg(api.Event{Type: "snapshot", Works: []api.Work{parent, child}}))
	plain = ansi.Strip(c.View())
	if !strings.Contains(plain, "handoff: Start with infra/iam.tf") || !strings.Contains(plain, "from Lock down Parameter Store") {
		t.Fatalf("child pane lacks its handoff or parent:\n%s", plain)
	}
}

// Merged and closed PRs read as done and sort last; the ones that need you
// come first, the header counts them, and the cursor follows the drawn order.
func TestPRsShowTheirState(t *testing.T) {
	w := api.Work{ID: "w-1", Summary: "Lock down Parameter Store", Status: api.StatusIdle,
		Repos: []api.WorkRepo{{Name: "terraform", PRs: []api.PR{
			{Number: 1, Title: "Deny reads", State: "MERGED", CI: "passing", Review: "APPROVED", URL: "https://github.com/o/terraform/pull/1"},
			{Number: 2, Title: "Pin the workflows", State: "OPEN", CI: "passing", Review: "REVIEW_REQUIRED", URL: "https://github.com/o/terraform/pull/2"},
		}}},
		LinkedPRs: []api.PR{
			{Repo: "o/appian", Number: 3, Title: "Verify mise", State: "OPEN", CI: "failing", URL: "https://github.com/o/appian/pull/3"},
			{Repo: "o/web", Number: 4, Title: "Old idea", State: "CLOSED", URL: "https://github.com/o/web/pull/4"},
		}}
	var m tea.Model = Model{id: "w-1", width: 60}
	m, _ = m.Update(eventMsg(api.Event{Type: "snapshot", Works: []api.Work{w}}))
	view := ansi.Strip(m.View())
	if !strings.Contains(view, "PRs  2 open · 1 merged · 1 closed") {
		t.Fatalf("no counts in the header:\n%s", view)
	}
	// Grouped by repo, repos ordered by their most urgent PR: appian (a
	// failing PR), terraform (an open one, then its merged one), web (closed).
	order := []string{"  appian\n", "#3", "  terraform\n", "#2", "merged #1", "  web\n", "closed #4"}
	prs := view[strings.Index(view, "PRs  "):]
	at := -1
	for _, s := range order {
		i := strings.Index(prs, s)
		if i < at {
			t.Fatalf("%q out of order:\n%s", s, view)
		}
		at = i
	}
	if strings.Contains(view, "#1 · approved") || strings.Contains(view, "terraform #2") {
		t.Fatalf("a merged PR still shows its review:\n%s", view)
	}
	ls := links(w)
	if ls[0].url != "https://github.com/o/appian/pull/3" || !ls[0].pr || ls[2].url != "https://github.com/o/terraform/pull/1" {
		t.Fatalf("links not in drawn order: %+v", ls)
	}
}

// A work pane shorter than its content draws no more lines than it has,
// keeps the key help, scrolls to keep the selected item in view, and
// clears the screen when it's resized.
func TestShortPaneScrollsAndFits(t *testing.T) {
	var prs []api.PR
	for i := 1; i <= 12; i++ {
		prs = append(prs, api.PR{Repo: "o/r", Number: i, Title: fmt.Sprintf("change number %d", i), State: "OPEN", URL: fmt.Sprintf("https://github.com/o/r/pull/%d", i)})
	}
	w := api.Work{ID: "w-1", Summary: "Many PRs", Status: api.StatusIdle, LinkedPRs: prs}
	var m tea.Model = Model{id: "w-1"}
	m, cmd := m.Update(tea.WindowSizeMsg{Width: 46, Height: 20})
	if cmd == nil {
		t.Fatal("a resize didn't clear the screen")
	}
	m, _ = m.Update(eventMsg(api.Event{Type: "snapshot", Works: []api.Work{w}}))
	for range 11 {
		m, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("j")})
	}
	view := ansi.Strip(m.View())
	if n := len(strings.Split(view, "\n")); n > 20 {
		t.Fatalf("view is %d lines in a 20-line pane:\n%s", n, view)
	}
	if !strings.Contains(view, "#12") || !strings.Contains(view, "↑ more") || !strings.Contains(view, "x complete") {
		t.Fatalf("selected PR, scroll marker or key help missing:\n%s", view)
	}
}

// A click selects an item, a click on the selected item opens it, and the
// wheel moves the selection; in a scrolled pane a click still lands on the
// item drawn there.
func TestClickAndWheel(t *testing.T) {
	var prs []api.PR
	for i := 1; i <= 12; i++ {
		prs = append(prs, api.PR{Repo: "o/r", Number: i, Title: fmt.Sprintf("change number %d", i), State: "OPEN", URL: fmt.Sprintf("https://github.com/o/r/pull/%d", i)})
	}
	w := api.Work{ID: "w-1", Summary: "Many PRs", Status: api.StatusIdle, LinkedPRs: prs}
	var opened []string
	var m tea.Model = Model{id: "w-1", width: 46, height: 20, openURL: func(u string) { opened = append(opened, u) }}
	m, _ = m.Update(eventMsg(api.Event{Type: "snapshot", Works: []api.Work{w}}))
	// rowOf is the first screen line whose drawn text holds want.
	rowOf := func(want string) int {
		t.Helper()
		for y, line := range strings.Split(ansi.Strip(m.View()), "\n") {
			if strings.Contains(line, want) {
				return y
			}
		}
		t.Fatalf("%q not on screen:\n%s", want, ansi.Strip(m.View()))
		return -1
	}
	click := func(y int) {
		m, _ = m.Update(tea.MouseMsg{X: 6, Y: y, Button: tea.MouseButtonLeft, Action: tea.MouseActionPress})
	}
	click(rowOf("#3 "))
	if got := m.(Model).cursor; got != 2 || len(opened) != 0 {
		t.Fatalf("first click on #3: cursor %d, opened %v", got, opened)
	}
	click(rowOf("#3 "))
	if len(opened) != 1 || opened[0] != "https://github.com/o/r/pull/3" {
		t.Fatalf("second click on #3 opened %v", opened)
	}
	click(0) // the "Work w-1" header
	if got := m.(Model).cursor; got != 2 {
		t.Fatalf("a click on the header moved the cursor to %d", got)
	}
	for range 8 {
		m, _ = m.Update(tea.MouseMsg{Button: tea.MouseButtonWheelDown, Action: tea.MouseActionPress})
	}
	if got := m.(Model).cursor; got != 10 {
		t.Fatalf("cursor after 8 wheel steps down from 2 = %d, want 10", got)
	}
	// Scrolled now: a click on #9, drawn under the "↑ more" marker, picks #9.
	if !strings.Contains(ansi.Strip(m.View()), "↑ more") {
		t.Fatalf("pane didn't scroll:\n%s", ansi.Strip(m.View()))
	}
	click(rowOf("#9 "))
	if got := m.(Model).cursor; got != 8 {
		t.Fatalf("click on #9 in a scrolled pane: cursor %d, want 8", got)
	}
}

// A status the agent reported says how old it is.
func TestReportedTicketStatusShowsAge(t *testing.T) {
	w := api.Work{ID: "w-1", Summary: "Speed up login",
		Tickets: []api.Ticket{{Key: "B2B-1", Status: "In Progress", Checked: time.Now().Add(-2*time.Hour - time.Minute).Unix()}}}
	var m tea.Model = Model{id: "w-1", width: 80}
	m, _ = m.Update(eventMsg(api.Event{Type: "snapshot", Works: []api.Work{w}}))
	if !strings.Contains(m.View(), "B2B-1 In Progress · 2h ago") {
		t.Fatalf("no status age:\n%s", m.View())
	}
}

// The pane shows the agent's model and mode, and each repo's changes, read
// when it hears of the work.
func TestModelModeAndChanges(t *testing.T) {
	w := api.Work{ID: "w-1", Summary: "Retry failed invoices", Status: api.StatusWorking,
		Repos: []api.WorkRepo{{Name: "billing-service", Branch: "BIL-81-retries"}}}
	read := func(id string) agentInfo {
		return agentInfo{
			state: api.AgentState{Model: "claude-opus-5-5", Mode: api.ModeAcceptEdits},
			diff:  map[string]api.RepoDiff{"billing-service": {Repo: "billing-service", Added: 71, Removed: 2, Uncommitted: 2, Unpushed: 1}},
		}
	}
	var m tea.Model = Model{id: "w-1", width: 50, readInfo: read}
	m, cmd := m.Update(eventMsg(api.Event{Type: "snapshot", Works: []api.Work{w}}))
	if cmd == nil {
		t.Fatal("hearing of the work read nothing")
	}
	m, _ = m.Update(cmd())
	view := m.View()
	for _, want := range []string{"Opus 5.5 · accept edits", "Changes +71 −2 · 2 uncommitted · 1 unpushed"} {
		if !strings.Contains(view, want) {
			t.Fatalf("view lacks %q:\n%s", want, view)
		}
	}
}

// A work that builds on a box shows the box and its state, what it's
// doing for the work with the sync's progress, the ports forwarded from it
// (o opens one), and where its recent heavy commands ran; b picks the box.
func TestBuildsOnABox(t *testing.T) {
	w := api.Work{ID: "w-1", Summary: "Retry failed invoices", Status: api.StatusWorking,
		Tickets:  []api.Ticket{{Key: "BIL-77", URL: "https://jira.example/BIL-77"}},
		BuildBox: &api.BuildBox{Provider: "daytona", ID: "bx-1", Name: "crispy-rigatoni"}}
	chat := []api.ChatItem{{ID: "a1", Kind: api.ChatTools, Calls: []api.ChatCall{
		{Tool: "Bash", Summary: "lasagna box exec --work w-1 -- './gradlew test'", Box: "crispy-rigatoni"},
		{Tool: "Bash", Summary: "npm test && git status", Local: "it also ran git"},
	}}}
	read := func(string) agentInfo {
		return agentInfo{boxState: "Ready", ports: []api.BoxPort{{Remote: 3000, Local: 3000}}, cmds: boxCmds(chat)}
	}
	var opened, popped []string
	var m tea.Model = Model{id: "w-1", width: 60, readInfo: read, readNote: func(string) string { return "Syncing api to crispy-rigatoni… 42%" },
		openURL: func(u string) { opened = append(opened, u) },
		popupFn: func(_ int, args ...string) { popped = append(popped, strings.Join(args, " ")) }}
	m, cmd := m.Update(eventMsg(api.Event{Type: "snapshot", Works: []api.Work{w}}))
	m, _ = m.Update(cmd())
	m, cmd = m.Update(eventMsg(api.Event{Type: "box", ID: "w-1", BoxActivity: &api.BoxActivity{Box: "crispy-rigatoni", Waking: true}}))
	m, _ = m.Update(cmd())
	view := ansi.Strip(m.View())
	for _, want := range []string{"Builds", "▣ crispy-rigatoni · Ready", "◌ waking crispy-rigatoni…", "Syncing api to crispy-rigatoni… 42%",
		"⇄ localhost:3000", "▣ ./gradlew test", "⌂ npm test && git status", "on this Mac: it also ran git"} {
		if !strings.Contains(view, want) {
			t.Fatalf("view lacks %q:\n%s", want, view)
		}
	}
	m, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("j")}) // past the ticket, to the port
	m, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("o")})
	m, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("b")})
	if len(opened) != 1 || opened[0] != "http://localhost:3000" || len(popped) != 1 || popped[0] != "dialog box w-1" {
		t.Fatalf("opened %v, popped %v", opened, popped)
	}
}

// A work waiting on one of Claude's own dialogs says to answer it in
// Claude's pane; one waiting on a Lasagna approval doesn't.
func TestNeedsAnswerHint(t *testing.T) {
	for _, tc := range []struct {
		w    api.Work
		hint bool
	}{
		{api.Work{ID: "w-1", Status: api.StatusNeedsInput, StatusDetail: "needs your answer"}, true},
		{api.Work{ID: "w-1", Status: api.StatusNeedsInput, Approvals: []api.Approval{{ID: "a1", Summary: "Open a PR in api"}}}, false},
	} {
		m := Model{id: "w-1", width: 46, works: []api.Work{tc.w}}
		if got := strings.Contains(m.View(), "answer it in Claude's pane"); got != tc.hint {
			t.Errorf("%+v: hint %v, want %v:\n%s", tc.w, got, tc.hint, m.View())
		}
	}
}

// An ask-first workflow shows on its work with what it will do; r runs it
// and s skips it.
func TestWorkflowAsks(t *testing.T) {
	w := api.Work{ID: "w-1", Summary: "BIL-77 rate limit the export", Status: api.StatusIdle,
		WorkflowAsks: []api.WorkflowRun{{ID: "wr-3", RuleName: "Address review comments", Why: "3 new review comments (#815)",
			Plan: []string{`Tell the agent: "Address each review comment"`}}}}
	var got []string
	var m tea.Model = Model{id: "w-1", width: 60, decideRun: func(work, run string, yes bool) error {
		got = append(got, fmt.Sprintf("%s %s %v", work, run, yes))
		return nil
	}}
	m, _ = m.Update(eventMsg(api.Event{Type: "snapshot", Works: []api.Work{w}}))
	view := ansi.Strip(m.View())
	for _, want := range []string{"Workflow wants to run", "Address review comments: 3 new review comments", "will tell the agent", "r run now · s skip"} {
		if !strings.Contains(view, want) {
			t.Fatalf("view lacks %q:\n%s", want, view)
		}
	}
	for _, k := range []string{"r", "s"} {
		m, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(k)})
	}
	if strings.Join(got, ",") != "w-1 wr-3 true,w-1 wr-3 false" {
		t.Fatalf("decided %v", got)
	}
}

// The pane shows the work's latest teammate take: who, on what, and the
// findings with where they are.
func TestTeammateTake(t *testing.T) {
	w := api.Work{ID: "w-1", Summary: "Retry failed invoices", Status: api.StatusIdle}
	read := func(id string) agentInfo {
		return agentInfo{take: latestTake([]api.PreReview{
			{ID: "pr-1", State: api.PreReviewDismissed, Login: "pshah", Name: "Priya Shah"},
			{ID: "pr-2", State: api.PreReviewDone, Login: "dortiz", Name: "Dana Ortiz", Stage: api.TakePR, PR: 815,
				Findings: []api.PreReviewFinding{{ID: "f1", File: "billing/retry.go", Line: 42, Say: "Log the failure before retrying."}}},
		})}
	}
	var m tea.Model = Model{id: "w-1", width: 60, readInfo: read}
	m, cmd := m.Update(eventMsg(api.Event{Type: "snapshot", Works: []api.Work{w}}))
	m, _ = m.Update(cmd())
	view := ansi.Strip(m.View())
	for _, want := range []string{"Dana's take on PR #815", "billing/retry.go:42  Log the failure before retrying."} {
		if !strings.Contains(view, want) {
			t.Fatalf("view lacks %q:\n%s", want, view)
		}
	}
	if strings.Contains(view, "Priya") {
		t.Fatalf("a dismissed take shows:\n%s", view)
	}
}
