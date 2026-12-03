package rail

import (
	"github.com/charmbracelet/lipgloss"

	"github.com/vaibhavkaul/lasagna/internal/api"
	"github.com/vaibhavkaul/lasagna/internal/client"
	"github.com/vaibhavkaul/lasagna/internal/theme"
)

// colors are the TUI colours of the machine's theme. ApplyTheme changes
// them; Lasagna's are the defaults.
var colors = theme.TUIFor(theme.Default)

// Color is a TUI colour: an ANSI or 256-colour index, or "" for the
// terminal's own text colour.
func Color(c string) lipgloss.TerminalColor {
	if c == "" {
		return lipgloss.NoColor{}
	}
	return lipgloss.Color(c)
}

// Colors are the TUI colours in use, for the other panes and dialogs.
func Colors() theme.TUI { return colors }

// ApplyTheme recolours the rail for the theme named id.
func ApplyTheme(id string) {
	colors = theme.TUIFor(id)
	headStyle = lipgloss.NewStyle().Bold(true).Foreground(Color(colors.Head))
	currentStyle = lipgloss.NewStyle().Foreground(Color(colors.Good))
	dimStyle = lipgloss.NewStyle().Foreground(Color(colors.Dim))
	webStyle = lipgloss.NewStyle().Foreground(Color(colors.Good))
	nodeStyle = lipgloss.NewStyle().Foreground(Color(colors.Node))
	warnStyle = lipgloss.NewStyle().Foreground(Color(colors.Head))
	boxStyle = lipgloss.NewStyle().Foreground(Color(colors.Box))
	waitStyle = lipgloss.NewStyle().Bold(true).Foreground(Color(colors.Section))
	currentBgSeq = ""
	if colors.CurrentBG != "" {
		currentBgSeq = "\x1b[48;5;" + colors.CurrentBG + "m"
	}
}

// SendAppearance asks the daemon for the machine's look and hands it to fn
// as an "appearance" event, as if the daemon had just changed it.
func SendAppearance(fn func(api.Event)) {
	c, err := client.Local()
	if err != nil {
		return
	}
	if a, err := c.Appearance(); err == nil {
		a.Themes = nil
		fn(api.Event{Type: "appearance", Appearance: &a})
	}
}
