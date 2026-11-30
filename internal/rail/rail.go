// Package rail is the narrow list of works in the left pane of every work's
// tmux window. It is a client of the node daemon.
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
	works   []api.Work
	cursor  int
	current string
	err     string
	exe     string
	width   int
}

// tmuxHere talks to the server the rail's pane belongs to. TMUX stays set,
// so commands like switch-client act on the client looking at this pane.
func tmuxHere(args ...string) *exec.Cmd {
	return exec.Command("tmux", append([]string{"-L", config.Socket()}, args...)...)
}

// Popup opens a lasagna dialog floating over the panes: nothing under it is
// resized or hidden, so closing it repaints only what it covered.
func Popup(exe string, height int, args ...string) {
	cmd := exe
	for _, a := range args {
		cmd += " " + a
	}
	_ = tmuxHere("display-popup", "-E", "-w", "84", "-h", itoa(height), cmd).Start()
}

func itoa(n int) string {
	if n <= 0 {
		return "0"
	}
	var b []byte
	for n > 0 {
		b = append([]byte{byte('0' + n%10)}, b...)
		n /= 10
	}
	return string(b)
}

func (m model) Init() tea.Cmd { return nil }

func (m model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width = msg.Width
	case eventMsg:
		m.works = Apply(m.works, api.Event(msg))
		if api.Event(msg).Type == "snapshot" {
			for i, w := range m.works {
				if w.ID == m.current {
					m.cursor = i
				}
			}
		}
		if m.cursor >= len(m.works) && m.cursor > 0 {
			m.cursor = len(m.works) - 1
		}
	case errMsg:
		m.err = string(msg)
	case tea.KeyMsg:
		switch msg.String() {
		case "j", "down":
			if m.cursor < len(m.works)-1 {
				m.cursor++
			}
		case "k", "up":
			if m.cursor > 0 {
				m.cursor--
			}
		case "enter":
			if w, ok := m.selected(); ok {
				_ = tmuxHere("switch-client", "-t", "="+w.Session).Run()
			}
		case "n":
			Popup(m.exe, 20, "dialog", "new")
		case "a":
			if w, ok := m.selected(); ok {
				Popup(m.exe, 13, "dialog", "attach", w.ID)
			}
		case "e":
			if w, ok := m.selected(); ok {
				Popup(m.exe, 14, "dialog", "edit", w.ID)
			}
		case "l":
			if w, ok := m.selected(); ok {
				Popup(m.exe, 14, "dialog", "link", w.ID)
			}
		case "x":
			if w, ok := m.selected(); ok && w.ID != m.current {
				if c, err := client.Local(); err == nil {
					_ = c.Delete(w.ID, false)
				}
			}
		case "q":
			_ = tmuxHere("detach-client").Run()
		}
	}
	return m, nil
}

func (m model) selected() (api.Work, bool) {
	if m.cursor < len(m.works) {
		return m.works[m.cursor], true
	}
	return api.Work{}, false
}

// Apply folds one event into a list of works.
func Apply(works []api.Work, ev api.Event) []api.Work {
	switch ev.Type {
	case "snapshot":
		return ev.Works
	case "created", "updated":
		if ev.Work == nil {
			return works
		}
		for i := range works {
			if works[i].ID == ev.Work.ID {
				works[i] = *ev.Work
				return works
			}
		}
		// The snapshot can already hold a work whose "created" event was
		// still on its way; otherwise it is new.
		return append(works, *ev.Work)
	case "removed":
		for i, w := range works {
			if w.ID == ev.ID {
				return append(works[:i], works[i+1:]...)
			}
		}
	case "status":
		for i := range works {
			if works[i].ID == ev.ID {
				works[i].Status = ev.Status
			}
		}
	}
	return works
}

// Truncate cuts s to n display cells, ending with … when cut.
func Truncate(s string, n int) string {
	r := []rune(s)
	if n <= 0 {
		return ""
	}
	if len(r) <= n {
		return s
	}
	return string(r[:n-1]) + "…"
}

func (m model) View() string {
	width := m.width
	if width == 0 {
		width = 34
	}
	var b strings.Builder
	b.WriteString(headStyle.Render("🍝 lasagna") + "\n\n")
	for i, w := range m.works {
		mark := " "
		if w.ID == m.current {
			mark = currentStyle.Render("▸")
		}
		key := ""
		if len(w.Tickets) > 0 && !strings.Contains(w.Summary, w.Tickets[0].Key) {
			key = " " + w.Tickets[0].Key
		}
		room := width - 3 - len([]rune(key))
		if room < 8 {
			room, key = width-3, ""
		}
		summary := Truncate(w.Summary, room)
		if i == m.cursor {
			summary = cursorStyle.Render(summary)
		}
		b.WriteString(mark + Glyph(w.Status) + " " + summary + dimStyle.Render(key) + "\n")
	}
	b.WriteString("\n" + dimStyle.Render("enter switch · n new · e edit\na attach image · l add link\nx end · q detach"))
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

// Glyph is a work's status at a glance.
func Glyph(status string) string {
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

// Follow sends every daemon event to p as onEvent's message, reconnecting
// when the stream drops.
func Follow(p *tea.Program, onEvent func(api.Event) tea.Msg, onErr func(string) tea.Msg) {
	for {
		c, err := client.Local()
		if err == nil {
			err = c.Events(context.Background(), func(ev api.Event) { p.Send(onEvent(ev)) })
		}
		p.Send(onErr("daemon: " + err.Error()))
		time.Sleep(time.Second)
	}
}

// Run runs the rail until it is killed with its pane.
func Run() error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	p := tea.NewProgram(model{current: os.Getenv("LASAGNA_WORK"), exe: exe}, tea.WithAltScreen())
	go Follow(p, func(ev api.Event) tea.Msg { return eventMsg(ev) }, func(s string) tea.Msg { return errMsg(s) })
	_, err = p.Run()
	return err
}
