// Package bench measures what a terminal receives when the UI opens a
// dialog, closes it, and switches spaces, for the single-layer design and for
// a reproduction of the old nested-tmux design. A headless tmux client runs in
// a PTY the size of a real window and the bench counts the bytes it is sent
// and how long until they stop.
package bench

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/creack/pty"

	"github.com/vaibhavkaul/lasagna/internal/api"
	"github.com/vaibhavkaul/lasagna/internal/config"
	"github.com/vaibhavkaul/lasagna/internal/daemon"
	"github.com/vaibhavkaul/lasagna/internal/store"
	"github.com/vaibhavkaul/lasagna/internal/tmux"
)

// closeKey closes a dialog. Escape would measure Bubble Tea's wait to tell a
// lone Escape from the start of a longer key sequence, so Ctrl+C is used.
var closeKey = "\x03"

// Options sizes the run.
type Options struct {
	Cols, Rows int
	Reps       int
	Quiet      time.Duration
}

// filler fills a pane with wide coloured lines and then waits, so both
// designs repaint the same screen of agent output.
const filler = `sh -c 'i=0; while [ $i -lt 400 ]; do printf "\033[3%dm%04d lorem ipsum dolor sit amet, consectetur adipiscing elit, sed do eiusmod tempor incididunt ut labore et dolore magna aliqua; ut enim ad minim veniam, quis nostrud exercitation ullamco laboris nisi ut aliquip ex ea commodo\033[0m\n" $((i % 7 + 1)) $i; i=$((i+1)); done; exec sleep 100000'`

// client is a headless tmux client in a PTY that records what it is sent.
type client struct {
	f       *os.File
	cmd     *exec.Cmd
	mu      sync.Mutex
	chunks  []chunk
	lastAt  time.Time
	readErr error
}

type chunk struct {
	at time.Time
	n  int
}

func attach(t tmux.Tmux, session string, cols, rows int) (*client, error) {
	cmd := t.Command("attach-session", "-t", "="+session)
	cmd.Env = append(cmd.Env, "TERM=xterm-256color")
	f, err := pty.StartWithSize(cmd, &pty.Winsize{Cols: uint16(cols), Rows: uint16(rows)})
	if err != nil {
		return nil, err
	}
	c := &client{f: f, cmd: cmd}
	go func() {
		buf := make([]byte, 64*1024)
		for {
			n, err := f.Read(buf)
			if n > 0 {
				now := time.Now()
				c.mu.Lock()
				c.chunks = append(c.chunks, chunk{now, n})
				c.lastAt = now
				c.mu.Unlock()
			}
			if err != nil {
				c.mu.Lock()
				c.readErr = err
				c.mu.Unlock()
				return
			}
		}
	}()
	return c, nil
}

func (c *client) close() {
	_ = c.cmd.Process.Kill()
	_ = c.cmd.Wait()
	_ = c.f.Close()
}

// settle waits until nothing has arrived for quiet.
func (c *client) settle(quiet time.Duration) {
	deadline := time.Now().Add(15 * time.Second)
	for time.Now().Before(deadline) {
		time.Sleep(20 * time.Millisecond)
		c.mu.Lock()
		last := c.lastAt
		c.mu.Unlock()
		if !last.IsZero() && time.Since(last) > quiet {
			return
		}
	}
}

// result is one action's cost: bytes sent to the terminal and the time from
// the action to the last of them.
type result struct {
	bytes int
	ms    float64
}

// measure runs action and returns what the client received until it went
// quiet. Nothing arriving within 3 s counts as zero.
func (c *client) measure(quiet time.Duration, action func() error) (result, error) {
	c.mu.Lock()
	start := len(c.chunks)
	c.mu.Unlock()
	t0 := time.Now()
	if err := action(); err != nil {
		return result{}, err
	}
	deadline := t0.Add(15 * time.Second)
	for time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
		c.mu.Lock()
		got := len(c.chunks) > start
		last := c.lastAt
		c.mu.Unlock()
		if !got && time.Since(t0) > 3*time.Second {
			break
		}
		if got && time.Since(last) > quiet {
			break
		}
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	var r result
	var lastAt time.Time
	for _, ch := range c.chunks[start:] {
		r.bytes += ch.n
		lastAt = ch.at
	}
	if !lastAt.IsZero() {
		r.ms = float64(lastAt.Sub(t0).Microseconds()) / 1000
	}
	return r, nil
}

func (c *client) send(s string) error {
	_, err := c.f.Write([]byte(s))
	return err
}

func clientTTY(t tmux.Tmux) (string, error) {
	out, err := t.Run("list-clients", "-F", "#{client_tty}")
	if err != nil {
		return "", err
	}
	tty := strings.Split(out, "\n")[0]
	if tty == "" {
		return "", fmt.Errorf("no client on %s", t.Socket)
	}
	return tty, nil
}

// design is one setup under test.
type design struct {
	name   string
	client *client
	// open, close and switchTo act like a person on the UI.
	open, close func() error
	switchTo    func(target string) error
	targets     [2]string
	cleanup     func()
}

// Run builds both designs, measures them and prints a table.
func Run(o Options) error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	tmp, err := os.MkdirTemp("", "lasagna-bench-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmp)

	newD, err := setupNew(exe, tmp, o)
	if err != nil {
		return fmt.Errorf("single-layer setup: %w", err)
	}
	defer newD.cleanup()
	oldD, err := setupOld(exe, o, false)
	if err != nil {
		return fmt.Errorf("nested setup: %w", err)
	}
	defer oldD.cleanup()
	reD, err := setupOld(exe, o, true)
	if err != nil {
		return fmt.Errorf("nested re-attach setup: %w", err)
	}
	defer reD.cleanup()
	designs := []*design{newD, oldD, reD}

	actions := []string{"open dialog", "close dialog", "switch space"}
	results := map[string]map[string][]result{}
	for _, d := range designs {
		results[d.name] = map[string][]result{}
		d.client.settle(time.Second)
		for i := 0; i < o.Reps; i++ {
			steps := []struct {
				action string
				fn     func() error
			}{
				{"open dialog", d.open},
				{"close dialog", d.close},
				{"switch space", func() error { return d.switchTo(d.targets[1]) }},
				{"switch space", func() error { return d.switchTo(d.targets[0]) }},
			}
			for _, st := range steps {
				r, err := d.client.measure(o.Quiet, st.fn)
				if err != nil {
					return fmt.Errorf("%s %s: %w", d.name, st.action, err)
				}
				results[d.name][st.action] = append(results[d.name][st.action], r)
				time.Sleep(300 * time.Millisecond)
			}
		}
	}

	fmt.Printf("Window %dx%d, %d repetitions, medians. Time is from the action to the last byte the terminal got.\n\n", o.Cols, o.Rows, o.Reps)
	fmt.Printf("%-14s", "action")
	for _, d := range designs {
		fmt.Printf(" %22s", d.name+" bytes / ms")
	}
	fmt.Println()
	for _, a := range actions {
		fmt.Printf("%-14s", a)
		for _, d := range designs {
			b, m := median(results[d.name][a])
			fmt.Printf(" %22s", fmt.Sprintf("%d / %.1f", b, m))
		}
		fmt.Println()
	}
	return nil
}

func median(rs []result) (int, float64) {
	if len(rs) == 0 {
		return 0, 0
	}
	b := make([]int, len(rs))
	m := make([]float64, len(rs))
	for i, r := range rs {
		b[i], m[i] = r.bytes, r.ms
	}
	sort.Ints(b)
	sort.Float64s(m)
	return b[len(b)/2], m[len(m)/2]
}

// setupNew runs a real daemon in-process with two spaces, each a window of
// the rail plus the filler, and attaches a client to the first.
func setupNew(exe, tmp string, o Options) (*design, error) {
	home := filepath.Join(tmp, "home")
	t := tmux.Tmux{Socket: fmt.Sprintf("lasagna-spike-bench-%d", os.Getpid()), Config: "/dev/null"}
	token, err := config.EnsureToken(home)
	if err != nil {
		return nil, err
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, err
	}
	if err := config.WriteAddr(home, ln.Addr().String()); err != nil {
		return nil, err
	}
	db, err := store.Open(filepath.Join(tmp, "bench.db"))
	if err != nil {
		return nil, err
	}
	srv := &daemon.Server{
		Tmux:        t,
		Token:       token,
		Store:       db,
		StateDir:    home,
		RailCommand: tmux.Quote(exe) + " rail",
		PaneEnv:     []string{"LASAGNA_SPIKE_HOME=" + home, "LASAGNA_SPIKE_SOCKET=" + t.Socket},
	}
	ctx, cancel := context.WithCancel(context.Background())
	hs := &http.Server{Handler: srv.Handler()}
	go func() { _ = hs.Serve(ln) }()
	go srv.Watch(ctx)
	stop := func() {
		cancel()
		_ = hs.Close()
		_, _ = t.Run("kill-server")
		_ = db.Close()
	}
	var sessions []string
	for _, name := range []string{"bench-a", "bench-b"} {
		w, err := srv.Create(api.CreateWork{Summary: name, Command: filler})
		if err != nil {
			stop()
			return nil, err
		}
		sessions = append(sessions, w.Session)
	}
	c, err := attach(t, sessions[0], o.Cols, o.Rows)
	if err != nil {
		stop()
		return nil, err
	}
	time.Sleep(time.Second)
	tty, err := clientTTY(t)
	if err != nil {
		c.close()
		stop()
		return nil, err
	}
	return &design{
		name:   "single-layer",
		client: c,
		// The rail pane has focus, so typing reaches it as a person's keys would.
		open:     func() error { return c.send("n") },
		close:    func() error { return c.send(closeKey) },
		switchTo: func(target string) error { _, err := t.Run("switch-client", "-c", tty, "-t", "="+target); return err },
		targets:  [2]string{sessions[0], sessions[1]},
		cleanup:  func() { c.close(); stop() },
	}, nil
}

// setupOld reproduces the nested design: the agent pane is a tmux client of
// a second (inner) server, and a dialog zooms the rail pane full-window.
//
// With reattach, closing the dialog also starts the viewer pane's tmux client
// again, as the fork did when it reconciled its layout after a dialog: the
// inner server then sends its whole screen once more.
func setupOld(exe string, o Options, reattach bool) (*design, error) {
	name, suffix := "nested", "old"
	if reattach {
		name, suffix = "nested+reattach", "re"
	}
	pid := os.Getpid()
	outer := tmux.Tmux{Socket: fmt.Sprintf("lasagna-spike-bench-%s-%d", suffix, pid), Config: "/dev/null"}
	inner := tmux.Tmux{Socket: fmt.Sprintf("lasagna-spike-bench-%s-inner-%d", suffix, pid), Config: "/dev/null"}
	stop := func() {
		_, _ = outer.Run("kill-server")
		_, _ = inner.Run("kill-server")
	}
	for _, name := range []string{"inner-a", "inner-b"} {
		if _, err := inner.Run("new-session", "-d", "-s", name, "-x", "220", "-y", "60", filler); err != nil {
			stop()
			return nil, err
		}
	}
	_, _ = inner.Run("set-option", "-s", "escape-time", "0")
	_, _ = inner.Run("set-option", "-g", "status", "off")

	// tmux runs pane commands through the user's shell, and zsh reads a word
	// starting with "=" as a command path, so the target is quoted.
	viewer := "env -u TMUX tmux -L " + inner.Socket + " -f /dev/null attach-session -t " + tmux.Quote("=inner-a")
	viewerPane, err := outer.Run("new-session", "-d", "-s", "old", "-x", "220", "-y", "60", "-P", "-F", "#{pane_id}", viewer)
	if err != nil {
		stop()
		return nil, err
	}
	_, _ = outer.Run("set-option", "-s", "escape-time", "0")
	_, _ = outer.Run("set-option", "-g", "status", "off")
	pane, err := outer.Run("split-window", "-h", "-b", "-l", "34", "-t", "=old:", "-P", "-F", "#{pane_id}", tmux.Quote(exe)+" mockrail")
	if err != nil {
		stop()
		return nil, err
	}
	if _, err := outer.Run("select-pane", "-t", pane); err != nil {
		stop()
		return nil, err
	}
	c, err := attach(outer, "old", o.Cols, o.Rows)
	if err != nil {
		stop()
		return nil, err
	}
	time.Sleep(time.Second)
	innerTTY, err := clientTTY(inner)
	if err != nil {
		c.close()
		stop()
		return nil, err
	}
	current := "inner-a"
	closeDialog := func() error { return c.send(closeKey) }
	if reattach {
		closeDialog = func() error {
			if err := c.send(closeKey); err != nil {
				return err
			}
			time.Sleep(30 * time.Millisecond)
			v := "env -u TMUX tmux -L " + inner.Socket + " -f /dev/null attach-session -t " + tmux.Quote("="+current)
			if _, err := outer.Run("respawn-pane", "-k", "-t", viewerPane, v); err != nil {
				return err
			}
			time.Sleep(300 * time.Millisecond)
			innerTTY, err = clientTTY(inner)
			return err
		}
	}
	return &design{
		name:   name,
		client: c,
		open:   func() error { return c.send("n") },
		close:  closeDialog,
		switchTo: func(target string) error {
			current = target
			_, err := inner.Run("switch-client", "-c", innerTTY, "-t", "="+target)
			return err
		},
		targets: [2]string{"inner-a", "inner-b"},
		cleanup: func() { c.close(); stop() },
	}, nil
}
