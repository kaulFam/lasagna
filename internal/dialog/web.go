package dialog

import (
	"strings"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/vaibhavkaul/lasagna/internal/api"
	"github.com/vaibhavkaul/lasagna/internal/browser"
)

// WebClient is the part of the daemon's API the web popup uses.
type WebClient interface {
	WebStatus() (api.WebStatus, error)
	SetWeb(on bool) (api.WebStatus, error)
}

// webModel is the "use on web" popup: whether the web UI is served to
// other devices, its link, and keys to turn it on or off, open it or copy it.
type webModel struct {
	c     WebClient
	st    api.WebStatus
	width int
	err   string
	note  string
	// open and copy are browser.Open and browser.Copy; tests replace them.
	open func(string) error
	copy func(string) error
}

// NewWebModel is the popup for c, with how it opens and copies links.
func NewWebModel(c WebClient, open, copy func(string) error) tea.Model {
	m := webModel{c: c, open: open, copy: copy}
	st, err := c.WebStatus()
	m.st = st
	if err != nil {
		m.err = err.Error()
	}
	return m
}

func (m webModel) Init() tea.Cmd { return nil }

func (m webModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width = msg.Width
	case tea.KeyMsg:
		m.err, m.note = "", ""
		switch msg.String() {
		case "esc", "ctrl+c", "q":
			return m, tea.Quit
		case "s":
			on := m.st.Listening == ""
			st, err := m.c.SetWeb(on)
			m.st = st
			if err != nil {
				m.err = err.Error()
			} else if on {
				m.note = "Serving to your other devices."
			} else {
				m.note = "Stopped: the web UI now works on this machine only."
			}
		case "o":
			if err := m.open(m.st.URL()); err != nil {
				m.err = err.Error()
			} else {
				m.note = "Opened in your browser."
			}
		case "c":
			if err := m.copy(m.st.URL()); err != nil {
				m.err = err.Error()
			} else {
				m.note = "Link copied."
			}
		}
	}
	return m, nil
}

func (m webModel) View() string {
	f := Form{Title: "Use on web", Width: m.width, Err: m.err}
	var lines []string
	switch {
	case m.st.Listening != "" && m.st.URLNetwork != "":
		lines = append(lines, "● on at "+hostOf(m.st.URLNetwork), "", "Open from your other devices:", m.st.URLNetwork,
			"Make sure they can reach this machine.")
	case m.st.Listening != "":
		lines = append(lines, "● on at "+m.st.Listening+": "+m.st.Error, "", "On this machine:", m.st.URLLocal)
	case m.st.Enabled:
		lines = append(lines, "◌ on, not served yet: "+m.st.Error, "", "On this machine:", m.st.URLLocal)
	default:
		lines = append(lines, "○ off for other devices", "", "On this machine only:", m.st.URLLocal)
	}
	lines = append(lines, "", "The link holds the daemon's token: keep it to your own devices.")
	if m.note != "" {
		lines = append(lines, "", m.note)
	}
	toggle := "s start for other devices"
	if m.st.Listening != "" || m.st.Enabled {
		toggle = "s stop"
	}
	lines = append(lines, "", toggle+" · o open in Chrome · c copy link · esc close")
	f.Help = strings.Join(lines, "\n")
	return f.View()
}

// hostOf is a link's host:port.
func hostOf(u string) string {
	u = strings.TrimPrefix(u, "http://")
	if i := strings.IndexAny(u, "/?"); i >= 0 {
		u = u[:i]
	}
	return u
}

// runWebPopup is `lasagna dialog web`.
func runWebPopup(c WebClient) error {
	_, err := tea.NewProgram(NewWebModel(c, browser.Open, browser.Copy)).Run()
	return err
}
