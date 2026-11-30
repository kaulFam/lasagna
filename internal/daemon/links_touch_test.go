package daemon_test

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/vaibhavkaul/lasagna/internal/api"
	"github.com/vaibhavkaul/lasagna/internal/daemon"
)

// The PRs and tickets an agent changes join its work without being asked;
// reads don't, and touching one twice links it once.
func TestTouchedPRsAndTicketsAreLinked(t *testing.T) {
	c, _, srv := startServer(t)
	w, err := c.Create(api.CreateWork{Summary: "Speed up login", Command: "sh"})
	if err != nil {
		t.Fatal(err)
	}
	cwd := t.TempDir()
	post := func(tool string, input map[string]any) {
		t.Helper()
		if err := srv.Hook(api.Hook{Work: w.ID, Event: "PostToolUse", Payload: map[string]any{
			"tool_name": tool, "tool_input": input, "tool_response": map[string]any{"stdout": ""}, "cwd": cwd}}); err != nil {
			t.Fatal(err)
		}
	}
	bash := func(cmd string) map[string]any { return map[string]any{"command": cmd} }

	post("Bash", bash("gh pr merge 5 -R acme/infra --squash")) // named outright
	post("Bash", bash("gh pr comment 123 --body 'fixed'"))     // number: gh looks it up
	post("Bash", bash("git push origin B2B-7-login"))          // pushed branch with an open PR
	post("Bash", bash("git push origin no-pr-branch"))         // pushed, but no PR: nothing
	post("Bash", bash("gh pr view 77 --json state"))           // a read: nothing
	post("Bash", bash("acli jira workitem transition --key B2B-1 --status Done"))
	post("mcp__claude_ai_Atlassian_MCP__getJiraIssue", map[string]any{"issueIdOrKey": "B2B-404"}) // a read
	post("Bash", bash("gh pr merge 5 -R acme/infra"))                                             // again: no duplicate

	want := []string{"https://github.com/acme/infra/pull/5", "https://github.com/acme/tb/pull/123", "https://github.com/acme/tb/pull/12"}
	var got api.Work
	for range 200 {
		got, _ = srv.Get(w.ID)
		var urls []string
		for _, p := range got.LinkedPRs {
			urls = append(urls, p.URL)
		}
		if len(got.Tickets) == 1 && allIn(want, urls) && strings.Contains(callsOf(t, srv), "--head no-pr-branch") {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	var urls []string
	for _, p := range got.LinkedPRs {
		urls = append(urls, p.URL)
	}
	slices.Sort(urls)
	slices.Sort(want)
	if !slices.Equal(urls, want) {
		t.Fatalf("linked PRs = %v, want %v", urls, want)
	}
	if len(got.Tickets) != 1 || got.Tickets[0].Key != "B2B-1" {
		t.Fatalf("tickets = %+v, want only B2B-1", got.Tickets)
	}
	if strings.Contains(callsOf(t, srv), "pr view 77") {
		t.Fatal("a gh pr view was looked up as a touch")
	}
}

func allIn(want, got []string) bool {
	for _, w := range want {
		if !slices.Contains(got, w) {
			return false
		}
	}
	return true
}

func callsOf(t *testing.T, srv *daemon.Server) string {
	t.Helper()
	b, _ := os.ReadFile(filepath.Join(srv.StateDir, "calls"))
	return string(b)
}
