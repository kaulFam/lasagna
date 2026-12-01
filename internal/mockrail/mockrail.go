// Package mockrail stands in for the old design's rail in the bench: a
// dialog zooms the rail pane to the whole window (tmux resize-pane -Z) and
// draws the form full-screen, the way the first, TypeScript version did.
package mockrail

import (
	"os/exec"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/vaibhavkaul/lasagna/internal/dialog"
)

type model struct {
	open          bool
	form          dialog.Form
	width, height int
}

// zoom toggles the zoom of the pane this program runs in. TMUX is kept, so
// it acts on the outer server the pane belongs to.
func zoom() { _ = exec.Command("tmux", "resize-pane", "-Z").Run() }

func (m model) Init() tea.Cmd { return nil }

func (m model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
	case tea.KeyMsg:
		if !m.open {
			if msg.String() == "n" {
				m.open = true
				m.form = dialog.NewWorkForm("")
				zoom()
			}
			return m, nil
		}
		if _, cancel := m.form.Key(msg); cancel {
			m.open = false
			zoom()
		}
	}
	return m, nil
}

func (m model) View() string {
	if m.open {
		return lipgloss.Place(m.width, m.height, lipgloss.Center, lipgloss.Center, m.form.View())
	}
	return "🍝 old rail\n\n● space-a\n  space-b\n"
}

// Run runs the mock rail in its pane.
func Run() error {
	_, err := tea.NewProgram(model{}).Run()
	return err
}
