// Package workpane is the right-hand pane of a work's window: the work's
// summary, its tickets, repos, PRs, docs and images, kept live from the
// daemon's events.
package workpane

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/vaibhavkaul/lasagna/internal/api"
	"github.com/vaibhavkaul/lasagna/internal/client"
	"github.com/vaibhavkaul/lasagna/internal/rail"
)

var (
	headStyle   = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("11"))
	sectStyle   = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("12"))
	dimStyle    = lipgloss.NewStyle().Foreground(lipgloss.Color("8"))
	cursorStyle = lipgloss.NewStyle().Reverse(true)
	goodStyle   = lipgloss.NewStyle().Foreground(lipgloss.Color("10"))
	badStyle    = lipgloss.NewStyle().Foreground(lipgloss.Color("9"))
	waitStyle   = lipgloss.NewStyle().Foreground(lipgloss.Color("214"))
	errStyle    = lipgloss.NewStyle().Foreground(lipgloss.Color("9"))
	askStyle    = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("0")).Background(lipgloss.Color("214"))
)

type eventMsg api.Event
type errMsg string

// Model is the pane's state.
type Model struct {
	id     string
	works  []api.Work
	cursor int
	width  int
	err    string
	exe    string
	// confirm is the number of the doc waiting for y/n before it is
	// removed; 0 means none. confirmPR is the linked PR waiting to be
	// unlinked, or "".
	confirm   int
	confirmPR string
	// remove forgets a doc; nil means the daemon's API.
	remove func(id string, n int) error
	// unlink forgets a linked PR; nil means the daemon's API.
	unlink func(id, url string) error
	// decide answers an approval; nil means the daemon's API.
	decide func(approvalID string, approve bool) error
}

// link is something in the pane the cursor can rest on: what `o` opens, or
// an approval `y` and `n` answer. doc is the number of the work's doc it
// is, or 0; approval is the approval's id, or "".
type link struct {
	label    string
	url      string
	doc      int
	approval string
	linkedPR bool
}

// linkedPRs are a work's linked PRs that its branches didn't already find.
func linkedPRs(w api.Work) []api.PR {
	seen := map[string]bool{}
	for _, r := range w.Repos {
		for _, p := range r.PRs {
			seen[p.URL] = true
		}
	}
	var out []api.PR
	for _, p := range w.LinkedPRs {
		if !seen[p.URL] {
			out = append(out, p)
		}
	}
	return out
}

func (m Model) work() (api.Work, bool) {
	for _, w := range m.works {
		if w.ID == m.id {
			return w, true
		}
	}
	return api.Work{}, false
}

// links lists the work's openable things in the order they're drawn. An
// attachment opens as the file in the work's folder: the pane runs on the
// node that holds it.
func links(w api.Work) []link {
	var out []link
	for _, a := range w.Approvals {
		out = append(out, link{label: a.Summary, approval: a.ID})
	}
	for _, t := range w.Tickets {
		out = append(out, link{label: t.Key, url: t.URL})
	}
	for _, r := range w.Repos {
		for _, p := range r.PRs {
			out = append(out, link{label: fmt.Sprintf("%s#%d", r.Name, p.Number), url: p.URL})
		}
	}
	for _, p := range linkedPRs(w) {
		out = append(out, link{label: fmt.Sprintf("%s#%d", p.Repo, p.Number), url: p.URL, linkedPR: true})
	}
	for _, l := range w.Links {
		out = append(out, link{label: l.Title, url: l.URL, doc: l.N})
	}
	for _, a := range w.Attachments {
		out = append(out, link{label: a.Path, url: filepath.Join(w.Folder, a.Path)})
	}
	return out
}

func (m Model) Init() tea.Cmd { return nil }

func (m Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width = msg.Width
	case eventMsg:
		m.works = rail.Apply(m.works, api.Event(msg))
		m.err = ""
	case errMsg:
		m.err = string(msg)
	case tea.KeyMsg:
		w, ok := m.work()
		if !ok {
			return m, nil
		}
		ls := links(w)
		if m.confirm != 0 {
			if msg.String() == "y" {
				if err := m.forget(w.ID, m.confirm); err != nil {
					m.err = err.Error()
				}
			}
			m.confirm = 0
			return m, nil
		}
		if m.confirmPR != "" {
			if msg.String() == "y" {
				if err := m.unlinkPR(w.ID, m.confirmPR); err != nil {
					m.err = err.Error()
				}
			}
			m.confirmPR = ""
			return m, nil
		}
		switch msg.String() {
		case "y", "n":
			// The selected approval, else the oldest one waiting.
			id := ""
			if m.cursor < len(ls) && ls[m.cursor].approval != "" {
				id = ls[m.cursor].approval
			} else if len(w.Approvals) > 0 {
				id = w.Approvals[0].ID
			}
			if id != "" {
				if err := m.answer(id, msg.String() == "y"); err != nil {
					m.err = err.Error()
				}
			}
		case "j", "down":
			if m.cursor < len(ls)-1 {
				m.cursor++
			}
		case "k", "up":
			if m.cursor > 0 {
				m.cursor--
			}
		case "o", "enter":
			if m.cursor < len(ls) && ls[m.cursor].url != "" {
				open(ls[m.cursor].url)
			}
		case "e":
			rail.Popup(m.exe, 14, "dialog", "edit", w.ID)
		case "a":
			rail.Popup(m.exe, 13, "dialog", "attach", w.ID)
		case "l":
			rail.Popup(m.exe, 14, "dialog", "link", w.ID)
		case "x":
			rail.Popup(m.exe, 20, "dialog", "complete", w.ID)
		case "d":
			if m.cursor < len(ls) && ls[m.cursor].doc != 0 {
				m.confirm = ls[m.cursor].doc
			}
			if m.cursor < len(ls) && ls[m.cursor].linkedPR {
				m.confirmPR = ls[m.cursor].url
			}
		}
	}
	return m, nil
}

func (m Model) answer(approvalID string, approve bool) error {
	if m.decide != nil {
		return m.decide(approvalID, approve)
	}
	c, err := client.Local()
	if err != nil {
		return err
	}
	return c.Decide(approvalID, approve)
}

func (m Model) forget(id string, n int) error {
	if m.remove != nil {
		return m.remove(id, n)
	}
	c, err := client.Local()
	if err != nil {
		return err
	}
	_, err = c.DeleteLink(id, n)
	return err
}

func (m Model) unlinkPR(id, url string) error {
	if m.unlink != nil {
		return m.unlink(id, url)
	}
	c, err := client.Local()
	if err != nil {
		return err
	}
	_, err = c.UnlinkPR(id, url)
	return err
}

// kindGlyph marks what kind of doc a link is.
func kindGlyph(kind string) string {
	switch kind {
	case api.LinkArtifact:
		return "◆"
	case api.LinkWiki:
		return "≡"
	case api.LinkDoc:
		return "▤"
	}
	return "↗"
}

func open(url string) {
	name := "xdg-open"
	if runtime.GOOS == "darwin" {
		name = "open"
	}
	_ = exec.Command(name, url).Start()
}

// ciGlyph shows a PR's checks at a glance.
func ciGlyph(ci string) string {
	switch ci {
	case "passing":
		return goodStyle.Render("✓")
	case "failing":
		return badStyle.Render("✗")
	case "pending":
		return waitStyle.Render("●")
	}
	return dimStyle.Render("·")
}

func wrap(s string, width int) string {
	if width < 10 {
		width = 10
	}
	return lipgloss.NewStyle().Width(width).Render(s)
}

func (m Model) View() string {
	width := m.width
	if width == 0 {
		width = 46
	}
	w, ok := m.work()
	if !ok {
		if m.err != "" {
			return errStyle.Render(m.err)
		}
		return dimStyle.Render("waiting for the daemon…")
	}
	var b strings.Builder
	b.WriteString(headStyle.Render("Work "+w.ID) + "\n")
	b.WriteString(wrap(w.Summary, width) + "\n")
	// The same colour and words as the work's card in the rail.
	b.WriteString(rail.StatusLine(w, width) + "\n")

	n := 0 // index into links, to draw the cursor
	// item draws one selectable item: lead (indent and glyph), then text
	// wrapped to two lines under itself, highlighted when selected.
	item := func(lead, text string) string {
		selected := n == m.cursor
		n++
		var out strings.Builder
		indent := strings.Repeat(" ", lipgloss.Width(lead))
		for i, line := range itemLines(text, width-lipgloss.Width(lead)) {
			if selected {
				line = cursorStyle.Render(line)
			}
			if i == 0 {
				out.WriteString(lead + line + "\n")
			} else {
				out.WriteString(indent + line + "\n")
			}
		}
		return out.String()
	}

	if len(w.Approvals) > 0 {
		b.WriteString("\n" + askStyle.Render(" Needs your OK ") + "\n")
		for _, a := range w.Approvals {
			b.WriteString(item("  ", a.Summary))
		}
		b.WriteString(waitStyle.Render("  y approve · n decline") + "\n")
	}

	b.WriteString("\n" + sectStyle.Render("Tickets") + "\n")
	if len(w.Tickets) == 0 {
		b.WriteString(dimStyle.Render("  none") + "\n")
	}
	for _, t := range w.Tickets {
		status := t.Status
		if status == "" {
			status = "?"
		}
		text := t.Key + " " + status
		if t.Title != "" {
			text += " · " + t.Title
		}
		b.WriteString(item("  ", text))
	}

	b.WriteString("\n" + sectStyle.Render("Repos") + "\n")
	if len(w.Repos) == 0 {
		b.WriteString(dimStyle.Render("  none yet: the agent adds them") + "\n")
	}
	for _, r := range w.Repos {
		b.WriteString("  " + r.Name + "\n" + dimStyle.Render("    "+rail.Truncate(r.Branch, width-4)) + "\n")
	}

	b.WriteString("\n" + sectStyle.Render("PRs") + "\n")
	any := false
	for _, r := range w.Repos {
		for _, p := range r.PRs {
			any = true
			b.WriteString(item("  "+ciGlyph(p.CI)+" ", prText(r.Name, p)))
		}
	}
	for _, p := range linkedPRs(w) {
		any = true
		name := p.Repo
		if i := strings.LastIndex(name, "/"); i >= 0 {
			name = name[i+1:]
		}
		b.WriteString(item("  "+ciGlyph(p.CI)+" ", prText(name, p)))
		if p.URL == m.confirmPR {
			b.WriteString(waitStyle.Render("    unlink this PR? y/n (the PR itself stays)") + "\n")
		}
	}
	if !any {
		b.WriteString(dimStyle.Render("  none yet") + "\n")
	}
	if len(w.Links) > 0 {
		b.WriteString("\n" + sectStyle.Render("Docs") + "\n")
		for _, l := range w.Links {
			b.WriteString(item("  "+kindGlyph(l.Kind)+" ", l.Title))
			if l.N == m.confirm {
				b.WriteString(waitStyle.Render("    remove this doc? y/n") + "\n")
			}
		}
	}
	if len(w.Attachments) > 0 {
		b.WriteString("\n" + sectStyle.Render("Attachments") + "\n")
		for _, a := range w.Attachments {
			b.WriteString(item("  ", filepath.Base(a.Path)))
		}
	}
	if w.Error != "" {
		b.WriteString("\n" + errStyle.Render(wrap(w.Error, width)) + "\n")
	}
	if m.err != "" {
		b.WriteString("\n" + errStyle.Render(m.err) + "\n")
	}
	b.WriteString("\n" + dimStyle.Render(wrap("j/k select · o open · e edit summary · a attach image · l add link · d remove doc or unlink PR · x complete", width)))
	return b.String()
}

// Run runs the pane for $LASAGNA_WORK until it is killed with its pane.
func Run() error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	// The alternate screen redraws the pane in place. Drawn inline, a view
	// taller than the pane left its old header lines behind on each update.
	p := tea.NewProgram(Model{id: os.Getenv("LASAGNA_WORK"), exe: exe}, tea.WithAltScreen())
	go rail.Follow(p, func(ev api.Event) tea.Msg { return eventMsg(ev) }, func(s string) tea.Msg { return errMsg(s) })
	_, err = p.Run()
	return err
}

// itemLines wraps an item's text to at most two lines of width cells; a
// second line that had to be cut ends with ….
func itemLines(text string, width int) []string {
	width = max(width, 8)
	lines := strings.Split(lipgloss.NewStyle().Width(width).Render(text), "\n")
	for i := range lines {
		lines[i] = strings.TrimRight(lines[i], " ")
	}
	if len(lines) > 2 {
		last := []rune(lines[1])
		if len(last) >= width {
			last = last[:width-1]
		}
		lines = []string{lines[0], strings.TrimRight(string(last), " ") + "…"}
	}
	return lines
}

// prText is a PR's line: repo, number, state, review and title.
func prText(repo string, p api.PR) string {
	state := strings.ToLower(p.State)
	if state == "" {
		state = "…"
	}
	if p.Draft {
		state = "draft"
	}
	review := ""
	switch p.Review {
	case "APPROVED":
		review = " approved"
	case "CHANGES_REQUESTED":
		review = " changes requested"
	case "REVIEW_REQUIRED":
		review = " needs review"
	}
	text := fmt.Sprintf("%s #%d %s%s", repo, p.Number, state, review)
	if p.Title != "" {
		text += " · " + p.Title
	}
	return text
}
