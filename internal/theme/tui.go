package theme

// TUI is the terminal UI's colours for a theme, as lipgloss colour strings:
// ANSI or 256-colour indexes, with "" meaning the terminal's own text
// colour.
//
// Lasagna keeps the rail's 256-colour look. Every other theme sticks to the
// 16 ANSI colours, which each viewer's terminal draws from the theme's own
// palette: the Mac app and the web UI install it in light or dark as each
// one shows, so one tmux pane reads right in both, and a plain terminal
// keeps its palette. Reverse marks styles that swap text and background
// rather than name a background, so they read on light and dark alike.
type TUI struct {
	Head, Section, Dim, Good, Bad, Wait, Box, Node, Merged string
	// Text is a card's summary, Strong the current card's.
	Text, Strong string
	// CurrentBG tints the work on screen; "" draws no tint.
	CurrentBG string
	// Selected is the border of the card under the cursor.
	Selected string
	// AskFG and AskBG are the "needs you" badge; with AskReverse, AskBG is
	// drawn as text and reversed.
	AskFG, AskBG string
	AskReverse   bool
	// PaneBorder and PaneActive are tmux's pane borders ("" leaves tmux's
	// own).
	PaneBorder, PaneActive string
}

// TUIFor returns the TUI colours of the theme named id.
func TUIFor(id string) TUI {
	if Normalize(id) == Default {
		return TUI{
			Head: "11", Section: "12", Dim: "8", Good: "10", Bad: "9", Wait: "214", Box: "37", Node: "13", Merged: "141",
			Text: "250", Strong: "15", CurrentBG: "236", Selected: "15", AskFG: "0", AskBG: "214",
		}
	}
	return TUI{
		Head: "11", Section: "12", Dim: "8", Good: "10", Bad: "9", Wait: "3", Box: "6", Node: "13", Merged: "5",
		Text: "", Strong: "", CurrentBG: "", Selected: "", AskFG: "", AskBG: "3", AskReverse: true,
		PaneBorder: "brightblack", PaneActive: "blue",
	}
}
