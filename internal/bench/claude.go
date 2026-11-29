package bench

import (
	"fmt"
	"os"
	"os/exec"
	"strings"
	"time"

	"github.com/vaibhavkaul/lasagna/internal/tmux"
)

// ClaudeOptions picks the real Claude Code conversations the redraw bench
// resumes. Nothing is ever typed into Claude: the bench only resizes, zooms,
// opens popups and switches around it.
type ClaudeOptions struct {
	Options
	Dir      string // the conversations' working directory
	SessionA string
	SessionB string
}

// claudeCmd resumes a conversation as a fork that is never written to disk,
// so the original transcript is left alone and no new one appears. (A resume
// can replay a stale background-task notification as a new turn; without
// persistence it can't leave a transcript behind.)
func claudeCmd(id string) string {
	return "claude --resume " + tmux.Quote(id) + " --fork-session --no-session-persistence"
}

// blocked reports a prompt the bench must not answer.
func blocked(screen string) string {
	for _, s := range []string{"Do you trust", "trust this folder", "Update available", "Press Enter to continue", "Select login method"} {
		if strings.Contains(screen, s) {
			return s
		}
	}
	return ""
}

// waitClaude waits until a resumed Claude has drawn its transcript and
// stopped drawing, and refuses to go on past a prompt that needs an answer.
func waitClaude(t tmux.Tmux, pane string) error {
	deadline := time.Now().Add(60 * time.Second)
	prev := ""
	stable := 0
	for time.Now().Before(deadline) {
		time.Sleep(500 * time.Millisecond)
		screen, err := t.Run("capture-pane", "-p", "-t", pane)
		if err != nil {
			return err
		}
		if b := blocked(screen); b != "" {
			return fmt.Errorf("claude is waiting on a prompt (%q); not answering it", b)
		}
		if len(strings.TrimSpace(screen)) > 200 && screen == prev {
			stable++
			if stable >= 4 {
				return nil
			}
		} else {
			stable = 0
		}
		prev = screen
	}
	return fmt.Errorf("claude did not settle in pane %s", pane)
}

// row is one measured action across repetitions.
type row struct {
	name    string
	results []result
}

// RunClaude measures what a terminal receives around a real, long Claude
// Code conversation: the agent pane changing width, the old full-window
// dialog (zooming the rail), a popup, switching spaces, and the nested
// design's zoom and viewer re-attach.
func RunClaude(o ClaudeOptions) error {
	if _, err := exec.LookPath("claude"); err != nil {
		return err
	}
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	var rows []row
	single, err := claudeSingle(exe, o)
	if err != nil {
		return fmt.Errorf("single-layer: %w", err)
	}
	rows = append(rows, single...)
	nested, err := claudeNested(exe, o)
	if err != nil {
		return fmt.Errorf("nested: %w", err)
	}
	rows = append(rows, nested...)

	fmt.Printf("Real Claude Code (resumed long conversations), window %dx%d, %d repetitions, medians, quiet %s.\n\n", o.Cols, o.Rows, o.Reps, o.Quiet)
	fmt.Printf("%-44s %12s %10s\n", "action", "bytes", "ms")
	for _, r := range rows {
		b, m := median(r.results)
		fmt.Printf("%-44s %12d %10.1f\n", r.name, b, m)
	}
	return nil
}

// space makes a session with a narrow rail pane (static) and Claude beside
// it, sized to the window so Claude starts at its final width.
func space(t tmux.Tmux, exe, name, dir, cmd string, cols, rows int) (rail, agent string, err error) {
	agent, err = t.Run("new-session", "-d", "-s", name, "-c", dir, "-x", fmt.Sprint(cols), "-y", fmt.Sprint(rows), "-P", "-F", "#{pane_id}", cmd)
	if err != nil {
		return "", "", err
	}
	rail, err = t.Run("split-window", "-h", "-b", "-l", "34", "-t", "="+name+":", "-P", "-F", "#{pane_id}", tmux.Quote(exe)+" mockrail")
	if err != nil {
		return "", "", err
	}
	_, err = t.Run("select-pane", "-t", rail)
	return rail, agent, err
}

func claudeSingle(exe string, o ClaudeOptions) ([]row, error) {
	t := tmux.Tmux{Socket: fmt.Sprintf("lasagna-spike-cbench-%d", os.Getpid()), Config: "/dev/null"}
	defer func() { _, _ = t.Run("kill-server") }()
	railA, agentA, err := space(t, exe, "claude-a", o.Dir, claudeCmd(o.SessionA), o.Cols, o.Rows)
	if err != nil {
		return nil, err
	}
	_, _ = t.Run("set-option", "-s", "escape-time", "0")
	_, _ = t.Run("set-option", "-g", "status", "off")
	if _, agentB, err := space(t, exe, "claude-b", o.Dir, claudeCmd(o.SessionB), o.Cols, o.Rows); err != nil {
		return nil, err
	} else if err := waitClaude(t, agentB); err != nil {
		return nil, err
	}
	if err := waitClaude(t, agentA); err != nil {
		return nil, err
	}
	c, err := attach(t, "claude-a", o.Cols, o.Rows)
	if err != nil {
		return nil, err
	}
	defer c.close()
	c.settle(2 * time.Second)
	tty, err := clientTTY(t)
	if err != nil {
		return nil, err
	}
	width := func(w int) func() error {
		return func() error { _, err := t.Run("resize-pane", "-t", railA, "-x", fmt.Sprint(w)); return err }
	}
	zoom := func() error { _, err := t.Run("resize-pane", "-Z", "-t", railA); return err }
	popupOpen := func() error {
		return t.Command("display-popup", "-c", tty, "-E", "-w", "70", "-h", "13", "sleep 100000").Start()
	}
	popupClose := func() error { _, err := t.Run("display-popup", "-C", "-c", tty); return err }
	sw := func(target string) func() error {
		return func() error { _, err := t.Run("switch-client", "-c", tty, "-t", "="+target); return err }
	}
	steps := []struct {
		name string
		fn   func() error
	}{
		{"single: agent pane 1 column narrower", width(35)},
		{"single: agent pane 1 column back", width(34)},
		{"single: agent pane 30 columns narrower", width(64)},
		{"single: agent pane 30 columns back", width(34)},
		{"single: zoom rail (old full-window dialog)", zoom},
		{"single: unzoom rail", zoom},
		{"single: popup open", popupOpen},
		{"single: popup close", popupClose},
		{"single: switch to other Claude space", sw("claude-b")},
		{"single: switch back", sw("claude-a")},
	}
	return runSteps(c, o.Options, steps)
}

func runSteps(c *client, o Options, steps []struct {
	name string
	fn   func() error
}) ([]row, error) {
	rows := make([]row, len(steps))
	for i, st := range steps {
		rows[i].name = st.name
	}
	for rep := 0; rep < o.Reps; rep++ {
		for i, st := range steps {
			r, err := c.measure(o.Quiet, st.fn)
			if err != nil {
				return nil, fmt.Errorf("%s: %w", st.name, err)
			}
			rows[i].results = append(rows[i].results, r)
			time.Sleep(500 * time.Millisecond)
		}
	}
	return rows, nil
}

// claudeNested is the old design: the agent pane is a tmux client of an
// inner server where Claude runs, and a dialog zooms the rail.
func claudeNested(exe string, o ClaudeOptions) ([]row, error) {
	pid := os.Getpid()
	outer := tmux.Tmux{Socket: fmt.Sprintf("lasagna-spike-cbench-outer-%d", pid), Config: "/dev/null"}
	inner := tmux.Tmux{Socket: fmt.Sprintf("lasagna-spike-cbench-inner-%d", pid), Config: "/dev/null"}
	defer func() {
		_, _ = outer.Run("kill-server")
		_, _ = inner.Run("kill-server")
	}()
	agent, err := inner.Run("new-session", "-d", "-s", "inner-a", "-c", o.Dir, "-x", fmt.Sprint(o.Cols-35), "-y", fmt.Sprint(o.Rows), "-P", "-F", "#{pane_id}", claudeCmd(o.SessionA))
	if err != nil {
		return nil, err
	}
	_, _ = inner.Run("set-option", "-s", "escape-time", "0")
	_, _ = inner.Run("set-option", "-g", "status", "off")
	if err := waitClaude(inner, agent); err != nil {
		return nil, err
	}
	viewerCmd := "env -u TMUX tmux -L " + inner.Socket + " -f /dev/null attach-session -t " + tmux.Quote("=inner-a")
	viewer, err := outer.Run("new-session", "-d", "-s", "old", "-x", fmt.Sprint(o.Cols), "-y", fmt.Sprint(o.Rows), "-P", "-F", "#{pane_id}", viewerCmd)
	if err != nil {
		return nil, err
	}
	_, _ = outer.Run("set-option", "-s", "escape-time", "0")
	_, _ = outer.Run("set-option", "-g", "status", "off")
	rail, err := outer.Run("split-window", "-h", "-b", "-l", "34", "-t", "=old:", "-P", "-F", "#{pane_id}", tmux.Quote(exe)+" mockrail")
	if err != nil {
		return nil, err
	}
	_, _ = outer.Run("select-pane", "-t", rail)
	c, err := attach(outer, "old", o.Cols, o.Rows)
	if err != nil {
		return nil, err
	}
	defer c.close()
	c.settle(2 * time.Second)
	zoom := func() error { _, err := outer.Run("resize-pane", "-Z", "-t", rail); return err }
	reattach := func() error { _, err := outer.Run("respawn-pane", "-k", "-t", viewer, viewerCmd); return err }
	width := func(w int) func() error {
		return func() error { _, err := outer.Run("resize-pane", "-t", rail, "-x", fmt.Sprint(w)); return err }
	}
	steps := []struct {
		name string
		fn   func() error
	}{
		{"nested: zoom rail (dialog open)", zoom},
		{"nested: unzoom rail (dialog close)", zoom},
		{"nested: re-attach viewer client", reattach},
		{"nested: agent pane 30 columns narrower", width(64)},
		{"nested: agent pane 30 columns back", width(34)},
	}
	return runSteps(c, o.Options, steps)
}
