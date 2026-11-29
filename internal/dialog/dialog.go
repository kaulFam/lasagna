// Package dialog is the new-space form. The single-layer UI shows it in a
// tmux popup; the old-design mock in the bench shows the same form full-pane.
package dialog

import (
	"os"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/vaibhavkaul/lasagna/internal/api"
	"github.com/vaibhavkaul/lasagna/internal/client"
	"github.com/vaibhavkaul/lasagna/internal/config"
	"github.com/vaibhavkaul/lasagna/internal/tmux"
)

var (
	titleStyle = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("12"))
	labelStyle = lipgloss.NewStyle().Foreground(lipgloss.Color("8"))
	focusStyle = lipgloss.NewStyle().Foreground(lipgloss.Color("14"))
	errStyle   = lipgloss.NewStyle().Foreground(lipgloss.Color("9"))
	boxStyle   = lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).Padding(0, 1)
)

// Form is the new-space form: a name, a directory and a command.
type Form struct {
	labels []string
	values []string
	focus  int
	Err    string
}

// NewForm starts the form with dir filled in.
func NewForm(dir string) Form {
	return Form{labels: []string{"name", "dir", "command"}, values: []string{"", dir, ""}}
}

// Request is what the form describes.
func (f Form) Request() api.CreateSpace {
	return api.CreateSpace{Name: strings.TrimSpace(f.values[0]), Dir: strings.TrimSpace(f.values[1]), Command: strings.TrimSpace(f.values[2])}
}

// Key applies a key press. It reports submit on Enter and cancel on Escape.
func (f *Form) Key(k tea.KeyMsg) (submit, cancel bool) {
	switch k.Type {
	case tea.KeyEsc, tea.KeyCtrlC:
		return false, true
	case tea.KeyEnter:
		return true, false
	case tea.KeyTab, tea.KeyDown:
		f.focus = (f.focus + 1) % len(f.values)
	case tea.KeyShiftTab, tea.KeyUp:
		f.focus = (f.focus + len(f.values) - 1) % len(f.values)
	case tea.KeyBackspace:
		v := []rune(f.values[f.focus])
		if len(v) > 0 {
			f.values[f.focus] = string(v[:len(v)-1])
		}
	case tea.KeyRunes, tea.KeySpace:
		f.values[f.focus] += string(k.Runes)
	}
	return false, false
}

// View draws the form as a box.
func (f Form) View() string {
	var b strings.Builder
	b.WriteString(titleStyle.Render("+ New space") + "\n\n")
	for i, l := range f.labels {
		cursor := " "
		val := f.values[i]
		if i == f.focus {
			cursor = focusStyle.Render(">")
			val += "_"
		}
		b.WriteString(cursor + " " + labelStyle.Render(l+":") + " " + val + "\n")
	}
	b.WriteString("\n" + labelStyle.Render("enter create · tab next · esc cancel"))
	if f.Err != "" {
		b.WriteString("\n" + errStyle.Render(f.Err))
	}
	return boxStyle.Render(b.String())
}

// popup is the program `lasagna dialog new` runs inside a tmux popup.
type popup struct{ form Form }

func (p popup) Init() tea.Cmd { return nil }

func (p popup) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	k, ok := msg.(tea.KeyMsg)
	if !ok {
		return p, nil
	}
	submit, cancel := p.form.Key(k)
	if cancel {
		return p, tea.Quit
	}
	if submit {
		req := p.form.Request()
		c, err := client.Local()
		if err == nil {
			_, err = c.Create(req)
		}
		if err != nil {
			p.form.Err = err.Error()
			return p, nil
		}
		// Show the new space in the client that opened the popup.
		_ = tmux.Tmux{Socket: config.Socket()}.Command("switch-client", "-t", "="+req.Name).Run()
		return p, tea.Quit
	}
	return p, nil
}

func (p popup) View() string { return p.form.View() }

// RunPopup runs the form until it is submitted or cancelled.
func RunPopup() error {
	dir, _ := os.Getwd()
	_, err := tea.NewProgram(popup{form: NewForm(dir)}).Run()
	return err
}
