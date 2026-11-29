// Package dialog is the small forms the UI shows in tmux popups: new work
// (a summary and an optional Jira space) and edit summary.
package dialog

import (
	"errors"
	"os"
	"path/filepath"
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

// Form is a few labelled text fields.
type Form struct {
	Title  string
	Help   string
	labels []string
	values []string
	focus  int
	Err    string
}

// NewWorkForm asks for a summary and an optional Jira space, prefilled with
// the space used last.
func NewWorkForm(lastSpace string) Form {
	return Form{
		Title:  "+ New work",
		Help:   "keys in the summary are linked · with none, a ticket is made in the Jira space (empty: no ticket)\nenter start · tab next field · esc cancel",
		labels: []string{"summary", "jira space"},
		values: []string{"", lastSpace},
	}
}

// EditForm edits a work's summary.
func EditForm(summary string) Form {
	return Form{Title: "Edit summary", Help: "enter save · esc cancel", labels: []string{"summary"}, values: []string{summary}}
}

// Value is the text of field i.
func (f Form) Value(i int) string { return strings.TrimSpace(f.values[i]) }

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
	case tea.KeyCtrlU:
		f.values[f.focus] = ""
	case tea.KeyRunes, tea.KeySpace:
		f.values[f.focus] += string(k.Runes)
	}
	return false, false
}

// View draws the form as a box.
func (f Form) View() string {
	var b strings.Builder
	b.WriteString(titleStyle.Render(f.Title) + "\n\n")
	for i, l := range f.labels {
		cursor := " "
		val := f.values[i]
		if i == f.focus {
			cursor = focusStyle.Render(">")
			val += "_"
		}
		b.WriteString(cursor + " " + labelStyle.Render(l+":") + " " + val + "\n")
	}
	b.WriteString("\n" + labelStyle.Render(f.Help))
	if f.Err != "" {
		b.WriteString("\n" + errStyle.Render(f.Err))
	}
	return boxStyle.Render(b.String())
}

// lastSpaceFile remembers the Jira space the last new work used.
func lastSpaceFile() string { return filepath.Join(config.Home(), "last-jira-space") }

type popup struct {
	form   Form
	submit func(Form) error
}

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
		p.form.Err = "working…"
		if err := p.submit(p.form); err != nil {
			p.form.Err = err.Error()
			return p, nil
		}
		return p, tea.Quit
	}
	return p, nil
}

func (p popup) View() string { return p.form.View() }

// RunPopup runs `lasagna dialog new` or `lasagna dialog edit <id>`.
func RunPopup(args []string) error {
	c, err := client.Local()
	if err != nil {
		return err
	}
	if len(args) == 0 {
		args = []string{"new"}
	}
	var p popup
	switch args[0] {
	case "new":
		last, _ := os.ReadFile(lastSpaceFile())
		p = popup{form: NewWorkForm(strings.TrimSpace(string(last))), submit: func(f Form) error {
			if f.Value(0) == "" {
				return errors.New("a work needs a summary")
			}
			w, err := c.Create(api.CreateWork{Summary: f.Value(0), JiraSpace: f.Value(1)})
			if err != nil {
				return err
			}
			_ = os.WriteFile(lastSpaceFile(), []byte(strings.ToUpper(f.Value(1))+"\n"), 0o600)
			// Show the new work in the client that opened the popup.
			_ = tmux.Tmux{Socket: config.Socket()}.Command("switch-client", "-t", "="+w.Session).Run()
			return nil
		}}
	case "edit":
		if len(args) < 2 {
			return errors.New("usage: lasagna dialog edit <work id>")
		}
		id := args[1]
		w, err := c.Get(id)
		if err != nil {
			return err
		}
		p = popup{form: EditForm(w.Summary), submit: func(f Form) error {
			_, err := c.SetSummary(id, f.Value(0))
			return err
		}}
	default:
		return errors.New("usage: lasagna dialog new | edit <work id>")
	}
	_, err = tea.NewProgram(p).Run()
	return err
}
