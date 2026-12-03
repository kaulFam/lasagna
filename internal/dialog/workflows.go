package dialog

import (
	"errors"
	"fmt"
	"strings"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/vaibhavkaul/lasagna/internal/api"
	"github.com/vaibhavkaul/lasagna/internal/client"
	"github.com/vaibhavkaul/lasagna/internal/workflows"
)

// WorkflowsClient is the part of the daemon's API the workflows popup uses.
type WorkflowsClient interface {
	Workflows() (api.WorkflowList, error)
	SetWorkflowOn(idOrName string, on bool) (api.Workflow, error)
	DeleteWorkflow(idOrName string) error
	ParseWorkflow(sentence string) (api.WorkflowDraft, error)
	SaveWorkflow(w api.Workflow) (api.Workflow, error)
}

// workflowsModel is the Workflows popup: each rule with its on/off, keys to
// switch one, delete one, and add one from a sentence (checked first).
type workflowsModel struct {
	c      WorkflowsClient
	rules  []api.Workflow
	cursor int
	width  int
	err    string
	note   string
	// confirm is set while d waits for y/n.
	confirm bool
	// typing is set while a new rule's sentence is typed; draft is what
	// the daemon made of it, waiting for Enter to save.
	typing   bool
	sentence string
	draft    *api.WorkflowDraft
}

// NewWorkflowsModel is the popup for c.
func NewWorkflowsModel(c WorkflowsClient) tea.Model {
	m := workflowsModel{c: c}
	return m.reload()
}

func (m workflowsModel) reload() workflowsModel {
	l, err := m.c.Workflows()
	if err != nil {
		m.err = err.Error()
		return m
	}
	m.rules = l.Workflows
	if m.cursor >= len(m.rules) {
		m.cursor = max(len(m.rules)-1, 0)
	}
	return m
}

func (m workflowsModel) Init() tea.Cmd { return nil }

func (m workflowsModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width = msg.Width
	case tea.KeyMsg:
		m.err, m.note = "", ""
		if m.typing {
			return m.typeKey(msg), nil
		}
		if m.confirm {
			m.confirm = false
			if msg.String() == "y" && m.cursor < len(m.rules) {
				r := m.rules[m.cursor]
				if err := m.c.DeleteWorkflow(r.ID); err != nil {
					m.err = err.Error()
				} else {
					m.note = "Deleted " + r.Name + "."
				}
				m = m.reload()
			}
			return m, nil
		}
		switch msg.String() {
		case "esc", "ctrl+c", "q":
			return m, tea.Quit
		case "j", "down":
			if m.cursor < len(m.rules)-1 {
				m.cursor++
			}
		case "k", "up":
			if m.cursor > 0 {
				m.cursor--
			}
		case " ", "enter":
			if m.cursor < len(m.rules) {
				r := m.rules[m.cursor]
				if _, err := m.c.SetWorkflowOn(r.ID, !r.On); err != nil {
					m.err = err.Error()
				}
				m = m.reload()
			}
		case "d":
			if m.cursor < len(m.rules) {
				m.confirm = true
			}
		case "n", "a":
			m.typing, m.sentence, m.draft = true, "", nil
		}
	}
	return m, nil
}

// typeKey takes a key while a new rule is typed: Enter checks the sentence,
// and Enter again on a rule Lasagna can do saves it.
func (m workflowsModel) typeKey(k tea.KeyMsg) workflowsModel {
	switch k.Type {
	case tea.KeyEsc, tea.KeyCtrlC:
		m.typing, m.draft = false, nil
	case tea.KeyBackspace:
		if r := []rune(m.sentence); len(r) > 0 {
			m.sentence = string(r[:len(r)-1])
		}
		m.draft = nil
	case tea.KeyRunes, tea.KeySpace:
		m.sentence += string(k.Runes)
		if k.Type == tea.KeySpace && len(k.Runes) == 0 {
			m.sentence += " "
		}
		m.draft = nil
	case tea.KeyEnter:
		if m.draft != nil && m.draft.OK {
			saved, err := m.c.SaveWorkflow(m.draft.Workflow)
			var pe *client.ProblemsError
			switch {
			case errors.As(err, &pe):
				m.err = strings.Join(pe.Problems, "; ")
			case err != nil:
				m.err = err.Error()
			default:
				m.typing, m.draft = false, nil
				m.note = fmt.Sprintf("Saved %s. It's on.", saved.Name)
				m = m.reload()
			}
			return m
		}
		if strings.TrimSpace(m.sentence) == "" {
			m.err = "say what it should do"
			return m
		}
		d, err := m.c.ParseWorkflow(m.sentence)
		if err != nil {
			m.err = err.Error()
			return m
		}
		m.draft = &d
	}
	return m
}

// RuleLine is a rule as one line: When … in … → … → ….
func RuleLine(w api.Workflow) string {
	trigger := "Choose a trigger"
	if w.Trigger.Kind != "" {
		trigger = workflows.TriggerLabel(w.Trigger.Kind)
		if w.Trigger.Status != "" {
			trigger += " to " + w.Trigger.Status
		}
	}
	scope := "any work"
	switch w.Scope.Kind {
	case api.ScopeRepo:
		scope = w.Scope.Value
	case api.ScopeTicketPrefix:
		scope = "tickets " + w.Scope.Value
	case api.ScopeMachine:
		scope = "works on " + w.Scope.Value
	}
	parts := []string{"When " + trigger + " in " + scope}
	for _, a := range w.Actions {
		label := workflows.ActionLabel(a.Kind)
		switch {
		case a.Text != "":
			label += fmt.Sprintf(": %q", a.Text)
		case a.Helper != "":
			label += ": " + a.Helper + " → " + workflows.OutcomeLabel(a.Outcome)
		case a.Reviewer != "":
			label += ": " + a.Reviewer
		case a.Status != "":
			label += " to " + a.Status
		case a.Box != "":
			label += " to " + a.Box
		}
		parts = append(parts, label)
	}
	return strings.Join(parts, " → ")
}

func (m workflowsModel) View() string {
	f := Form{Title: "⚡ Workflows", Width: m.width, Err: m.err}
	inner := f.inner()
	if inner <= 0 {
		inner = 76
	}
	var lines []string
	add := func(s string) { lines = append(lines, wrap(s, inner)...) }
	if m.typing {
		add("New workflow: say it")
		add("> " + m.sentence + "_")
		lines = append(lines, "")
		if d := m.draft; d != nil {
			add(RuleLine(d.Workflow))
			if d.OK {
				lines = append(lines, goodStyle.Render("✓ Lasagna can do this"))
			}
			for _, p := range d.Parts {
				if p.Mapped {
					continue
				}
				line := "✗ " + p.Text + ": " + p.Reason
				if len(p.Closest) > 0 {
					line += " Closest: " + strings.Join(p.Closest, ", ") + "."
				}
				for _, l := range wrap(line, inner) {
					lines = append(lines, errStyle.Render(l))
				}
			}
			if !d.OK {
				for _, p := range d.Problems {
					for _, l := range wrap("✗ "+p, inner) {
						lines = append(lines, errStyle.Render(l))
					}
				}
			}
			lines = append(lines, "")
			if d.OK {
				lines = append(lines, dimStyle.Render("enter save · type to change it · esc cancel"))
			} else {
				lines = append(lines, dimStyle.Render("change the sentence and press enter again · esc cancel"))
			}
		} else {
			lines = append(lines, dimStyle.Render("e.g. when checks fail, tell the agent to fix them"),
				"", dimStyle.Render("enter check it · esc cancel"))
		}
		if m.note != "" {
			lines = append(lines, "", m.note)
		}
		f.Help = strings.Join(lines, "\n")
		return f.View()
	}
	on := 0
	for _, r := range m.rules {
		if r.On {
			on++
		}
	}
	add(fmt.Sprintf("When something happens to a work, do something about it. %d on.", on))
	lines = append(lines, "")
	if len(m.rules) == 0 {
		lines = append(lines, dimStyle.Render("No workflows yet: n adds one."))
	}
	for i, r := range m.rules {
		state := dimStyle.Render("○ off")
		if r.On {
			state = goodStyle.Render("● on ")
		}
		name := r.Name
		if r.AskFirst {
			name += " · asks first"
		}
		lead := "  "
		if i == m.cursor {
			lead = selStyle.Render("> ")
			name = selStyle.Render(name)
		}
		lines = append(lines, lead+state+" "+name)
		for _, l := range wrap(RuleLine(r), inner-4) {
			lines = append(lines, "    "+dimStyle.Render(l))
		}
		if i == m.cursor && m.confirm {
			lines = append(lines, warnStyle.Render("    delete this workflow? y/n"))
		}
	}
	if m.note != "" {
		lines = append(lines, "", m.note)
	}
	lines = append(lines, "", "space on/off · n new · d delete · j/k move · esc close")
	f.Help = strings.Join(lines, "\n")
	return f.View()
}
