package dialog

import (
	"errors"
	"fmt"
	"os/exec"
	"runtime"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/vaibhavkaul/lasagna/internal/api"
	"github.com/vaibhavkaul/lasagna/internal/client"
)

// Completer is the part of the daemon's API the complete popup uses.
type Completer interface {
	Complete(id string, discard bool) (api.Work, error)
}

// CompletePlan says what completing w does, line by line. With unsaved
// work, it says what would be lost instead.
func CompletePlan(w api.Work, unsaved []api.Unsaved) []string {
	if len(unsaved) > 0 {
		lines := []string{"Not completed: this work holds changes saved nowhere else."}
		for _, u := range unsaved {
			lines = append(lines, fmt.Sprintf("  %s (%s): %s", u.Repo, u.Branch, u.Reason))
		}
		return append(lines, "", "Push or commit them from the agent first, or discard them on purpose.")
	}
	lines := []string{"Completing this work will:", "  stop Claude"}
	for _, r := range w.Repos {
		lines = append(lines, fmt.Sprintf("  %s: remove its worktree and the local branch %s (the remote branch and PRs stay)", r.Name, r.Branch))
	}
	folder := "  remove the work's folder"
	if n := len(w.Attachments); n > 0 {
		folder += fmt.Sprintf(" and its %d attachment%s", n, plural(n))
	}
	lines = append(lines, folder, "  take it off the rail")
	return append(lines, "", "Its summary, tickets, PRs and docs are kept: h on the rail lists completed works.")
}

func plural(n int) string {
	if n == 1 {
		return ""
	}
	return "s"
}

type completeModel struct {
	c       Completer
	w       api.Work
	unsaved []api.Unsaved
	width   int
	err     string
}

func (m completeModel) Init() tea.Cmd { return nil }

func (m completeModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width = msg.Width
	case tea.KeyMsg:
		switch msg.String() {
		case "esc", "ctrl+c", "q":
			return m, tea.Quit
		case "enter":
			if len(m.unsaved) > 0 {
				return m, nil
			}
			return m.complete(false)
		case "D":
			if len(m.unsaved) == 0 {
				return m, nil
			}
			return m.complete(true)
		}
	}
	return m, nil
}

func (m completeModel) complete(discard bool) (tea.Model, tea.Cmd) {
	if _, err := m.c.Complete(m.w.ID, discard); err != nil {
		var unsaved *client.UnsavedError
		if errors.As(err, &unsaved) {
			// Something changed since the popup opened.
			m.unsaved, m.err = unsaved.Unsaved, ""
			return m, nil
		}
		m.err = err.Error()
		return m, nil
	}
	return m, tea.Quit
}

func (m completeModel) View() string {
	f := Form{Title: "Complete: " + m.w.Summary, Width: m.width, Err: m.err}
	f.Help = strings.Join(CompletePlan(m.w, m.unsaved), "\n") + "\n\n"
	if len(m.unsaved) > 0 {
		f.Help += "D discard them and complete · esc go back"
	} else {
		f.Help += "enter complete · esc cancel"
	}
	return f.View()
}

// HistoryLine is one completed work: when, the summary, its tickets and PRs.
func HistoryLine(w api.Work) string {
	line := time.Unix(w.Completed, 0).Format("2006-01-02") + "  " + w.Summary
	var refs []string
	for _, t := range w.Tickets {
		refs = append(refs, t.Key)
	}
	for _, r := range w.Repos {
		for _, p := range r.PRs {
			refs = append(refs, fmt.Sprintf("%s#%d %s", r.Name, p.Number, strings.ToLower(p.State)))
		}
	}
	for _, p := range w.LinkedPRs {
		name := p.Repo[strings.LastIndex(p.Repo, "/")+1:]
		refs = append(refs, fmt.Sprintf("%s#%d %s", name, p.Number, strings.ToLower(p.State)))
	}
	if len(refs) > 0 {
		line += "  (" + strings.Join(refs, ", ") + ")"
	}
	return line
}

// FirstURL is what o opens for a completed work: its first PR, else its
// first ticket, else its first doc.
func FirstURL(w api.Work) string {
	for _, r := range w.Repos {
		for _, p := range r.PRs {
			if p.URL != "" {
				return p.URL
			}
		}
	}
	for _, p := range w.LinkedPRs {
		if p.URL != "" {
			return p.URL
		}
	}
	for _, t := range w.Tickets {
		if t.URL != "" {
			return t.URL
		}
	}
	for _, l := range w.Links {
		if l.URL != "" {
			return l.URL
		}
	}
	return ""
}

type historyModel struct {
	works  []api.Work
	cursor int
	width  int
}

func (m historyModel) Init() tea.Cmd { return nil }

func (m historyModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width = msg.Width
	case tea.KeyMsg:
		switch msg.String() {
		case "esc", "ctrl+c", "q":
			return m, tea.Quit
		case "j", "down":
			if m.cursor < len(m.works)-1 {
				m.cursor++
			}
		case "k", "up":
			if m.cursor > 0 {
				m.cursor--
			}
		case "o", "enter":
			if m.cursor < len(m.works) {
				if u := FirstURL(m.works[m.cursor]); u != "" {
					openURL(u)
				}
			}
		}
	}
	return m, nil
}

func (m historyModel) View() string {
	f := Form{Title: "Completed works", Width: m.width}
	var lines []string
	if len(m.works) == 0 {
		lines = append(lines, "No completed works yet.")
	}
	for i, w := range m.works {
		mark := "  "
		if i == m.cursor {
			mark = "> "
		}
		lines = append(lines, mark+HistoryLine(w))
	}
	f.Help = strings.Join(lines, "\n") + "\n\nj/k move · o open its PR, ticket or doc · esc close"
	return f.View()
}

func openURL(url string) {
	name := "xdg-open"
	if runtime.GOOS == "darwin" {
		name = "open"
	}
	_ = exec.Command(name, url).Start()
}
