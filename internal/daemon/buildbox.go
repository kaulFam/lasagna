package daemon

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"github.com/vaibhavkaul/lasagna/internal/work"
	"net"
	"net/http"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/vaibhavkaul/lasagna/internal/api"
	"github.com/vaibhavkaul/lasagna/internal/boxsync"
	"github.com/vaibhavkaul/lasagna/internal/cloud"
)

// A work can send its heavy commands to a build box: Lasagna's guard
// rewrites them to `lasagna box exec`, which asks the daemon to get the box
// ready (wake it, refresh its ssh login, sync the work's worktrees across)
// and then runs the command over ssh itself, streaming its output, before
// telling the daemon it's done (so files the box wrote come back, and the
// box may idle again).

// Hooks for tests.
var (
	// newMutagen makes the Mutagen runner for a state dir; tests swap the
	// binary for a stub.
	newMutagen = func(stateDir string) boxsync.Mutagen {
		return boxsync.Mutagen{DataDir: boxsync.DataDir(stateDir), SSHPath: boxsync.BinDir(stateDir)}
	}
	// sshProgram runs commands on a box for the daemon (port polling).
	sshProgram = "/usr/bin/ssh"
	// wakeTimeout bounds waiting for a stopped box to run again.
	wakeTimeout = 5 * time.Minute
	// portEvery is how often a box in use is asked for its listening ports.
	portEvery = 5 * time.Second
	// keepAliveEvery resets a busy box's idle timer.
	keepAliveEvery = 2 * time.Minute
)

// UseMutagen swaps the Mutagen runner (tests); it returns the undo.
func UseMutagen(f func(stateDir string) boxsync.Mutagen) func() {
	old := newMutagen
	newMutagen = f
	return func() { newMutagen = old }
}

// UseSSHProgram swaps the ssh the daemon runs (tests).
func UseSSHProgram(p string) func() {
	old := sshProgram
	sshProgram = p
	return func() { sshProgram = old }
}

// boxState is what the daemon keeps about one box while works use it.
type boxState struct {
	mu sync.Mutex
	// syncMu makes one caller at a time set up the box's sync sessions, so
	// two commands starting together don't both create the same session.
	syncMu sync.Mutex
	// wake is the wake under way, which other callers wait on.
	wake *wakeOp
	// hosts is the box's ssh login and when it ends.
	login cloud.SSHLogin
	// busy counts commands running; runs maps a run id to the work.
	busy int
	runs map[string]string
	// stopKeep ends the keep-alive loop while busy.
	stopKeep context.CancelFunc
	// ports maps a remote port to the local one it's forwarded to;
	// polling says the port poller runs.
	ports   map[int]int
	polling bool
}

type wakeOp struct {
	done chan struct{}
	err  error
}

type buildBoxes struct {
	mu    sync.Mutex
	boxes map[string]*boxState // by box id
}

var buildBoxStates sync.Map // *Server -> *buildBoxes

func (s *Server) buildBoxes() *buildBoxes {
	v, _ := buildBoxStates.LoadOrStore(s, &buildBoxes{boxes: map[string]*boxState{}})
	return v.(*buildBoxes)
}

func (s *Server) box(id string) *boxState {
	bb := s.buildBoxes()
	bb.mu.Lock()
	defer bb.mu.Unlock()
	b := bb.boxes[id]
	if b == nil {
		b = &boxState{runs: map[string]string{}, ports: map[int]int{}}
		bb.boxes[id] = b
	}
	return b
}

func (s *Server) mutagen() boxsync.Mutagen { return newMutagen(s.StateDir) }

// RemoteDir is where a work's worktree of repo lives on its box, relative
// to the box's home directory.
func RemoteDir(workID, repo string) string {
	return filepath.ToSlash(filepath.Join("lasagna", workID, repo))
}

// SetBuildBox sends a work's heavy commands to a build box, or (nil or an
// empty id) back to this Mac. The box must be one of this machine's build
// boxes. Moving away ends the work's sync sessions; a new box gets them on
// its first command.
func (s *Server) SetBuildBox(id string, b *api.BuildBox) (api.Work, error) {
	w, err := s.Store.Get(id)
	if err != nil {
		return api.Work{}, err
	}
	if b != nil && b.ID != "" {
		p := s.provider(b.Provider)
		if p == nil {
			return api.Work{}, errors.New(b.Provider + " isn't set up")
		}
		ctx, cancel := context.WithTimeout(context.Background(), listTimeout)
		m, err := p.Get(ctx, b.ID)
		cancel()
		if err != nil {
			return api.Work{}, fmt.Errorf("build box %s: %w", b.ID, err)
		}
		if b.Name == "" {
			b.Name = m.Name
		}
		if b.Fallback != "" && b.Fallback != api.FallbackLocal {
			return api.Work{}, errors.New(`fallback is "" (fail) or "local"`)
		}
	}
	if w.BuildBox != nil && (b == nil || b.ID != w.BuildBox.ID) {
		ctx, cancel := boxsync.Context()
		_ = s.mutagen().Terminate(ctx, boxsync.LabelWork+"="+workLabel(id))
		cancel()
	}
	if b != nil && b.ID == "" {
		b = nil
	}
	if err := s.Store.SetBuildBox(id, b); err != nil {
		return api.Work{}, err
	}
	s.forgetMachines()
	got, err := s.refreshed(id)
	if err == nil && got.Folder != "" {
		// The agent reads where its builds run in its CLAUDE.md.
		_ = work.WriteClaudeMD(got)
	}
	return got, err
}

func workLabel(id string) string { return strings.Trim(strings.ToLower(id), "-") }

// refreshed reads a work back and tells the clients it changed.
func (s *Server) refreshed(id string) (api.Work, error) {
	w, err := s.Store.Get(id)
	if err != nil {
		return api.Work{}, err
	}
	s.mu.Lock()
	s.broadcast(api.Event{Type: "updated", Work: &w})
	s.mu.Unlock()
	return w, nil
}

// errBoxWaking says a box is being woken; the caller asks again with wait.
var errBoxWaking = errors.New("waking")

// PrepareBox gets a work's box ready for a command: it wakes the box when
// it's stopped (one wake at a time; others wait for it), refreshes its ssh
// login, makes sure the work's worktrees have sync sessions and flushes
// them (this Mac's edits are on the box), and marks the box busy so it
// isn't stopped mid-run. Without wait, a box that needs waking returns
// errBoxWaking at once, so the caller can say so before it waits.
func (s *Server) PrepareBox(ctx context.Context, workID string, wait bool) (api.BoxPrepare, error) {
	w, err := s.Store.Get(workID)
	if err != nil {
		return api.BoxPrepare{}, err
	}
	if w.BuildBox == nil {
		return api.BoxPrepare{Local: true, Reason: "this work's builds run on this Mac"}, nil
	}
	b := *w.BuildBox
	out := api.BoxPrepare{Box: b}
	p := s.provider(b.Provider)
	if p == nil {
		return s.fallback(out, errors.New(b.Provider+" isn't set up"))
	}
	err = s.wakeBox(ctx, p, b.ID, wait)
	// The chat shows "Waking <box>…" while it starts, and stops once it runs.
	s.announceBox(w.ID)
	if err != nil {
		if errors.Is(err, errBoxWaking) {
			return out, err
		}
		return s.fallback(out, err)
	}
	if err := s.refreshSSH(ctx, p, b.ID); err != nil {
		return s.fallback(out, err)
	}
	out.SSHConfig = boxsync.ConfigPath(s.StateDir)
	out.Alias = boxsync.Alias(b.ID)
	out.Dirs = map[string]string{}
	mg := s.mutagen()
	st := s.box(b.ID)
	st.syncMu.Lock()
	defer st.syncMu.Unlock()
	for _, r := range w.Repos {
		if r.Worktree == "" {
			continue
		}
		remote := RemoteDir(w.ID, r.Name)
		out.Dirs[r.Worktree] = remote
		sctx, cancel := boxsync.Context()
		err := mg.Ensure(sctx, boxsync.Sync{Work: workLabel(w.ID), Repo: r.Name, BoxID: b.ID,
			Local: r.Worktree, Host: out.Alias, Remote: remote})
		cancel()
		if err != nil {
			return api.BoxPrepare{}, fmt.Errorf("starting the sync of %s: %w", r.Name, err)
		}
	}
	if len(out.Dirs) > 0 {
		fctx, cancel := boxsync.Context()
		err := mg.Flush(fctx, workLabel(w.ID))
		cancel()
		if err != nil {
			return api.BoxPrepare{}, fmt.Errorf("syncing to %s: %w", b.Name, err)
		}
	}
	out.Run = s.markBusy(p, b.ID, w.ID)
	s.announceBox(w.ID)
	s.pollPorts(p, b.ID)
	return out, nil
}

// fallback answers a box that can't be readied: the work's fallback runs
// the command here; otherwise it fails with why.
func (s *Server) fallback(out api.BoxPrepare, err error) (api.BoxPrepare, error) {
	if out.Box.Fallback == api.FallbackLocal {
		out.Local, out.Reason = true, err.Error()
		return out, nil
	}
	return api.BoxPrepare{}, fmt.Errorf("build box %s isn't available: %w", firstNonEmpty(out.Box.Name, out.Box.ID), err)
}

func firstNonEmpty(a ...string) string {
	for _, s := range a {
		if s != "" {
			return s
		}
	}
	return ""
}

// wakeBox makes sure a box runs. A stopped one is started; callers that
// come while it starts wait for the same start.
func (s *Server) wakeBox(ctx context.Context, p cloud.Provider, id string, wait bool) error {
	gctx, cancel := context.WithTimeout(ctx, listTimeout)
	m, err := p.Get(gctx, id)
	cancel()
	if err != nil {
		return err
	}
	switch m.State {
	case cloud.Running:
		return nil
	case cloud.Failed, cloud.Deleting, cloud.Gone:
		return fmt.Errorf("it's %s", m.State)
	}
	b := s.box(id)
	b.mu.Lock()
	op := b.wake
	if op == nil {
		op = &wakeOp{done: make(chan struct{})}
		b.wake = op
		go func() {
			op.err = s.startAndWait(p, id)
			b.mu.Lock()
			b.wake = nil
			b.mu.Unlock()
			close(op.done)
		}()
	}
	b.mu.Unlock()
	if !wait {
		return errBoxWaking
	}
	select {
	case <-op.done:
		return op.err
	case <-ctx.Done():
		return ctx.Err()
	}
}

// startAndWait starts a box (unless it's starting already) and waits until
// it runs.
func (s *Server) startAndWait(p cloud.Provider, id string) error {
	ctx, cancel := context.WithTimeout(context.Background(), listTimeout)
	m, err := p.Get(ctx, id)
	cancel()
	if err != nil {
		return err
	}
	if m.State == cloud.Stopped || m.State == cloud.Stopping {
		sctx, cancel := context.WithTimeout(context.Background(), time.Minute)
		err := p.Start(sctx, id)
		cancel()
		if err != nil {
			return err
		}
	}
	deadline := time.Now().Add(wakeTimeout)
	for {
		ctx, cancel := context.WithTimeout(context.Background(), listTimeout)
		m, err := p.Get(ctx, id)
		cancel()
		switch {
		case err == nil && m.State == cloud.Running:
			s.forgetMachines()
			return nil
		case err == nil && m.State == cloud.Failed:
			return errors.New("the provider says it failed: " + m.Error)
		case time.Now().After(deadline):
			return fmt.Errorf("it didn't start within %s", wakeTimeout)
		}
		time.Sleep(pollEvery)
	}
}

// refreshSSH mints a box's ssh login when it has none or it ends within
// ten minutes, and rewrites Lasagna's ssh config with every box's login.
func (s *Server) refreshSSH(ctx context.Context, p cloud.Provider, id string) error {
	b := s.box(id)
	b.mu.Lock()
	fresh := b.login.User != "" && time.Until(b.login.Expires) > 10*time.Minute
	b.mu.Unlock()
	if fresh {
		return nil
	}
	sctx, cancel := context.WithTimeout(ctx, listTimeout)
	login, err := p.SSH(sctx, id)
	cancel()
	if err != nil {
		return err
	}
	b.mu.Lock()
	b.login = login
	b.mu.Unlock()
	bb := s.buildBoxes()
	bb.mu.Lock()
	var hosts []boxsync.Host
	for bid, st := range bb.boxes {
		st.mu.Lock()
		if st.login.User != "" {
			hosts = append(hosts, boxsync.Host{Alias: boxsync.Alias(bid), Name: st.login.Host, Port: st.login.Port, User: st.login.User})
		}
		st.mu.Unlock()
	}
	bb.mu.Unlock()
	return boxsync.WriteSSH(s.StateDir, hosts)
}

// markBusy counts a command running on a box, and while any does, keeps
// the provider's idle timer from stopping it.
func (s *Server) markBusy(p cloud.Provider, id, work string) string {
	run := randomRun()
	b := s.box(id)
	b.mu.Lock()
	defer b.mu.Unlock()
	b.busy++
	b.runs[run] = work
	if b.stopKeep == nil {
		ctx, cancel := context.WithCancel(context.Background())
		b.stopKeep = cancel
		go func() {
			t := time.NewTicker(keepAliveEvery)
			defer t.Stop()
			for {
				kctx, kcancel := context.WithTimeout(ctx, listTimeout)
				_ = p.KeepAlive(kctx, id)
				kcancel()
				select {
				case <-ctx.Done():
					return
				case <-t.C:
				}
			}
		}()
	}
	return run
}

// DoneBox ends a command's run: files the box wrote come back to this Mac
// (the work's sessions flush), and the box may idle again once nothing
// runs on it.
func (s *Server) DoneBox(workID, run string) error {
	w, err := s.Store.Get(workID)
	if err != nil {
		return err
	}
	if w.BuildBox == nil {
		return nil
	}
	b := s.box(w.BuildBox.ID)
	b.mu.Lock()
	if _, ok := b.runs[run]; ok {
		delete(b.runs, run)
		b.busy--
		if b.busy <= 0 && b.stopKeep != nil {
			b.stopKeep()
			b.stopKeep = nil
		}
	}
	b.mu.Unlock()
	s.announceBox(workID)
	ctx, cancel := boxsync.Context()
	defer cancel()
	return s.mutagen().Flush(ctx, workLabel(workID))
}

// boxBusy reports how many commands run on a box.
func (s *Server) boxBusy(id string) int {
	b := s.box(id)
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.busy
}

func randomRun() string {
	var b [8]byte
	_, _ = rand.Read(b[:])
	return hex.EncodeToString(b[:])
}

// pollPorts starts, once per box, a loop that forwards each port a server
// on the box listens on to the same port on this Mac (the next free one
// when that's taken), and drops forwards for ports that closed. It ends
// when no work builds on the box any more or the box stops.
func (s *Server) pollPorts(p cloud.Provider, id string) {
	b := s.box(id)
	b.mu.Lock()
	if b.polling {
		b.mu.Unlock()
		return
	}
	b.polling = true
	b.mu.Unlock()
	mg, ssh := s.mutagen(), sshProgram
	go func() {
		defer func() {
			b.mu.Lock()
			b.polling = false
			b.mu.Unlock()
		}()
		for {
			works, _ := s.Store.BuildBoxWorks(id)
			ctx, cancel := context.WithTimeout(context.Background(), listTimeout)
			m, err := p.Get(ctx, id)
			cancel()
			if len(works) == 0 || err != nil || m.State != cloud.Running {
				s.dropForwards(mg, id)
				return
			}
			if open, err := s.listening(ssh, id); err == nil {
				s.syncForwards(mg, id, open)
			}
			time.Sleep(portEvery)
		}
	}()
}

// listening asks the box which TCP ports it listens on.
func (s *Server) listening(ssh, id string) ([]int, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, ssh, "-F", boxsync.ConfigPath(s.StateDir), "-o", "BatchMode=yes",
		boxsync.Alias(id), "ss -ltnH 2>/dev/null").Output()
	if err != nil {
		return nil, err
	}
	return ParsePorts(string(out)), nil
}

// skipPorts are a box's own: ssh and the provider's daemon.
var skipPorts = map[int]bool{22: true, 2280: true, 2281: true, 22220: true}

// ParsePorts reads `ss -ltnH`: the local port of each listening socket,
// once each, skipping the box's own ports and those below 1024.
func ParsePorts(out string) []int {
	seen := map[int]bool{}
	var ports []int
	for _, line := range strings.Split(out, "\n") {
		f := strings.Fields(line)
		if len(f) < 4 {
			continue
		}
		addr := f[3]
		i := strings.LastIndex(addr, ":")
		if i < 0 {
			continue
		}
		port, err := strconv.Atoi(addr[i+1:])
		if err != nil || port < 1024 || skipPorts[port] || seen[port] {
			continue
		}
		seen[port] = true
		ports = append(ports, port)
	}
	sort.Ints(ports)
	return ports
}

// syncForwards forwards newly opened ports and drops closed ones.
func (s *Server) syncForwards(mg boxsync.Mutagen, id string, open []int) {
	b := s.box(id)
	b.mu.Lock()
	current := map[int]int{}
	for r, l := range b.ports {
		current[r] = l
	}
	b.mu.Unlock()
	want := map[int]bool{}
	for _, r := range open {
		want[r] = true
		if _, ok := current[r]; ok {
			continue
		}
		local := freePort(r, current)
		ctx, cancel := boxsync.Context()
		err := mg.Forward(ctx, id, boxsync.Alias(id), r, local)
		cancel()
		if err == nil {
			current[r] = local
		}
	}
	for r := range current {
		if !want[r] {
			ctx, cancel := boxsync.Context()
			_ = mg.Unforward(ctx, id, r)
			cancel()
			delete(current, r)
		}
	}
	b.mu.Lock()
	b.ports = current
	b.mu.Unlock()
	s.forgetMachines()
}

func (s *Server) dropForwards(mg boxsync.Mutagen, id string) {
	b := s.box(id)
	b.mu.Lock()
	ports := b.ports
	b.ports = map[int]int{}
	b.mu.Unlock()
	for r := range ports {
		ctx, cancel := boxsync.Context()
		_ = mg.Unforward(ctx, id, r)
		cancel()
	}
}

// freePort is want when nothing on this Mac listens on it (and no other
// forward took it), else the next one that's free.
func freePort(want int, taken map[int]int) int {
	used := map[int]bool{}
	for _, l := range taken {
		used[l] = true
	}
	for p := want; p < want+200 && p < 65536; p++ {
		if used[p] {
			continue
		}
		ln, err := net.Listen("tcp", "127.0.0.1:"+strconv.Itoa(p))
		if err != nil {
			continue
		}
		ln.Close()
		return p
	}
	return want
}

// boxSync is a box's sync status for the Machines view: the works building
// on it, their sessions' health and the forwarded ports.
func (s *Server) boxSync(id string) *api.BoxSync {
	works, _ := s.Store.BuildBoxWorks(id)
	b := s.box(id)
	b.mu.Lock()
	out := &api.BoxSync{Works: works, Busy: b.busy}
	for r, l := range b.ports {
		out.Ports = append(out.Ports, api.BoxPort{Remote: r, Local: l})
	}
	b.mu.Unlock()
	sort.Slice(out.Ports, func(i, j int) bool { return out.Ports[i].Remote < out.Ports[j].Remote })
	if len(works) == 0 && len(out.Ports) == 0 {
		if out.Busy == 0 {
			return nil
		}
		return out
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if hs, err := s.mutagen().List(ctx, id); err == nil {
		for _, h := range hs {
			out.Health = append(out.Health, api.SyncHealth{Name: h.Name, Status: h.Status, Conflicts: h.Conflicts, Error: h.Error, Paused: h.Paused})
		}
	}
	return out
}

// HTTP: POST /works/{id}/box/prepare[?wait=1], POST /works/{id}/box/done.

func (s *Server) boxPrepareHandler(w http.ResponseWriter, r *http.Request) {
	wait := r.URL.Query().Get("wait") == "1"
	out, err := s.PrepareBox(r.Context(), r.PathValue("id"), wait)
	if errors.Is(err, errBoxWaking) {
		writeJSON(w, http.StatusAccepted, out)
		return
	}
	reply(w, http.StatusOK, out, err)
}

func (s *Server) boxDoneHandler(w http.ResponseWriter, r *http.Request) {
	var req api.BoxDone
	if err := decode(r, &req); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	err := s.DoneBox(r.PathValue("id"), req.Run)
	reply(w, http.StatusOK, map[string]bool{"ok": err == nil}, err)
}
