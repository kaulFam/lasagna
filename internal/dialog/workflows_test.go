package dialog

import (
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"github.com/vaibhavkaul/lasagna/internal/api"
)

type fakeWorkflows struct {
	rules   []api.Workflow
	deleted []string
}

func (f *fakeWorkflows) Workflows() (api.WorkflowList, error) {
	return api.WorkflowList{Workflows: append([]api.Workflow{}, f.rules...)}, nil
}

func (f *fakeWorkflows) SetWorkflowOn(id string, on bool) (api.Workflow, error) {
	for i := range f.rules {
		if f.rules[i].ID == id {
			f.rules[i].On = on
			return f.rules[i], nil
		}
	}
	return api.Workflow{}, nil
}

func (f *fakeWorkflows) DeleteWorkflow(id string) error {
	f.deleted = append(f.deleted, id)
	for i := range f.rules {
		if f.rules[i].ID == id {
			f.rules = append(f.rules[:i], f.rules[i+1:]...)
			break
		}
	}
	return nil
}

func (f *fakeWorkflows) ParseWorkflow(s string) (api.WorkflowDraft, error) {
	w := api.Workflow{Name: "Fix failing checks", On: true, Trigger: api.WorkflowTrigger{Kind: api.TriggerChecksFailed},
		Actions: []api.WorkflowAction{{Kind: api.ActionTellAgent, Text: "Fix {ci_failures}"}}}
	if strings.Contains(s, "slack") {
		w.Trigger.Kind = ""
		return api.WorkflowDraft{Workflow: w, Problems: []string{"choose a trigger"}, Parts: []api.WorkflowPart{{Text: "mentions me in slack",
			Role: "trigger", Reason: "Lasagna doesn't watch Slack.", Closest: []string{"New review comments", "Changes requested"}}}}, nil
	}
	return api.WorkflowDraft{Workflow: w, OK: true}, nil
}

func (f *fakeWorkflows) SaveWorkflow(w api.Workflow) (api.Workflow, error) {
	w.ID = "wf-new"
	f.rules = append(f.rules, w)
	return w, nil
}

func typeText(m tea.Model, s string) tea.Model {
	for _, r := range s {
		if r == ' ' {
			m, _ = m.Update(tea.KeyMsg{Type: tea.KeySpace, Runes: []rune{' '}})
		} else {
			m = key(m, string(r))
		}
	}
	return m
}

// The popup lists the rules, switches one off, deletes one after y, and
// adds one from a sentence only once Lasagna can do all of it.
func TestWorkflowsPopup(t *testing.T) {
	f := &fakeWorkflows{rules: []api.Workflow{
		{ID: "wf-1", Name: "Codex review", On: true, Trigger: api.WorkflowTrigger{Kind: api.TriggerPROpened},
			Actions: []api.WorkflowAction{{Kind: api.ActionReviewHelper, Helper: "codex"}}},
		{ID: "wf-2", Name: "Ping me", On: true, Trigger: api.WorkflowTrigger{Kind: api.TriggerMerged},
			Actions: []api.WorkflowAction{{Kind: api.ActionNotify, Text: "{pr} merged"}}},
	}}
	var m tea.Model = NewWorkflowsModel(f)
	m, _ = m.Update(tea.WindowSizeMsg{Width: 84, Height: 30})
	if v := ansi.Strip(m.View()); !strings.Contains(v, "● on  Codex review") || !strings.Contains(v, "When PR opened in any work → Review with another agent: codex") {
		t.Fatalf("list:\n%s", v)
	}
	m, _ = m.Update(tea.KeyMsg{Type: tea.KeySpace, Runes: []rune{' '}})
	if f.rules[0].On {
		t.Fatal("space didn't switch it off")
	}
	m = key(key(key(m, "j"), "d"), "y")
	if len(f.deleted) != 1 || f.deleted[0] != "wf-2" {
		t.Fatalf("deleted %v", f.deleted)
	}

	m = typeText(key(m, "n"), "when someone mentions me in slack")
	m, _ = m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if v := ansi.Strip(m.View()); !strings.Contains(v, "Lasagna doesn't watch Slack. Closest: New review") {
		t.Fatalf("unmapped:\n%s", v)
	}
	m, _ = m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if len(f.rules) != 1 {
		t.Fatal("saved a rule Lasagna can't do")
	}
	for range "in slack" {
		m, _ = m.Update(tea.KeyMsg{Type: tea.KeyBackspace})
	}
	m, _ = m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if v := ansi.Strip(m.View()); !strings.Contains(v, "✓ Lasagna can do this") {
		t.Fatalf("mapped:\n%s", v)
	}
	m, _ = m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if len(f.rules) != 2 || f.rules[1].Name != "Fix failing checks" {
		t.Fatalf("rules %+v", f.rules)
	}
	if v := ansi.Strip(m.View()); !strings.Contains(v, "Saved Fix failing checks") {
		t.Fatalf("after save:\n%s", v)
	}
}
