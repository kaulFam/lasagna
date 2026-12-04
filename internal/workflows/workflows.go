// Package workflows is the user's own rules, "when X happens to a work, do
// Y": the list of what they can say, their file, checking a rule against
// what this machine really has, and telling which triggers a work's change
// between two polls set off.
package workflows

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"gopkg.in/yaml.v3"

	"github.com/vaibhavkaul/lasagna/internal/api"
)

// MaxPerHour is the most a rule fires on one work in an hour.
const MaxPerHour = 5

// Menu groups.
const (
	GroupPR      = "Pull request"
	GroupChecks  = "Checks"
	GroupTicket  = "Ticket"
	GroupAgents  = "Agents"
	GroupGitHub  = "GitHub and tickets"
	GroupLasagna = "Lasagna"
)

// Triggers is every trigger, in menu order.
var Triggers = []api.CatalogItem{
	{ID: api.TriggerPROpened, Label: "PR opened", Group: GroupPR},
	{ID: api.TriggerReadyForReview, Label: "Ready for review", Group: GroupPR},
	{ID: api.TriggerReviewComments, Label: "New review comments", Group: GroupPR},
	{ID: api.TriggerChangesRequested, Label: "Changes requested", Group: GroupPR},
	{ID: api.TriggerApproved, Label: "Approved", Group: GroupPR},
	{ID: api.TriggerMerged, Label: "Merged", Group: GroupPR},
	{ID: api.TriggerClosed, Label: "Closed without merging", Group: GroupPR},
	{ID: api.TriggerChecksFailed, Label: "Checks failed", Group: GroupChecks},
	{ID: api.TriggerChecksPassed, Label: "Checks passed", Group: GroupChecks},
	{ID: api.TriggerTicketStatus, Label: "Ticket status changed", Group: GroupTicket, Value: "status"},
	{ID: api.TriggerTicketLinked, Label: "Ticket linked", Group: GroupTicket},
}

// Scopes is every scope.
var Scopes = []api.CatalogItem{
	{ID: api.ScopeAny, Label: "any work"},
	{ID: api.ScopeRepo, Label: "a repo", Value: "repo"},
	{ID: api.ScopeTicketPrefix, Label: "tickets starting with", Value: "prefix"},
	{ID: api.ScopeMachine, Label: "a machine", Value: "machine"},
}

// Actions is every action, in menu order.
var Actions = []api.CatalogItem{
	{ID: api.ActionTellAgent, Label: "Tell the agent", Group: GroupAgents, Value: "text"},
	{ID: api.ActionReviewHelper, Label: "Review with another agent", Group: GroupAgents, Value: "helper"},
	{ID: api.ActionPreReview, Label: "Get a teammate's take", Group: GroupAgents, Value: "teammate"},
	{ID: api.ActionRequestReviewer, Label: "Request a reviewer", Group: GroupGitHub, Value: "reviewer"},
	{ID: api.ActionMoveTicket, Label: "Move the ticket", Group: GroupGitHub, Value: "status"},
	{ID: api.ActionNotify, Label: "Notify me", Group: GroupLasagna, Value: "text"},
	{ID: api.ActionPin, Label: "Pin the work", Group: GroupLasagna},
	{ID: api.ActionUnpin, Label: "Unpin the work", Group: GroupLasagna},
	{ID: api.ActionComplete, Label: "Mark the work complete", Group: GroupLasagna},
	{ID: api.ActionBuildBox, Label: "Switch build box", Group: GroupLasagna, Value: "box"},
}

func find(list []api.CatalogItem, id string) (api.CatalogItem, bool) {
	for _, it := range list {
		if it.ID == id {
			return it, true
		}
	}
	return api.CatalogItem{}, false
}

// TriggerLabel names a trigger.
func TriggerLabel(id string) string {
	if it, ok := find(Triggers, id); ok {
		return it.Label
	}
	return id
}

// ActionLabel names an action.
func ActionLabel(id string) string {
	if it, ok := find(Actions, id); ok {
		return it.Label
	}
	return id
}

// Have is what this machine has for the values rules name.
type Have struct {
	Helpers  []string
	Repos    []string
	Machines []string
	Boxes    []string
	// Teammates are the logins with a built profile.
	Teammates []string
}

// Catalog is the full list for the UIs' menus.
func Catalog(h Have) api.WorkflowCatalog {
	nz := func(l []string) []string {
		if l == nil {
			return []string{}
		}
		return l
	}
	return api.WorkflowCatalog{Triggers: Triggers, Scopes: Scopes, Actions: Actions,
		Helpers: nz(h.Helpers), Repos: nz(h.Repos), Machines: nz(h.Machines), Boxes: append([]string{api.ThisMac}, h.Boxes...), Outcomes: Outcomes, Teammates: nz(h.Teammates)}
}

func has(list []string, v string) bool {
	for _, x := range list {
		if strings.EqualFold(x, v) {
			return true
		}
	}
	return false
}

// Validate checks a rule against the real lists: known triggers, scopes and
// actions, and values this machine has (helpers, repos, machines, boxes).
// It never trusts what a model said. An empty answer means it can be saved.
func Validate(w api.Workflow, h Have) []string {
	var out []string
	if strings.TrimSpace(w.Name) == "" {
		out = append(out, "give the workflow a name")
	}
	if w.Trigger.Kind == "" {
		out = append(out, "choose a trigger")
	} else if _, ok := find(Triggers, w.Trigger.Kind); !ok {
		out = append(out, fmt.Sprintf("%q isn't a trigger Lasagna watches", w.Trigger.Kind))
	}
	switch w.Scope.Kind {
	case "", api.ScopeAny:
	case api.ScopeRepo:
		if !has(h.Repos, w.Scope.Value) {
			out = append(out, fmt.Sprintf("there is no repo %q (repos: %s)", w.Scope.Value, orNone(h.Repos)))
		}
	case api.ScopeTicketPrefix:
		if strings.TrimSpace(w.Scope.Value) == "" {
			out = append(out, "say which ticket prefix, like BIL-")
		}
	case api.ScopeMachine:
		if !has(h.Machines, w.Scope.Value) {
			out = append(out, fmt.Sprintf("there is no machine %q (machines: %s)", w.Scope.Value, orNone(h.Machines)))
		}
	default:
		out = append(out, fmt.Sprintf("%q isn't a place Lasagna can watch", w.Scope.Kind))
	}
	if len(w.Actions) == 0 {
		out = append(out, "add at least one action")
	}
	for i, a := range w.Actions {
		n := fmt.Sprintf("action %d", i+1)
		if _, ok := find(Actions, a.Kind); !ok {
			out = append(out, fmt.Sprintf("%s: %q isn't something Lasagna can do", n, a.Kind))
			continue
		}
		switch a.Kind {
		case api.ActionTellAgent, api.ActionNotify:
			if strings.TrimSpace(a.Text) == "" {
				out = append(out, n+": say what the message is")
			}
		case api.ActionReviewHelper:
			if !has(h.Helpers, a.Helper) {
				out = append(out, fmt.Sprintf("%s: there is no helper %q (helpers: %s)", n, a.Helper, orNone(h.Helpers)))
			}
			switch a.Outcome {
			case "", api.OutcomeFix, api.OutcomeReport, api.OutcomeComment:
			default:
				out = append(out, fmt.Sprintf("%s: %q isn't an outcome (fix, report or comment)", n, a.Outcome))
			}
		case api.ActionPreReview:
			if !has(h.Teammates, a.Teammate) {
				out = append(out, fmt.Sprintf("%s: there is no teammate %q (teammates: %s)", n, a.Teammate, orNone(h.Teammates)))
			}
			switch a.Outcome {
			case "", api.OutcomeFix, api.OutcomeReport:
			default:
				out = append(out, fmt.Sprintf("%s: %q isn't an outcome (fix or report)", n, a.Outcome))
			}
		case api.ActionRequestReviewer:
			if strings.TrimSpace(a.Reviewer) == "" || strings.ContainsAny(a.Reviewer, " \t,") {
				out = append(out, n+": name one GitHub user or team (org/team)")
			}
		case api.ActionMoveTicket:
			if strings.TrimSpace(a.Status) == "" {
				out = append(out, n+": say which status to move the ticket to")
			}
		case api.ActionBuildBox:
			if !strings.EqualFold(a.Box, api.ThisMac) && !has(h.Boxes, a.Box) {
				out = append(out, fmt.Sprintf("%s: there is no build box %q (boxes: %s)", n, a.Box, orNone(append([]string{api.ThisMac}, h.Boxes...))))
			}
		}
	}
	return out
}

func orNone(l []string) string {
	if len(l) == 0 {
		return "none"
	}
	return strings.Join(l, ", ")
}

// Clean trims a rule's values and fills the defaults it lacks.
func Clean(w api.Workflow) api.Workflow {
	w.Name = strings.TrimSpace(w.Name)
	w.Sentence = strings.TrimSpace(w.Sentence)
	if w.Scope.Kind == "" {
		w.Scope.Kind = api.ScopeAny
	}
	w.Scope.Value = strings.TrimSpace(w.Scope.Value)
	if w.Scope.Kind == api.ScopeAny {
		w.Scope.Value = ""
	}
	if w.Scope.Kind == api.ScopeTicketPrefix {
		w.Scope.Value = strings.ToUpper(w.Scope.Value)
	}
	w.Trigger.Status = strings.TrimSpace(w.Trigger.Status)
	if w.Trigger.Kind != api.TriggerTicketStatus {
		w.Trigger.Status = ""
	}
	for i, a := range w.Actions {
		a.Text, a.Helper, a.Reviewer = strings.TrimSpace(a.Text), strings.TrimSpace(a.Helper), strings.TrimSpace(a.Reviewer)
		a.Status, a.Box = strings.TrimSpace(a.Status), strings.TrimSpace(a.Box)
		a.Reviewer = strings.TrimPrefix(a.Reviewer, "@")
		a.Teammate = strings.TrimPrefix(strings.TrimSpace(a.Teammate), "@")
		a.Outcome = strings.ToLower(strings.TrimSpace(a.Outcome))
		if a.Kind == api.ActionReviewHelper && a.Outcome == "" {
			a.Outcome = api.OutcomeFix
		}
		// A teammate's take reports by default: its card lets you pick.
		if a.Kind == api.ActionPreReview && a.Outcome == "" {
			a.Outcome = api.OutcomeReport
		}
		if a.Kind != api.ActionReviewHelper && a.Kind != api.ActionPreReview {
			a.Outcome = ""
		}
		if a.Kind != api.ActionPreReview {
			a.Teammate = ""
		}
		w.Actions[i] = a
	}
	if w.Actions == nil {
		w.Actions = []api.WorkflowAction{}
	}
	w.LastRun = nil
	return w
}

// NewID is a new rule's id.
func NewID() string {
	b := make([]byte, 4)
	_, _ = rand.Read(b)
	return "wf-" + hex.EncodeToString(b)
}

// ---- the file ----

// File is ~/.lasagna/workflows.yaml.
func File(home string) string { return filepath.Join(home, "workflows.yaml") }

type fileShape struct {
	Workflows []api.Workflow `yaml:"workflows"`
}

var fileMu sync.Mutex

// Load reads the rules; a missing file is none.
func Load(path string) ([]api.Workflow, error) {
	fileMu.Lock()
	defer fileMu.Unlock()
	b, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return []api.Workflow{}, nil
	}
	if err != nil {
		return nil, err
	}
	var f fileShape
	if err := yaml.Unmarshal(b, &f); err != nil {
		return nil, fmt.Errorf("reading %s: %w", path, err)
	}
	if f.Workflows == nil {
		f.Workflows = []api.Workflow{}
	}
	return f.Workflows, nil
}

// Save writes the rules.
func Save(path string, rules []api.Workflow) error {
	fileMu.Lock()
	defer fileMu.Unlock()
	if rules == nil {
		rules = []api.Workflow{}
	}
	b, err := yaml.Marshal(fileShape{Workflows: rules})
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, append([]byte("# Lasagna workflows: \"when X happens to a work, do Y\". Edit in the app, the web UI or `lasagna workflow`.\n"), b...), 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// Find returns the rule with an id, or else a name (case ignored).
func Find(rules []api.Workflow, idOrName string) (int, bool) {
	for i, r := range rules {
		if r.ID == idOrName {
			return i, true
		}
	}
	for i, r := range rules {
		if strings.EqualFold(r.Name, idOrName) {
			return i, true
		}
	}
	return -1, false
}

// Outcomes are review_helper's outcomes, for the menus.
var Outcomes = []api.CatalogItem{
	{ID: api.OutcomeFix, Label: "fix findings"},
	{ID: api.OutcomeReport, Label: "report"},
	{ID: api.OutcomeComment, Label: "comment on PR"},
}

// OutcomeLabel names an outcome: "fix findings", "report", "comment on PR".
func OutcomeLabel(id string) string {
	if id == "" {
		id = api.OutcomeFix
	}
	if it, ok := find(Outcomes, id); ok {
		return it.Label
	}
	return id
}

// ReviewMessage is what the work's agent is told for review_helper: have
// the helper review target, then what to do with its findings.
func ReviewMessage(helper, target, outcome string) string {
	ask := fmt.Sprintf("Have the %s helper review %s: hand it the review with the brigade `run` tool (model %s) and `wait` for its reply. ", helper, target, helper)
	switch outcome {
	case api.OutcomeReport:
		return ask + "Then post its findings here in the chat, as a short list. Change nothing: no edits, commits or PR comments."
	case api.OutcomeComment:
		return ask + "Then post its findings as one comment on the PR (gh pr comment). Change no code and push nothing."
	}
	return ask + "Then fix what it found that holds up, and reply on the PR with what you changed."
}
