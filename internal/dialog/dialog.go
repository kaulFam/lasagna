// Package dialog is the new-space form. The single-layer UI shows it in a
// tmux popup; the old-design mock in the bench shows the same form full-pane.
package dialog

import (
	"os"
	"path/filepath"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/vaibhavkaul/lasagna/internal/api"
	"github.com/vaibhavkaul/lasagna/internal/client"
	"github.com/vaibhavkaul/lasagna/internal/config"
	"github.com/vaibhavkaul/lasagna/internal/setup"
	"github.com/vaibhavkaul/lasagna/internal/tmux"
)

var (
	titleStyle = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("12"))
	labelStyle = lipgloss.NewStyle().Foreground(lipgloss.Color("8"))
	focusStyle = lipgloss.NewStyle().Foreground(lipgloss.Color("14"))
	errStyle   = lipgloss.NewStyle().Foreground(lipgloss.Color("9"))
	boxStyle   = lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).Padding(0, 1)
)

// Form is the new-space form. With repos from the config it asks for a repo
// (picked with ←/→) and a key; without, for a name, a directory and a
// command.
type Form struct {
	repos  []setup.Repo
	repo   int
	labels []string
	values []string
	focus  int
	Err    string
}

// NewForm starts the dir form with dir filled in.
func NewForm(dir string) Form {
	return Form{labels: []string{"name", "dir", "command"}, values: []string{"", dir, ""}}
}

// NewRepoForm starts the repo form.
func NewRepoForm(repos []setup.Repo) Form {
	return Form{repos: repos, labels: []string{"repo", "key"}, values: []string{"", ""}}
}

// Request is what the form describes.
func (f Form) Request() api.CreateSpace {
	if len(f.repos) > 0 {
		return api.CreateSpace{Repo: f.repos[f.repo].Path, Key: strings.TrimSpace(f.values[1])}
	}
	return api.CreateSpace{Name: strings.TrimSpace(f.values[0]), Dir: strings.TrimSpace(f.values[1]), Command: strings.TrimSpace(f.values[2])}
}

// onPicker reports whether the focus is on the repo picker.
func (f Form) onPicker() bool { return len(f.repos) > 0 && f.focus == 0 }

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
	case tea.KeyRight:
		if f.onPicker() {
			f.repo = (f.repo + 1) % len(f.repos)
		}
	case tea.KeyLeft:
		if f.onPicker() {
			f.repo = (f.repo + len(f.repos) - 1) % len(f.repos)
		}
	case tea.KeyBackspace:
		if f.onPicker() {
			break
		}
		v := []rune(f.values[f.focus])
		if len(v) > 0 {
			f.values[f.focus] = string(v[:len(v)-1])
		}
	case tea.KeyRunes, tea.KeySpace:
		if f.onPicker() {
			// Typing on the picker starts the key, so "Tab" is optional.
			f.focus = 1
		}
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
		if len(f.repos) > 0 && i == 0 {
			val = "‹ " + f.repos[f.repo].Name + " ›"
		}
		if i == f.focus {
			cursor = focusStyle.Render(">")
			if !(len(f.repos) > 0 && i == 0) {
				val += "_"
			}
		}
		b.WriteString(cursor + " " + labelStyle.Render(l+":") + " " + val + "\n")
	}
	help := "enter create · tab next · esc cancel"
	if len(f.repos) > 0 {
		help = "←/→ repo · type the key · enter create · esc cancel"
	}
	b.WriteString("\n" + labelStyle.Render(help))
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
		c, err := client.Local()
		var sp api.Space
		if err == nil {
			sp, err = c.Create(p.form.Request())
		}
		if err != nil {
			p.form.Err = err.Error()
			return p, nil
		}
		// Show the new space in the client that opened the popup.
		_ = tmux.Tmux{Socket: config.Socket()}.Command("switch-client", "-t", "="+sp.Session).Run()
		return p, tea.Quit
	}
	return p, nil
}

func (p popup) View() string { return p.form.View() }

// RunPopup runs the form until it is submitted or cancelled. It offers the
// config's repos when there are any.
func RunPopup() error {
	form := NewForm("")
	if cfg, err := setup.Load(config.Home()); err == nil && len(cfg.Repos) > 0 {
		form = NewRepoForm(cfg.Repos)
	} else {
		dir, _ := os.Getwd()
		form = NewForm(filepath.Clean(dir))
	}
	_, err := tea.NewProgram(popup{form: form}).Run()
	return err
}
