package dialog

import (
	"fmt"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/vaibhavkaul/lasagna/internal/api"
)

var (
	tealStyle = lipgloss.NewStyle().Foreground(lipgloss.Color("37"))
	goodStyle = lipgloss.NewStyle().Foreground(lipgloss.Color("10"))
	dimStyle  = lipgloss.NewStyle().Foreground(lipgloss.Color("8"))
	selStyle  = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("15"))
)

// BoxBusy is what a build box is doing, as the Mac app says it: an action
// under way first, then setting up ("Installing tools: 3/6 installing java
// 21"). "" when nothing is under way.
func BoxBusy(b api.CloudBox) string {
	if r := b.Resize; r != nil && r.State != api.ResizeFailed {
		name := r.NewName
		if name == "" {
			name = "the new box"
		}
		switch r.State {
		case api.ResizeCreating:
			return "Resizing: making " + name + "…"
		case api.ResizeInstalling:
			if r.Step != "" {
				return "Resizing: installing " + name + ": " + r.Step
			}
			return "Resizing: installing " + name + "…"
		case api.ResizeMoving:
			return "Resizing: moving works…"
		case api.ResizeDeleting:
			return "Resizing: deleting the old box…"
		}
		return "Resizing…"
	}
	switch b.Pending {
	case api.PendingDeleting:
		return "Deleting…"
	case api.PendingStopping:
		return "Stopping…"
	case api.PendingStarting:
		return "Starting…"
	}
	switch b.State {
	case api.CloudStarting:
		return "Starting…"
	case api.CloudStopping:
		return "Stopping…"
	case api.CloudDeleting:
		return "Deleting…"
	case api.CloudRunning:
		switch b.Phase {
		case api.PhaseCreating:
			return "Creating…"
		case api.PhaseInstalling:
			if b.SetupStep != "" {
				return "Installing tools: " + b.SetupStep
			}
			return "Installing tools…"
		}
	}
	return ""
}

// BoxState is a build box's state in a word or two: what's under way, else
// Ready, Setup failed, Setup not confirmed, Stopped or Failed.
func BoxState(b api.CloudBox) string {
	if busy := BoxBusy(b); busy != "" {
		return busy
	}
	switch b.State {
	case api.CloudRunning:
		switch b.Phase {
		case api.PhaseFailed:
			return "Setup failed"
		case api.PhaseUnconfirmed:
			return "Setup not confirmed"
		}
		return "Ready"
	case api.CloudStopped:
		return "Stopped"
	case api.CloudFailed:
		return "Failed"
	}
	if b.State == "" {
		return "Unknown"
	}
	return strings.ToUpper(b.State[:1]) + b.State[1:]
}

// boxDot is a build box's state at a glance: green when ready, amber
// while something is under way or went wrong, grey when stopped.
func boxDot(b api.CloudBox) string {
	switch {
	case BoxBusy(b) != "":
		return warnStyle.Render("◌")
	case b.State == api.CloudRunning && b.Phase != api.PhaseFailed && b.Phase != api.PhaseUnconfirmed:
		return goodStyle.Render("●")
	case b.State == api.CloudFailed || b.State == api.CloudRunning:
		return warnStyle.Render("●")
	}
	return dimStyle.Render("○")
}

// BoxPrice is a build box's cost: "$0.92/h running · ~$1.18/mo stopped".
func BoxPrice(b api.CloudBox) string {
	run := fmt.Sprintf("$%.2f/h running", b.PricePerHour)
	if b.StoppedPerHour <= 0 {
		return run + " · storage billed while stopped"
	}
	return run + fmt.Sprintf(" · ~$%.2f/mo stopped", b.StoppedPerHour*730)
}

// boxSize is "8 vCPU · 16 GiB · 20 GiB disk".
func boxSize(b api.CloudBox) string {
	return fmt.Sprintf("%d vCPU · %d GiB · %d GiB disk", b.VCPU, b.MemoryGiB, b.DiskGiB)
}

// syncRepo is the repo of a sync session: "web" from "lasagna-w-cac8-web".
func syncRepo(session string) string {
	parts := strings.Split(session, "-")
	if len(parts) >= 4 {
		return strings.Join(parts[3:], "-")
	}
	return session
}

// syncState is one sync session's health in words.
func syncState(h api.SyncHealth) string {
	switch {
	case h.Error != "":
		return h.Error
	case h.Paused:
		return "paused"
	case h.Conflicts == 1:
		return h.Status + " · 1 conflict (this Mac's copy kept)"
	case h.Conflicts > 1:
		return fmt.Sprintf("%s · %d conflicts (this Mac's copy kept)", h.Status, h.Conflicts)
	}
	return h.Status
}

// gb is bytes as GB, one decimal under 10.
func gb(b uint64) string {
	g := float64(b) / (1 << 30)
	if g < 10 {
		return fmt.Sprintf("%.1f GB", g)
	}
	return fmt.Sprintf("%.0f GB", g)
}

// seen is when an offline machine was last connected: "seen 3h ago".
func seen(at int64, now time.Time) string {
	if at <= 0 {
		return "never connected"
	}
	d := now.Sub(time.Unix(at, 0))
	switch {
	case d < time.Minute:
		return "seen just now"
	case d < time.Hour:
		return fmt.Sprintf("seen %dm ago", int(d.Minutes()))
	case d < 24*time.Hour:
		return fmt.Sprintf("seen %dh ago", int(d.Hours()))
	}
	return fmt.Sprintf("seen %dd ago", int(d.Hours()/24))
}

// MachinesClient is the part of the daemon's API the machines popup uses.
type MachinesClient interface {
	Machines() ([]api.Machine, error)
	List() ([]api.Work, error)
	CloudMachine(provider, id, action string) error
	ResizeBox(provider, id string, req api.ResizeBox) error
}

// resizeSizes are the sizes z offers for a box, as vCPU and GiB.
var resizeSizes = [][2]int{{2, 4}, {4, 8}, {8, 16}, {8, 32}, {16, 32}, {16, 64}}

// machinesModel is the machines popup: this Mac and joined machines with
// how busy they are, then the build boxes with their state, size, price,
// the works building on them, their sync and forwarded ports. s starts or
// stops the selected box, r re-runs its setup, D destroys it after a y.
type machinesModel struct {
	c        MachinesClient
	machines []api.Machine
	// summaries are the works' summaries by id, for the works building on
	// a box.
	summaries map[string]string
	cursor    int
	width     int
	height    int
	err       string
	note      string
	// destroy is the box waiting for y before it's destroyed, or "".
	destroy string
	// resize is the box whose new size z is choosing, or "", and size the
	// index in resizeSizes offered.
	resize string
	size   int
	now    func() time.Time
}

type machinesMsg struct {
	machines []api.Machine
	works    []api.Work
	err      error
}

type machinesTick struct{}

// NewMachinesModel is the machines popup for c, read once before it shows.
func NewMachinesModel(c MachinesClient) tea.Model {
	m := machinesModel{c: c, now: time.Now}
	return m.take(m.load()().(machinesMsg))
}

func (m machinesModel) load() tea.Cmd {
	return func() tea.Msg {
		ms, err := m.c.Machines()
		works, _ := m.c.List()
		return machinesMsg{ms, works, err}
	}
}

func (m machinesModel) take(msg machinesMsg) machinesModel {
	if msg.err != nil {
		m.err = msg.err.Error()
		return m
	}
	m.machines = msg.machines
	m.summaries = map[string]string{}
	for _, w := range msg.works {
		m.summaries[w.ID] = w.Summary
	}
	if m.cursor >= len(m.machines) {
		m.cursor = max(len(m.machines)-1, 0)
	}
	return m
}

// Init reads the machines again every few seconds, as the Mac app's
// Machines settings do, so a box starting or stopping shows its progress.
func (m machinesModel) Init() tea.Cmd {
	return tea.Tick(4*time.Second, func(time.Time) tea.Msg { return machinesTick{} })
}

func (m machinesModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
	case machinesTick:
		return m, tea.Batch(m.load(), m.Init())
	case machinesMsg:
		return m.take(msg), nil
	case tea.KeyMsg:
		if m.resize != "" {
			id := m.resize
			switch msg.String() {
			case "z":
				m.size = (m.size + 1) % len(resizeSizes)
				return m, nil
			case "y":
				m.resize = ""
				if b, ok := m.box(); ok && b.ID == id {
					sz := resizeSizes[m.size]
					if err := m.c.ResizeBox(b.Provider, b.ID, api.ResizeBox{VCPU: sz[0], MemoryGiB: sz[1]}); err != nil {
						m.err = err.Error()
						return m, nil
					}
					m.note = fmt.Sprintf("Resizing %s to %d vCPU · %d GiB: a new box takes its place…", m.machines[m.cursor].Name, sz[0], sz[1])
					return m, m.load()
				}
			}
			m.resize = ""
			return m, nil
		}
		if m.destroy != "" {
			id := m.destroy
			m.destroy = ""
			if msg.String() == "y" {
				if b, ok := m.box(); ok && b.ID == id {
					return m.act(b, "delete", "Destroying "+m.machines[m.cursor].Name+"…")
				}
			}
			return m, nil
		}
		m.err, m.note = "", ""
		switch msg.String() {
		case "esc", "ctrl+c", "q":
			return m, tea.Quit
		case "j", "down":
			if m.cursor < len(m.machines)-1 {
				m.cursor++
			}
		case "k", "up":
			if m.cursor > 0 {
				m.cursor--
			}
		case "s":
			b, ok := m.box()
			switch {
			case !ok:
				m.err = "s starts or stops a build box: pick one with j/k"
			case BoxBusy(b) != "":
				m.err = "wait for it: " + BoxBusy(b)
			case b.State == api.CloudStopped:
				return m.act(b, "start", "Starting "+m.machines[m.cursor].Name+"…")
			case b.State == api.CloudRunning:
				if b.Sync != nil && b.Sync.Busy > 0 {
					m.err = "a command is running on it: stop it once that finishes"
					return m, nil
				}
				return m.act(b, "stop", "Stopping "+m.machines[m.cursor].Name+"…")
			}
		case "r":
			b, ok := m.box()
			switch {
			case !ok:
			case BoxBusy(b) != "":
				m.err = "wait for it: " + BoxBusy(b)
			case b.State == api.CloudRunning && (b.Phase == api.PhaseReady || b.Phase == api.PhaseFailed || b.Phase == api.PhaseUnconfirmed):
				return m.act(b, "setup", "Running its setup again…")
			default:
				m.err = "setup re-runs on a running box"
			}
		case "z":
			b, ok := m.box()
			switch {
			case !ok:
				m.err = "z resizes a build box: pick one with j/k"
			case BoxBusy(b) != "":
				m.err = "wait for it: " + BoxBusy(b)
			default:
				m.resize, m.size = b.ID, 0
				for i, sz := range resizeSizes {
					if sz[0] > b.VCPU || (sz[0] == b.VCPU && sz[1] > b.MemoryGiB) {
						m.size = i
						break
					}
				}
			}
		case "D":
			if b, ok := m.box(); ok && BoxBusy(b) == "" {
				m.destroy = b.ID
			}
		}
	}
	return m, nil
}

// act asks the daemon to start, stop, set up or destroy a box. The daemon
// answers at once and keeps the action pending; the next read shows it.
func (m machinesModel) act(b api.CloudBox, action, note string) (tea.Model, tea.Cmd) {
	if err := m.c.CloudMachine(b.Provider, b.ID, action); err != nil {
		m.err = err.Error()
		return m, nil
	}
	m.note = note
	return m, m.load()
}

// box is the selected machine's cloud box, when it's a build box.
func (m machinesModel) box() (api.CloudBox, bool) {
	if m.cursor < len(m.machines) && m.machines[m.cursor].Cloud != nil {
		return *m.machines[m.cursor].Cloud, true
	}
	return api.CloudBox{}, false
}

func (m machinesModel) View() string {
	f := Form{Title: "Machines", Width: m.width, Err: m.err}
	inner := f.inner()
	if inner <= 0 {
		inner = 78
	}
	var lines []string
	from, to := -1, -1
	add := func(i int, block []string) {
		if i == m.cursor {
			from, to = len(lines), len(lines)+len(block)-1
		}
		lines = append(lines, block...)
	}
	heading := func(s string) {
		if len(lines) > 0 {
			lines = append(lines, "")
		}
		lines = append(lines, labelStyle.Render(s))
	}
	heading("Lasagna machines")
	for i, mc := range m.machines {
		if mc.Kind != api.KindBuild && mc.Cloud == nil {
			add(i, m.lasagnaBlock(i, mc, inner))
		}
	}
	heading("Build boxes")
	n := 0
	for i, mc := range m.machines {
		if mc.Kind == api.KindBuild || mc.Cloud != nil {
			add(i, m.boxBlock(i, mc, inner))
			n++
		}
	}
	if n == 0 {
		lines = append(lines, dimStyle.Render("  none yet: make one in the Mac app, Settings > Machines"))
	}
	if m.note != "" {
		lines = append(lines, "", m.note)
	}
	keys := "j/k move · s start/stop box · r re-run setup · z resize · D destroy · esc close"
	if b, ok := m.box(); ok && m.resize == b.ID {
		sz := resizeSizes[m.size]
		keys = warnStyle.Render(fmt.Sprintf("resize %s to %d vCPU · %d GiB? z next size · y resize · any other key cancels (a new box replaces it and its works move over)", m.machines[m.cursor].Name, sz[0], sz[1]))
	} else if b, ok := m.box(); ok && m.destroy == b.ID {
		keys = warnStyle.Render("destroy " + m.machines[m.cursor].Name + " and everything on its disk at " + b.Provider + "? y/n (your repos here aren't touched)")
	}
	// The popup's border, padding, title and help take about 8 lines.
	room := m.height - 8
	if room > 3 && len(lines) > room {
		start := 0
		if to >= room {
			start = min(to-room+1, from)
		}
		lines = lines[start:min(start+room, len(lines))]
	}
	f.Help = strings.Join(append(lines, "", keys), "\n")
	return f.View()
}

func (m machinesModel) lead(i int, dot, name string) string {
	mark := "  "
	if i == m.cursor {
		mark = focusStyle.Render("▸ ")
		name = selStyle.Render(name)
	}
	return mark + dot + " " + name
}

// lasagnaBlock is this Mac or a joined machine: online or when it was
// last seen, its version, and how busy it is.
func (m machinesModel) lasagnaBlock(i int, mc api.Machine, inner int) []string {
	dot := dimStyle.Render("○")
	state := seen(mc.LastSeen, m.now())
	if mc.Online {
		dot, state = goodStyle.Render("●"), "online"
	}
	head := m.lead(i, dot, mc.Name)
	if mc.This {
		head += dimStyle.Render("  this machine")
	}
	head += dimStyle.Render("  " + state)
	if mc.Version != "" {
		head += dimStyle.Render("  " + mc.Version)
	}
	out := []string{head}
	st := mc.Stats
	if st == nil {
		if mc.Online {
			out = append(out, dimStyle.Render("    runs an older Lasagna that can't say how busy it is"))
		}
		return out
	}
	usage := fmt.Sprintf("CPU %.1f load · %d cores   Mem %s of %s   Disk %s free",
		st.Load1, st.Cores, gb(st.MemUsed), gb(st.MemTotal), gb(st.DiskFree))
	if st.Battery != nil {
		usage += fmt.Sprintf("   %d%%", st.Battery.Percent)
		if st.Battery.OnBattery {
			usage += " on battery"
		}
	}
	room := fmt.Sprintf("room for about %d more agent%s", st.Room, plural(st.Room))
	if st.Room <= 0 {
		room = warnStyle.Render("no room for more agents")
	}
	if st.RoomReason != "" {
		room += dimStyle.Render(" (" + st.RoomReason + ")")
	}
	out = append(out,
		dimStyle.Render("    "+truncate(usage, inner-4)),
		dimStyle.Render(fmt.Sprintf("    %d works · %d working · %d waiting · ", st.Works, st.Working, st.Waiting))+room)
	return out
}

// boxBlock is a build box: its provider and state, size, price, what it
// was made for, the works building on it, its sync and forwarded ports.
func (m machinesModel) boxBlock(i int, mc api.Machine, inner int) []string {
	b := mc.Cloud
	if b == nil {
		return []string{m.lead(i, dimStyle.Render("○"), mc.Name)}
	}
	head := m.lead(i, boxDot(*b), tealStyle.Render("▣ ")+mc.Name) + dimStyle.Render("  "+b.Provider+" · ") + BoxState(*b)
	out := []string{head, dimStyle.Render("    " + truncate(boxSize(*b), inner-4))}
	cost := BoxPrice(*b)
	if b.CostSoFar >= 0.005 {
		cost += fmt.Sprintf(" · $%.2f so far", b.CostSoFar)
	}
	if b.AutoStopMinutes > 0 {
		cost += " · stops after " + minutes(b.AutoStopMinutes) + " idle"
	}
	out = append(out, dimStyle.Render("    "+truncate(cost, inner-4)))
	if len(b.Repos) > 0 {
		out = append(out, dimStyle.Render("    for "+truncate(strings.Join(b.Repos, ", "), inner-8)))
	}
	if s := b.Sync; s != nil {
		for _, id := range s.Works {
			line := "    builds " + id
			if sum := m.summaries[id]; sum != "" {
				line += " " + sum
			}
			out = append(out, truncate(line, inner))
		}
		if s.Busy > 0 {
			out = append(out, tealStyle.Bold(true).Render(fmt.Sprintf("    %d command%s running", s.Busy, plural(s.Busy))))
		}
		for _, h := range s.Health {
			dot := goodStyle.Render("●")
			switch {
			case h.Error != "":
				dot = errStyle.Render("●")
			case h.Paused:
				dot = dimStyle.Render("●")
			case h.Conflicts > 0:
				dot = warnStyle.Render("●")
			}
			out = append(out, "    "+dot+dimStyle.Render(" sync "+truncate(syncRepo(h.Name)+": "+syncState(h), inner-11)))
		}
		if len(s.Ports) > 0 {
			var ps []string
			for _, p := range s.Ports {
				ps = append(ps, fmt.Sprintf("localhost:%d", p.Local))
			}
			out = append(out, dimStyle.Render("    ports ")+truncate(strings.Join(ps, " "), inner-10))
		}
	}
	busy := BoxBusy(*b)
	if busy == "" && (b.Phase == api.PhaseFailed || b.State == api.CloudFailed) {
		e := b.Error
		if e == "" {
			e = "it didn't come up"
		}
		out = append(out, errStyle.Render("    "+truncate(e, inner-4)))
	}
	if busy == "" && b.Phase == api.PhaseUnconfirmed {
		out = append(out, warnStyle.Render("    its tools aren't confirmed installed: r re-runs setup"))
	}
	if busy == "" && b.Resize != nil && b.Resize.State == api.ResizeFailed {
		out = append(out, errStyle.Render("    "+truncate("resize failed: "+b.Resize.Error, inner-4)))
	}
	if busy == "" && b.ActionError != "" {
		out = append(out, errStyle.Render("    "+truncate(b.ActionError, inner-4)))
	}
	return out
}

// minutes is "30 min" or "2 h".
func minutes(n int) string {
	if n < 60 {
		return fmt.Sprintf("%d min", n)
	}
	return fmt.Sprintf("%d h", n/60)
}

// truncate cuts s to n cells, ending with … when cut.
func truncate(s string, n int) string {
	r := []rune(s)
	if n <= 0 || len(r) <= n {
		return s
	}
	return string(r[:n-1]) + "…"
}

// BoxClient is the part of the daemon's API the build box picker uses.
type BoxClient interface {
	Machines() ([]api.Machine, error)
	SetBuildBox(id string, b *api.BuildBox) (api.Work, error)
}

// boxModel picks where a work's heavy commands run: this Mac, or one of
// the build boxes, which wakes when a command needs it.
type boxModel struct {
	c     BoxClient
	work  api.Work
	boxes []api.Machine
	// cursor 0 is this Mac, then each box.
	cursor int
	width  int
	err    string
}

// NewBoxModel is the build box picker for a work, on its current choice.
func NewBoxModel(c BoxClient, w api.Work) tea.Model {
	m := boxModel{c: c, work: w}
	ms, err := c.Machines()
	if err != nil {
		m.err = err.Error()
	}
	for _, mc := range ms {
		if mc.Cloud != nil {
			m.boxes = append(m.boxes, mc)
			if w.BuildBox != nil && w.BuildBox.ID == mc.Cloud.ID {
				m.cursor = len(m.boxes)
			}
		}
	}
	return m
}

func (m boxModel) Init() tea.Cmd { return nil }

func (m boxModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width = msg.Width
	case tea.KeyMsg:
		m.err = ""
		switch msg.String() {
		case "esc", "ctrl+c", "q":
			return m, tea.Quit
		case "j", "down":
			if m.cursor < len(m.boxes) {
				m.cursor++
			}
		case "k", "up":
			if m.cursor > 0 {
				m.cursor--
			}
		case "enter":
			var b *api.BuildBox
			if m.cursor > 0 {
				mc := m.boxes[m.cursor-1]
				b = &api.BuildBox{Provider: mc.Cloud.Provider, ID: mc.Cloud.ID, Name: mc.Name}
			}
			if _, err := m.c.SetBuildBox(m.work.ID, b); err != nil {
				m.err = err.Error()
				return m, nil
			}
			return m, tea.Quit
		}
	}
	return m, nil
}

func (m boxModel) View() string {
	f := Form{Title: "Builds run on", Width: m.width, Err: m.err}
	inner := f.inner()
	if inner <= 0 {
		inner = 78
	}
	lines := []string{labelStyle.Render(truncate(m.work.Summary, inner)), ""}
	row := func(i int, text string) {
		mark := "  "
		if i == m.cursor {
			mark = focusStyle.Render("▸ ")
			text = selStyle.Render(text)
		}
		lines = append(lines, mark+text)
	}
	here := thisMachine()
	if m.work.BuildBox == nil || m.work.BuildBox.ID == "" {
		here += dimStyle.Render("  (now)")
	}
	row(0, "⌂ "+here)
	for i, mc := range m.boxes {
		text := "▣ " + mc.Name
		if m.work.BuildBox != nil && m.work.BuildBox.ID == mc.Cloud.ID {
			text += dimStyle.Render("  (now)")
		}
		text += dimStyle.Render("  " + BoxState(*mc.Cloud) + " · " + fmt.Sprintf("$%.2f/h", mc.Cloud.PricePerHour))
		row(i+1, text)
	}
	lines = append(lines, "")
	switch {
	case len(m.boxes) == 0:
		lines = append(lines, dimStyle.Render("No build boxes yet: make one in the Mac app, Settings > Machines."))
	case m.cursor == 0:
		lines = append(lines, dimStyle.Render("Claude runs everything here."))
	default:
		lines = append(lines, dimStyle.Render("Claude stays here; builds and tests run on the box, which wakes when needed."))
	}
	lines = append(lines, "", "j/k move · enter choose · esc cancel")
	f.Help = strings.Join(lines, "\n")
	return f.View()
}
