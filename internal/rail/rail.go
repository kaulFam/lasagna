// Package rail is the narrow list of spaces in the left pane of every
// space's tmux window. It is a client of the node daemon.
package rail

import (
	"context"
	"os"
	"os/exec"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/vaibhavkaul/lasagna/internal/api"
	"github.com/vaibhavkaul/lasagna/internal/client"
	"github.com/vaibhavkaul/lasagna/internal/config"
)

var (
	headStyle    = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("11"))
	currentStyle = lipgloss.NewStyle().Foreground(lipgloss.Color("10"))
	cursorStyle  = lipgloss.NewStyle().Reverse(true)
	dimStyle     = lipgloss.NewStyle().Foreground(lipgloss.Color("8"))
)

type eventMsg api.Event
type errMsg string

type model struct {
	spaces  []api.Space
	cursor  int
	current string
	err     string
	exe     string
}

// tmuxHere talks to the server the rail's pane belongs to. TMUX stays set,
// so commands like switch-client act on the client looking at this pane.
func tmuxHere(args ...string) *exec.Cmd {
	return exec.Command("tmux", append([]string{"-L", config.Socket()}, args...)...)
}

func (m model) Init() tea.Cmd { return nil }

func (m model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case eventMsg:
		m.apply(api.Event(msg))
	case errMsg:
		m.err = string(msg)
	case tea.KeyMsg:
		switch msg.String() {
		case "j", "down":
			if m.cursor < len(m.spaces)-1 {
				m.cursor++
			}
		case "k", "up":
			if m.cursor > 0 {
				m.cursor--
			}
		case "enter":
			if m.cursor < len(m.spaces) {
				_ = tmuxHere("switch-client", "-t", "="+m.spaces[m.cursor].Name).Run()
			}
		case "n":
			// A popup floats over the panes: nothing under it is resized or
			// hidden, so closing it repaints only what it covered.
			_ = tmuxHere("display-popup", "-E", "-w", "70", "-h", "13", m.exe+" dialog new").Start()
		case "x":
			if m.cursor < len(m.spaces) && m.spaces[m.cursor].Name != m.current {
				if c, err := client.Local(); err == nil {
					_ = c.Delete(m.spaces[m.cursor].Name, false)
				}
			}
		case "q":
			_ = tmuxHere("detach-client").Run()
		}
	}
	return m, nil
}

func (m *model) apply(ev api.Event) {
	switch ev.Type {
	case "snapshot":
		m.spaces = ev.Spaces
		for i, s := range m.spaces {
			if s.Name == m.current {
				m.cursor = i
			}
		}
	case "created":
		// The snapshot can already hold a space whose "created" event was
		// still on its way.
		if ev.Space != nil && !m.has(ev.Space.Name) {
			m.spaces = append(m.spaces, *ev.Space)
		}
	case "removed":
		for i, s := range m.spaces {
			if s.Name == ev.Name {
				m.spaces = append(m.spaces[:i], m.spaces[i+1:]...)
				break
			}
		}
	case "status":
		for i := range m.spaces {
			if m.spaces[i].Name == ev.Name {
				m.spaces[i].Status = ev.Status
			}
		}
	}
	if m.cursor >= len(m.spaces) && m.cursor > 0 {
		m.cursor = len(m.spaces) - 1
	}
}

func (m *model) has(name string) bool {
	for _, s := range m.spaces {
		if s.Name == name {
			return true
		}
	}
	return false
}

func (m model) View() string {
	var b strings.Builder
	b.WriteString(headStyle.Render("🍝 lasagna") + "\n\n")
	for i, s := range m.spaces {
		mark := " "
		if s.Name == m.current {
			mark = currentStyle.Render("▸")
		}
		name := s.Name
		if i == m.cursor {
			name = cursorStyle.Render(name)
		}
		b.WriteString(mark + glyph(s.Status) + " " + name + "\n")
	}
	b.WriteString("\n" + dimStyle.Render("enter switch · n new\nx end · q detach"))
	if m.err != "" {
		b.WriteString("\n" + m.err)
	}
	return b.String()
}

var (
	workingStyle = lipgloss.NewStyle().Foreground(lipgloss.Color("214"))
	inputStyle   = lipgloss.NewStyle().Foreground(lipgloss.Color("12")).Bold(true)
	idleStyle    = lipgloss.NewStyle().Foreground(lipgloss.Color("10"))
)

// glyph is a space's status at a glance.
func glyph(status string) string {
	switch status {
	case api.StatusWorking:
		return workingStyle.Render("✻")
	case api.StatusNeedsInput:
		return inputStyle.Render("?")
	case api.StatusIdle:
		return idleStyle.Render("●")
	case api.StatusEnded:
		return dimStyle.Render("✕")
	case api.StatusStarting:
		return dimStyle.Render("…")
	}
	return dimStyle.Render("·")
}

// Run runs the rail until it is killed with its pane.
func Run() error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	p := tea.NewProgram(model{current: os.Getenv("LASAGNA_SPACE"), exe: exe})
	go func() {
		for {
			c, err := client.Local()
			if err == nil {
				err = c.Events(context.Background(), func(ev api.Event) { p.Send(eventMsg(ev)) })
			}
			p.Send(errMsg("daemon: " + err.Error()))
			time.Sleep(time.Second)
		}
	}()
	_, err = p.Run()
	return err
}
