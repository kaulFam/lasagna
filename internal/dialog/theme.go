package dialog

import (
	"fmt"
	"strings"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/vaibhavkaul/lasagna/internal/api"
	"github.com/vaibhavkaul/lasagna/internal/theme"
)

// AppearanceClient is what the theme picker needs from the daemon.
type AppearanceClient interface {
	SetAppearance(api.SetAppearance) (api.Appearance, error)
}

// themeModel picks the machine's theme and appearance mode. Each choice is
// saved at once, so every UI on the machine (this pane too) switches while
// the picker is open.
type themeModel struct {
	c      AppearanceClient
	a      api.Appearance
	cursor int
	width  int
	err    string
}

// NewThemeModel is the picker, starting on the machine's theme.
func NewThemeModel(c AppearanceClient, a api.Appearance) tea.Model {
	m := themeModel{c: c, a: a}
	for i, t := range a.Themes {
		if t.ID == a.Theme {
			m.cursor = i
		}
	}
	return m
}

func (m themeModel) Init() tea.Cmd { return nil }

func (m themeModel) set(req api.SetAppearance) themeModel {
	a, err := m.c.SetAppearance(req)
	if err != nil {
		m.err = err.Error()
		return m
	}
	m.err = ""
	m.a.Mode, m.a.Theme = a.Mode, a.Theme
	applyColours(a.Theme)
	return m
}

func (m themeModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width = msg.Width
	case tea.KeyMsg:
		switch msg.String() {
		case "esc", "ctrl+c", "q":
			return m, tea.Quit
		case "j", "down":
			if m.cursor < len(m.a.Themes)-1 {
				m.cursor++
			}
		case "k", "up":
			if m.cursor > 0 {
				m.cursor--
			}
		case "enter", " ":
			if m.cursor < len(m.a.Themes) {
				m = m.set(api.SetAppearance{Theme: m.a.Themes[m.cursor].ID})
			}
		case "m":
			next := theme.Modes[0]
			for i, x := range theme.Modes {
				if x == m.a.Mode {
					next = theme.Modes[(i+1)%len(theme.Modes)]
				}
			}
			m = m.set(api.SetAppearance{Mode: next})
		}
	}
	return m, nil
}

func (m themeModel) View() string {
	f := Form{Title: "Theme", Width: m.width, Err: m.err}
	var lines []string
	for i, t := range m.a.Themes {
		mark := "  "
		if i == m.cursor {
			mark = "> "
		}
		name := t.Name
		if t.ID == m.a.Theme {
			name = selStyle.Render(name + " ✓")
		}
		lines = append(lines, mark+name+dimStyle.Render("  "+t.About))
	}
	f.Help = strings.Join(lines, "\n") + fmt.Sprintf("\n\nAppearance: %s\n\n", m.a.Mode) +
		"j/k move · ↵ use it · m system, light or dark · esc close"
	return f.View()
}
