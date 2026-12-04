package workflows

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/vaibhavkaul/lasagna/internal/api"
)

func work(prs ...api.PR) api.Work {
	return api.Work{ID: "w-1234", Summary: "BIL-77 rate limit the export",
		Tickets: []api.Ticket{{Key: "BIL-77", Status: "In Progress"}},
		Repos:   []api.WorkRepo{{Name: "api", Branch: "bil-77-rate-limit", PRs: prs}}}
}

// Each change between two polls sets off its trigger, and nothing else.
func TestDiffFindsEachTrigger(t *testing.T) {
	url := "https://github.com/acme/api/pull/815"
	base := api.PR{Number: 815, URL: url, State: "OPEN", Draft: true, CI: "pending", Review: "REVIEW_REQUIRED"}
	step := func(change func(*api.PR)) api.PR { p := base; change(&p); return p }
	cases := []struct {
		name string
		prev api.Work
		cur  api.Work
		want string
	}{
		{"opened", work(), work(base), api.TriggerPROpened},
		{"ready", work(base), work(step(func(p *api.PR) { p.Draft = false })), api.TriggerReadyForReview},
		{"comments", work(base), work(step(func(p *api.PR) { p.Comments = 3 })), api.TriggerReviewComments},
		{"changes", work(base), work(step(func(p *api.PR) { p.Review = "CHANGES_REQUESTED" })), api.TriggerChangesRequested},
		{"approved", work(base), work(step(func(p *api.PR) { p.Review = "APPROVED" })), api.TriggerApproved},
		{"merged", work(base), work(step(func(p *api.PR) { p.State = "MERGED" })), api.TriggerMerged},
		{"closed", work(base), work(step(func(p *api.PR) { p.State = "CLOSED" })), api.TriggerClosed},
		{"failed", work(base), work(step(func(p *api.PR) { p.CI = "failing" })), api.TriggerChecksFailed},
		{"passed", work(base), work(step(func(p *api.PR) { p.CI = "passing" })), api.TriggerChecksPassed},
	}
	for _, c := range cases {
		evs := Diff(Take(c.prev), Take(c.cur))
		if len(evs) != 1 || evs[0].Trigger != c.want {
			t.Errorf("%s: got %+v", c.name, evs)
		}
	}
	if evs := Diff(Take(work(base)), Take(work(base))); len(evs) != 0 {
		t.Errorf("no change fired %+v", evs)
	}

	moved := work()
	moved.Tickets[0].Status = "In Review"
	moved.Tickets = append(moved.Tickets, api.Ticket{Key: "BIL-78", Status: "To Do"})
	evs := Diff(Take(work()), Take(moved))
	if len(evs) != 2 || evs[0].Trigger != api.TriggerTicketStatus || evs[0].Status != "In Review" || evs[1].Trigger != api.TriggerTicketLinked {
		t.Fatalf("tickets: %+v", evs)
	}
	r := api.Workflow{On: true, Trigger: api.WorkflowTrigger{Kind: api.TriggerTicketStatus, Status: "done"}}
	if Matches(r, evs[0], moved, "mac") {
		t.Fatal("a rule waiting for Done fired on In Review")
	}
}

// Rules are checked against the real lists, whatever made them.
func TestValidateRejectsWhatDoesNotExist(t *testing.T) {
	h := Have{Helpers: []string{"codex"}, Repos: []string{"api"}, Machines: []string{"mac"}, Boxes: []string{"big-box"}}
	ok := api.Workflow{Name: "Codex review", Trigger: api.WorkflowTrigger{Kind: api.TriggerPROpened},
		Scope: api.WorkflowScope{Kind: api.ScopeRepo, Value: "api"},
		Actions: []api.WorkflowAction{{Kind: api.ActionReviewHelper, Helper: "codex"}, {Kind: api.ActionBuildBox, Box: "big-box"},
			{Kind: api.ActionBuildBox, Box: api.ThisMac}}}
	if p := Validate(ok, h); len(p) != 0 {
		t.Fatalf("valid rule refused: %v", p)
	}
	bad := map[string]func(*api.Workflow){
		"trigger": func(w *api.Workflow) { w.Trigger.Kind = "slack_mention" },
		"action":  func(w *api.Workflow) { w.Actions[0] = api.WorkflowAction{Kind: "send_email"} },
		"helper":  func(w *api.Workflow) { w.Actions[0].Helper = "gemini" },
		"box":     func(w *api.Workflow) { w.Actions[1].Box = "no-such-box" },
		"repo":    func(w *api.Workflow) { w.Scope.Value = "payments" },
	}
	for name, change := range bad {
		w := ok
		w.Actions = append([]api.WorkflowAction{}, ok.Actions...)
		change(&w)
		if p := Validate(w, h); len(p) != 1 {
			t.Errorf("%s: problems %v", name, p)
		}
	}
}

// The free-form parser asks Claude Code with the real lists, and a part
// the model couldn't map keeps the draft from being saved.
func TestParseWithFakeClaude(t *testing.T) {
	dir := t.TempDir()
	answer := `{"type":"result","is_error":false,"result":"","structured_output":{
	  "name":"Summarize threads","trigger":{"kind":"none"},"scope":{"kind":"any"},
	  "actions":[{"kind":"tell_agent","text":"Summarize the PR thread"}],"ask_first":false,"once_per_pr":true,
	  "parts":[{"text":"when someone mentions me in slack","role":"trigger","mapped":false,
	    "reason":"Lasagna doesn't watch Slack.","closest":["New review comments","Changes requested","Read my mind"]},
	   {"text":"have the agent summarize the PR thread","role":"action","mapped":true,"as":"Tell the agent"}]}}`
	script := "#!/bin/sh\nprintf '%s\\n' \"$@\" > \"" + filepath.Join(dir, "args") + "\"\ncat <<'EOF'\n" + answer + "\nEOF\n"
	if err := os.WriteFile(filepath.Join(dir, "claude"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))

	h := Have{Helpers: []string{"codex"}, Repos: []string{"api"}}
	d, err := Parse(context.Background(), "when someone mentions me in slack, have the agent summarize the PR thread", h)
	if err != nil {
		t.Fatal(err)
	}
	if d.OK || d.Workflow.Trigger.Kind != "" || len(d.Workflow.Actions) != 1 {
		t.Fatalf("draft = %+v", d)
	}
	if p := d.Parts[0]; p.Mapped || p.Reason != "Lasagna doesn't watch Slack." || strings.Join(p.Closest, ",") != "New review comments,Changes requested" {
		t.Fatalf("unmapped part = %+v", p)
	}
	args, _ := os.ReadFile(filepath.Join(dir, "args"))
	for _, want := range []string{"--json-schema", ParseModel, "checks_failed", "codex"} {
		if !strings.Contains(string(args), want) {
			t.Errorf("claude wasn't given %q", want)
		}
	}
}

// A review by another agent ends the way the rule says: fix (the default),
// report in the chat, or comment on the PR; anything else is refused.
func TestReviewOutcome(t *testing.T) {
	h := Have{Helpers: []string{"astra"}}
	rule := func(outcome string) api.Workflow {
		return Clean(api.Workflow{Name: "Review", Trigger: api.WorkflowTrigger{Kind: api.TriggerPROpened},
			Actions: []api.WorkflowAction{{Kind: api.ActionReviewHelper, Helper: "astra", Outcome: outcome}}})
	}
	if got := rule("").Actions[0].Outcome; got != api.OutcomeFix {
		t.Fatalf("default outcome %q", got)
	}
	for _, o := range []string{api.OutcomeFix, api.OutcomeReport, api.OutcomeComment} {
		if p := Validate(rule(o), h); len(p) != 0 {
			t.Errorf("%s refused: %v", o, p)
		}
	}
	if p := Validate(rule("merge"), h); len(p) != 1 {
		t.Errorf("unknown outcome: %v", p)
	}
	url := "https://github.com/acme/api/pull/815"
	want := map[string]string{
		api.OutcomeFix:     "fix what it found",
		api.OutcomeReport:  "post its findings here in the chat",
		api.OutcomeComment: "comment on the PR",
	}
	for o, phrase := range want {
		msg := ReviewMessage("astra", url, o)
		if !strings.Contains(msg, "astra") || !strings.Contains(msg, url) || !strings.Contains(msg, phrase) {
			t.Errorf("%s: %s", o, msg)
		}
		if o != api.OutcomeFix && !strings.Contains(msg, "Change") {
			t.Errorf("%s doesn't say to change nothing: %s", o, msg)
		}
	}
}
