// Package dialog is the small forms the UI shows in tmux popups: new work
// (a summary, an optional Jira space and any screenshots), edit summary,
// attach screenshots to a running work, add a link to it, pick the build
// box it builds on, and the machines Lasagna runs works and builds on.
package dialog

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/vaibhavkaul/lasagna/internal/api"
	"github.com/vaibhavkaul/lasagna/internal/attach"
	"github.com/vaibhavkaul/lasagna/internal/client"
	"github.com/vaibhavkaul/lasagna/internal/config"
	"github.com/vaibhavkaul/lasagna/internal/theme"
	"github.com/vaibhavkaul/lasagna/internal/tmux"
)

var (
	titleStyle = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("12"))
	labelStyle = lipgloss.NewStyle().Foreground(lipgloss.Color("8"))
	focusStyle = lipgloss.NewStyle().Foreground(lipgloss.Color("14"))
	errStyle   = lipgloss.NewStyle().Foreground(lipgloss.Color("9"))
	boxStyle   = lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).Padding(0, 1)
	clipStyle  = lipgloss.NewStyle().Foreground(lipgloss.Color("13"))
	warnStyle  = lipgloss.NewStyle().Foreground(lipgloss.Color("11"))
)

// Image is a screenshot waiting to be uploaded with the form.
type Image struct {
	Name string
	Data []byte
}

// Form is a few labelled text fields, and the images pasted into it.
type Form struct {
	Title  string
	Help   string
	labels []string
	values []string
	focus  int
	Err    string
	// Images are the screenshots pasted or dropped in, in order. With
	// TakesImages false, the form takes text only.
	Images      []Image
	TakesImages bool
	// Clip is where Ctrl+V reads from; nil means the system clipboard.
	Clip attach.Clipboard
	// Width is the popup's width in cells, so long values wrap inside the
	// box. Zero means no wrapping.
	Width int
	// runOn is the machines a new work can run on, this one first, and
	// which can be picked (connected); empty means the choice isn't shown.
	runOn   []string
	runOnOK []bool
	pick    int
	// runOnNote is a note per machine to show while it's picked, such as
	// its Claude being logged out.
	runOnNote []string
	// boxes are the build boxes a new work can build on, after this
	// machine (boxPick 0); empty means the choice isn't shown. It shows
	// only while this machine runs the work.
	boxes   []api.BuildBox
	boxPick int
}

// thisMachine is how the "run on" choice names the machine it runs on.
func thisMachine() string {
	if runtime.GOOS == "darwin" {
		return "this Mac"
	}
	return "this machine"
}

// WithRunOn adds the choice of which machine runs the new work, when any
// have joined this one: this machine, picked unless changed, then each
// joined one. One that is offline is listed but can't be picked.
func (f Form) WithRunOn(nodes []api.Node) Form {
	if len(nodes) == 0 {
		return f
	}
	f.runOn = []string{thisMachine()}
	f.runOnOK = []bool{true}
	f.runOnNote = []string{""}
	for _, n := range nodes {
		f.runOn = append(f.runOn, n.Name)
		f.runOnOK = append(f.runOnOK, n.Connected)
		note := ""
		for _, l := range n.Logins {
			if l == api.ClaudeLoggedOut {
				// The work still starts; its agent waits for a login.
				note = "Claude is logged out on " + n.Name + ": type /login in its agent pane"
			}
		}
		f.runOnNote = append(f.runOnNote, note)
	}
	f.pick = 0
	f.Help += "\n←/→ on run on: which machine runs it"
	return f
}

// WithBuildsOn adds the choice of where the new work's builds and tests
// run, when there are build boxes: this machine, picked unless changed,
// then each box.
func (f Form) WithBuildsOn(machines []api.Machine) Form {
	for _, m := range machines {
		if m.Cloud != nil {
			f.boxes = append(f.boxes, api.BuildBox{Provider: m.Cloud.Provider, ID: m.Cloud.ID, Name: m.Name})
		}
	}
	if len(f.boxes) > 0 {
		f.Help += "\n←/→ on builds on picks this machine or a build box (it wakes when needed)"
	}
	return f
}

// BuildsOn is the build box picked for the work's builds, or nil for
// this machine.
func (f Form) BuildsOn() *api.BuildBox {
	if f.boxPick == 0 || f.boxPick > len(f.boxes) || !f.showsBoxes() {
		return nil
	}
	b := f.boxes[f.boxPick-1]
	return &b
}

// showsBoxes reports whether the "builds on" choice is shown: there are
// boxes, and this machine runs the work.
func (f Form) showsBoxes() bool { return len(f.boxes) > 0 && f.RunOn() == "" }

// RunOn is the joined machine picked to run the work, or "" for this one.
func (f Form) RunOn() string {
	if f.pick == 0 || f.pick >= len(f.runOn) {
		return ""
	}
	return f.runOn[f.pick]
}

// fields counts the rows focus moves through: the text fields, then the
// "run on" choice when shown.
func (f Form) fields() int {
	n := len(f.values)
	if len(f.runOn) > 0 {
		n++
	}
	if f.showsBoxes() {
		n++
	}
	return n
}

// onChoice reports whether a choice ("run on" or "builds on") has the
// focus.
func (f Form) onChoice() bool { return f.focus >= len(f.values) }

// onBoxes reports whether the "builds on" choice has the focus: it comes
// after "run on" when both show.
func (f Form) onBoxes() bool {
	return f.showsBoxes() && f.focus == f.fields()-1
}

// step moves the focused choice to the next option that can be picked.
func (f *Form) step(by int) {
	if f.onBoxes() {
		n := len(f.boxes) + 1
		f.boxPick = (f.boxPick + by + n) % n
		return
	}
	n := len(f.runOn)
	for i := 1; i < n; i++ {
		next := (f.pick + by*i + n*n) % n
		if f.runOnOK[next] {
			f.pick = next
			return
		}
	}
}

// NewWorkForm asks for a summary and an optional Jira space, prefilled with
// the space used last.
func NewWorkForm(lastSpace string) Form {
	return Form{
		Title:       "+ New work",
		Help:        "keys in the summary are linked · with none, a ticket is made in the Jira space (empty: no ticket)\nctrl+v pastes a screenshot · drop an image file to attach it\nenter start · tab next field · esc cancel",
		labels:      []string{"summary", "jira space"},
		values:      []string{"", lastSpace},
		TakesImages: true,
	}
}

// AttachForm adds screenshots to a running work.
func AttachForm(summary string) Form {
	return Form{
		Title:       "Attach to: " + summary,
		Help:        "ctrl+v pastes a screenshot · drop an image file, or type its path\nenter attach · backspace on empty removes the last · esc cancel",
		labels:      []string{"image"},
		values:      []string{""},
		TakesImages: true,
	}
}

// LinkForm adds a doc (a URL and an optional title) to a work.
func LinkForm(summary string) Form {
	return Form{
		Title:  "Add a link to: " + summary,
		Help:   "paste a URL · the title is optional (empty: named from the URL)\nenter add · tab next field · esc cancel",
		labels: []string{"url", "title"},
		values: []string{"", ""},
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
		// A path typed out (not pasted) is still an image to attach.
		for i := range f.values {
			f.values[i] = f.takePaths(f.values[i])
		}
		return f.Err == "", false
	case tea.KeyTab, tea.KeyDown:
		f.focus = (f.focus + 1) % f.fields()
		return false, false
	case tea.KeyShiftTab, tea.KeyUp:
		f.focus = (f.focus + f.fields() - 1) % f.fields()
		return false, false
	}
	if f.onChoice() {
		switch {
		case k.Type == tea.KeyRight, k.Type == tea.KeySpace, k.String() == "l":
			f.step(1)
		case k.Type == tea.KeyLeft, k.String() == "h":
			f.step(-1)
		}
		return false, false
	}
	switch k.Type {
	case tea.KeyCtrlV:
		f.pasteClipboard()
		return false, false
	case tea.KeyBackspace:
		v := []rune(f.values[f.focus])
		if len(v) > 0 {
			f.values[f.focus] = string(v[:len(v)-1])
		} else if len(f.Images) > 0 {
			f.Images = f.Images[:len(f.Images)-1]
		}
	case tea.KeyCtrlU:
		f.values[f.focus] = ""
	case tea.KeyRunes, tea.KeySpace:
		text := string(k.Runes)
		if k.Paste {
			// A file dropped on the terminal arrives as a pasted path.
			text = f.takePaths(text)
		}
		f.values[f.focus] += text
	}
	return false, false
}

func (f *Form) clip() attach.Clipboard {
	if f.Clip != nil {
		return f.Clip
	}
	return attach.System()
}

// pasteClipboard attaches the clipboard's image, or pastes its text when it
// holds none.
func (f *Form) pasteClipboard() {
	f.Err = ""
	if f.TakesImages {
		data, err := f.clip().Image()
		if err == nil {
			if err := attach.Check(data); err != nil {
				f.Err = err.Error()
				return
			}
			f.Images = append(f.Images, Image{Name: fmt.Sprintf("screenshot-%d.png", len(f.Images)+1), Data: data})
			return
		}
		if !errors.Is(err, attach.ErrNoImage) {
			f.Err = err.Error()
			return
		}
	}
	text, err := f.clip().Text()
	if err != nil {
		f.Err = "nothing to paste: " + err.Error()
		return
	}
	f.values[f.focus] += f.takePaths(strings.TrimRight(text, "\n"))
}

// takePaths attaches the image files text names and returns the rest.
func (f *Form) takePaths(text string) string {
	if !f.TakesImages {
		return text
	}
	files, rest := attach.Paths(text)
	for _, p := range files {
		data, err := os.ReadFile(p)
		if err == nil {
			err = attach.Check(data)
		}
		if err != nil {
			f.Err = filepath.Base(p) + ": " + err.Error()
			continue
		}
		f.Images = append(f.Images, Image{Name: filepath.Base(p), Data: data})
	}
	return rest
}

// inner is the width text gets inside the box, or 0 for no wrapping.
func (f Form) inner() int {
	if f.Width <= 0 {
		return 0
	}
	// The box's border and padding take two cells each side.
	return max(f.Width-4, 10)
}

// wrap breaks s into lines at most width cells wide, at spaces where it can.
func wrap(s string, width int) []string {
	if width <= 0 {
		return []string{s}
	}
	return strings.Split(lipgloss.NewStyle().Width(width).Render(s), "\n")
}

// View draws the form as a box.
func (f Form) View() string {
	inner := f.inner()
	var b strings.Builder
	b.WriteString(titleStyle.Render(strings.Join(wrap(f.Title, inner), "\n")) + "\n\n")
	for i, l := range f.labels {
		cursor := " "
		val := f.values[i]
		if i == f.focus {
			cursor = focusStyle.Render(">")
			val += "_"
		}
		prefix := cursor + " " + labelStyle.Render(l+":") + " "
		width := 0
		if inner > 0 {
			width = max(inner-lipgloss.Width(prefix), 10)
		}
		// Wrapped lines hang under the value, not under the label.
		indent := strings.Repeat(" ", lipgloss.Width(prefix))
		for j, line := range wrap(val, width) {
			if j == 0 {
				b.WriteString(prefix + strings.TrimRight(line, " ") + "\n")
			} else {
				b.WriteString(indent + strings.TrimRight(line, " ") + "\n")
			}
		}
	}
	if len(f.runOn) > 0 {
		cursor := " "
		if f.onChoice() {
			cursor = focusStyle.Render(">")
		}
		var opts []string
		for i, name := range f.runOn {
			switch {
			case i == f.pick:
				opts = append(opts, focusStyle.Render("["+name+"]"))
			case !f.runOnOK[i]:
				opts = append(opts, labelStyle.Render(name+" (offline)"))
			default:
				opts = append(opts, name)
			}
		}
		b.WriteString(cursor + " " + labelStyle.Render("run on:") + " " + strings.Join(opts, "  ") + "\n")
		if f.pick < len(f.runOnNote) && f.runOnNote[f.pick] != "" {
			w := 0
			if inner > 0 {
				w = max(inner-2, 10)
			}
			for _, line := range wrap(f.runOnNote[f.pick], w) {
				b.WriteString("  " + warnStyle.Render(strings.TrimRight(line, " ")) + "\n")
			}
		}
	}
	if f.showsBoxes() {
		cursor := " "
		if f.onBoxes() {
			cursor = focusStyle.Render(">")
		}
		names := []string{thisMachine()}
		for _, bx := range f.boxes {
			names = append(names, bx.Name)
		}
		var opts []string
		for i, name := range names {
			if i == f.boxPick {
				name = focusStyle.Render("[" + name + "]")
			}
			opts = append(opts, name)
		}
		line := cursor + " " + labelStyle.Render("builds on:") + " " + strings.Join(opts, "  ")
		w := 0
		if inner > 0 {
			w = inner
		}
		b.WriteString(strings.Join(wrap(line, w), "\n") + "\n")
	}
	if len(f.Images) > 0 {
		names := make([]string, 0, len(f.Images))
		for _, im := range f.Images {
			names = append(names, im.Name)
		}
		noun := "images"
		if len(f.Images) == 1 {
			noun = "image"
		}
		b.WriteString(clipStyle.Render(strings.Join(wrap(fmt.Sprintf("📎 %d %s: %s", len(f.Images), noun, strings.Join(names, ", ")), inner), "\n")) + "\n")
	}
	var help []string
	for _, line := range strings.Split(f.Help, "\n") {
		help = append(help, wrap(line, inner)...)
	}
	// A form with no fields (a confirmation) has its text right under the
	// title's blank line.
	if len(f.labels) > 0 || len(f.Images) > 0 {
		b.WriteString("\n")
	}
	b.WriteString(labelStyle.Render(strings.Join(help, "\n")))
	if f.Err != "" {
		b.WriteString("\n" + errStyle.Render(strings.Join(wrap(f.Err, inner), "\n")))
	}
	box := boxStyle
	if inner > 0 {
		// Width counts the padding but not the border.
		box = box.Width(inner + 2)
	}
	return box.Render(b.String())
}

// lastSpaceFile remembers the Jira space the last new work used.
func lastSpaceFile() string { return filepath.Join(config.Home(), "last-jira-space") }

type popup struct {
	form   Form
	submit func(Form) error
	// notify shows a message once the popup has closed; nil shows it on
	// the tmux client.
	notify func(string)
}

// DoneError is what a submit returns when the thing was done but a step
// after it failed, such as opening a work just made. The popup closes
// anyway, so Enter can't do it twice, and the message shows outside it.
type DoneError struct{ Msg string }

func (e DoneError) Error() string { return e.Msg }

// Popup is the model of a form popup: submit runs on Enter.
func Popup(form Form, submit func(Form) error, notify func(string)) tea.Model {
	return popup{form: form, submit: submit, notify: notify}
}

// tmuxNotify shows msg on the tmux client the popup was opened from.
func tmuxNotify(msg string) {
	_ = tmux.Tmux{Socket: config.Socket()}.Command("display-message", "-d", "10000", msg).Run()
}

func (p popup) Init() tea.Cmd { return nil }

func (p popup) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	if size, ok := msg.(tea.WindowSizeMsg); ok {
		p.form.Width = size.Width
		return p, nil
	}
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
			var done DoneError
			if errors.As(err, &done) {
				notify := p.notify
				if notify == nil {
					notify = tmuxNotify
				}
				notify(done.Msg)
				return p, tea.Quit
			}
			p.form.Err = err.Error()
			return p, nil
		}
		return p, tea.Quit
	}
	return p, nil
}

func (p popup) View() string { return p.form.View() }

// applyTheme recolours the dialogs for the machine's theme, asked once:
// a dialog is open for moments.
func applyTheme(c *client.Client) (api.Appearance, error) {
	a, err := c.Appearance()
	if err == nil {
		applyColours(a.Theme)
	}
	return a, err
}

func applyColours(id string) {
	u := theme.TUIFor(id)
	col := func(s string) lipgloss.TerminalColor {
		if s == "" {
			return lipgloss.NoColor{}
		}
		return lipgloss.Color(s)
	}
	titleStyle = lipgloss.NewStyle().Bold(true).Foreground(col(u.Section))
	labelStyle = lipgloss.NewStyle().Foreground(col(u.Dim))
	errStyle = lipgloss.NewStyle().Foreground(col(u.Bad))
	clipStyle = lipgloss.NewStyle().Foreground(col(u.Node))
	warnStyle = lipgloss.NewStyle().Foreground(col(u.Head))
	tealStyle = lipgloss.NewStyle().Foreground(col(u.Box))
	goodStyle = lipgloss.NewStyle().Foreground(col(u.Good))
	dimStyle = lipgloss.NewStyle().Foreground(col(u.Dim))
	selStyle = lipgloss.NewStyle().Bold(true).Foreground(col(u.Strong))
}

// RunPopup runs `lasagna dialog new` or `lasagna dialog edit <id>`.
func RunPopup(args []string) error {
	c, err := client.Local()
	if err != nil {
		return err
	}
	a, aErr := applyTheme(c)
	if len(args) == 0 {
		args = []string{"new"}
	}
	var p popup
	switch args[0] {
	case "new":
		last, _ := os.ReadFile(lastSpaceFile())
		nodes, _ := c.Nodes()
		machines, _ := c.Machines()
		form := NewWorkForm(strings.TrimSpace(string(last))).WithRunOn(nodes).WithBuildsOn(machines)
		p = popup{form: form, submit: func(f Form) error {
			if f.Value(0) == "" {
				return errors.New("a work needs a summary")
			}
			w, err := CreateWithImages(c, api.CreateWork{Summary: f.Value(0), JiraSpace: f.Value(1), Node: f.RunOn(), BuildBox: f.BuildsOn()}, f.Images)
			if err != nil {
				return err
			}
			_ = os.WriteFile(lastSpaceFile(), []byte(strings.ToUpper(f.Value(1))+"\n"), 0o600)
			// Show the new work in the client that opened the popup. It is
			// made by now, so a failure here mustn't leave the popup open
			// for Enter to make it again.
			session, err := c.SessionFor(w)
			if err != nil {
				return DoneError{Msg: fmt.Sprintf("Made %s, but couldn't open it here: %v. Open it from the rail.", w.ID, err)}
			}
			_ = tmux.Tmux{Socket: config.Socket()}.Command("switch-client", "-t", "="+session).Run()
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
	case "attach":
		if len(args) < 2 {
			return errors.New("usage: lasagna dialog attach <work id>")
		}
		id := args[1]
		w, err := c.Get(id)
		if err != nil {
			return err
		}
		p = popup{form: AttachForm(w.Summary), submit: func(f Form) error {
			if len(f.Images) == 0 {
				return errors.New("nothing to attach: ctrl+v a screenshot or drop an image file")
			}
			for _, im := range f.Images {
				if _, err := c.AttachImage(id, im.Name, im.Data); err != nil {
					return err
				}
			}
			return nil
		}}
	case "link":
		if len(args) < 2 {
			return errors.New("usage: lasagna dialog link <work id>")
		}
		id := args[1]
		w, err := c.Get(id)
		if err != nil {
			return err
		}
		p = popup{form: LinkForm(w.Summary), submit: func(f Form) error {
			if f.Value(0) == "" {
				return errors.New("paste a URL first")
			}
			_, err := c.AddLink(id, api.AddLink{URL: f.Value(0), Title: f.Value(1), Source: api.SourceUser})
			return err
		}}
	case "complete":
		if len(args) < 2 {
			return errors.New("usage: lasagna dialog complete <work id>")
		}
		w, err := c.Get(args[1])
		if err != nil {
			return err
		}
		unsaved, err := c.Unsaved(args[1])
		if err != nil {
			return err
		}
		_, err = tea.NewProgram(completeModel{c: c, w: w, unsaved: unsaved}).Run()
		return err
	case "history":
		works, err := c.History()
		if err != nil {
			return err
		}
		_, err = tea.NewProgram(historyModel{works: works}).Run()
		return err
	case "web":
		return runWebPopup(c)
	case "theme":
		if aErr != nil {
			return aErr
		}
		_, err = tea.NewProgram(NewThemeModel(c, a)).Run()
		return err
	case "machines":
		_, err = tea.NewProgram(NewMachinesModel(c)).Run()
		return err
	case "workflows":
		_, err = tea.NewProgram(NewWorkflowsModel(c)).Run()
		return err
	case "teammates":
		_, err = tea.NewProgram(NewTeammatesModel(c)).Run()
		return err
	case "box":
		if len(args) < 2 {
			return errors.New("usage: lasagna dialog box <work id>")
		}
		w, err := c.Get(args[1])
		if err != nil {
			return err
		}
		_, err = tea.NewProgram(NewBoxModel(c, w)).Run()
		return err
	default:
		return errors.New("usage: lasagna dialog new | edit <work id> | attach <work id> | link <work id> | complete <work id> | history | web | theme | machines | workflows | teammates | box <work id>")
	}
	_, err = tea.NewProgram(p).Run()
	return err
}

// Creator is the part of the daemon's API that starts a work with images.
type Creator interface {
	Create(api.CreateWork) (api.Work, error)
	AttachImage(id, name string, data []byte) (api.Attachment, error)
	Start(id string) (api.Work, error)
}

// CreateWithImages starts a work. With images, the work is made held, the
// images are uploaded, and only then is its agent started, so its first
// prompt can name them.
func CreateWithImages(c Creator, req api.CreateWork, images []Image) (api.Work, error) {
	if len(images) == 0 {
		return c.Create(req)
	}
	req.Hold = true
	w, err := c.Create(req)
	if err != nil {
		return api.Work{}, err
	}
	for _, im := range images {
		if _, err := c.AttachImage(w.ID, im.Name, im.Data); err != nil {
			// Start it anyway: the work exists, and the error says which
			// image is missing.
			_, _ = c.Start(w.ID)
			return w, err
		}
	}
	return c.Start(w.ID)
}
