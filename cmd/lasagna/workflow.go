package main

import (
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/vaibhavkaul/lasagna/internal/api"
	"github.com/vaibhavkaul/lasagna/internal/client"
	"github.com/vaibhavkaul/lasagna/internal/workflows"
)

const workflowUsage = `lasagna workflow                         your workflows: "when X happens to a work, do Y"

  lasagna workflow list                    each rule, on or off, and when it last ran
  lasagna workflow add "<sentence>"        make a rule from a sentence, checked before it's saved
                                           (e.g. "when checks fail on a PR, tell the agent to fix them")
  lasagna workflow on <name>               turn a rule on
  lasagna workflow off <name>              turn a rule off
  lasagna workflow rm <name>               delete a rule
`

func runWorkflow(args []string) error {
	sub := "list"
	if len(args) > 0 {
		sub = args[0]
	}
	if sub == "-h" || sub == "--help" || sub == "help" {
		fmt.Print(workflowUsage)
		return nil
	}
	c, err := ensureDaemon()
	if err != nil {
		return err
	}
	switch sub {
	case "list", "ls":
		l, err := c.Workflows()
		if err != nil {
			return err
		}
		if len(l.Workflows) == 0 {
			fmt.Println(`No workflows yet. Try: lasagna workflow add "when checks fail, tell the agent to fix them"`)
			return nil
		}
		for _, w := range l.Workflows {
			fmt.Println(describeRule(w))
		}
		return nil
	case "add", "new":
		sentence := strings.TrimSpace(strings.Join(args[1:], " "))
		if sentence == "" {
			return errors.New(`say what it should do: lasagna workflow add "<sentence>"`)
		}
		fmt.Println("Checking what Lasagna can do...")
		d, err := c.ParseWorkflow(sentence)
		if err != nil {
			return err
		}
		fmt.Println(sentenceOf(d.Workflow))
		for _, p := range d.Parts {
			if p.Mapped {
				continue
			}
			line := "  ✗ " + p.Text + ": " + p.Reason
			if len(p.Closest) > 0 {
				line += " Closest: " + strings.Join(p.Closest, ", ") + "."
			}
			fmt.Println(line)
		}
		if !d.OK {
			for _, p := range d.Problems {
				fmt.Println("  ✗ " + p)
			}
			return errors.New("not saved: change the sentence and try again, or build it step by step in the app")
		}
		saved, err := c.SaveWorkflow(d.Workflow)
		var pe *client.ProblemsError
		if errors.As(err, &pe) {
			for _, p := range pe.Problems {
				fmt.Println("  ✗ " + p)
			}
			return errors.New("not saved")
		}
		if err != nil {
			return err
		}
		fmt.Printf("✓ Saved %q. It's on.\n", saved.Name)
		return nil
	case "on", "off":
		name := strings.TrimSpace(strings.Join(args[1:], " "))
		if name == "" {
			return fmt.Errorf("which one? lasagna workflow %s <name>", sub)
		}
		w, err := c.SetWorkflowOn(name, sub == "on")
		if err != nil {
			return err
		}
		fmt.Printf("%s is %s.\n", w.Name, sub)
		return nil
	case "rm", "delete", "remove":
		name := strings.TrimSpace(strings.Join(args[1:], " "))
		if name == "" {
			return errors.New("which one? lasagna workflow rm <name>")
		}
		if err := c.DeleteWorkflow(name); err != nil {
			return err
		}
		fmt.Printf("Deleted %s.\n", name)
		return nil
	}
	fmt.Print(workflowUsage)
	return fmt.Errorf("unknown workflow command %q", sub)
}

// describeRule is one rule on a line or two.
func describeRule(w api.Workflow) string {
	state := "off"
	if w.On {
		state = "on "
	}
	line := fmt.Sprintf("[%s] %s", state, w.Name)
	if w.AskFirst {
		line += "  (asks first)"
	}
	line += "\n      " + sentenceOf(w)
	if r := w.LastRun; r != nil {
		line += fmt.Sprintf("\n      last ran %s on %s", ago(time.Unix(r.Created, 0)), orRef(r))
	}
	return line
}

func orRef(r *api.WorkflowRun) string {
	if r.Ref != "" {
		return r.Ref
	}
	return r.WorkSummary
}

func ago(t time.Time) string {
	d := time.Since(t)
	switch {
	case d < time.Minute:
		return "just now"
	case d < time.Hour:
		return fmt.Sprintf("%d min ago", int(d.Minutes()))
	case d < 24*time.Hour:
		return fmt.Sprintf("%dh ago", int(d.Hours()))
	}
	return fmt.Sprintf("%dd ago", int(d.Hours()/24))
}

// sentenceOf is a rule as one line: When … in … → … → ….
func sentenceOf(w api.Workflow) string {
	trigger := "(choose a trigger)"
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
