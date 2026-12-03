package main

import (
	"bufio"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"syscall"

	"github.com/vaibhavkaul/lasagna/internal/client"
	"github.com/vaibhavkaul/lasagna/internal/config"
	"github.com/vaibhavkaul/lasagna/internal/macapp"
	"github.com/vaibhavkaul/lasagna/internal/release"
	"github.com/vaibhavkaul/lasagna/internal/tmux"
	"github.com/vaibhavkaul/lasagna/internal/uninstall"
	"github.com/vaibhavkaul/lasagna/internal/update"
)

// notesLines is how much of a release's notes update shows.
const notesLines = 20

func runUpdate(args []string) error {
	fs := flag.NewFlagSet("update", flag.ExitOnError)
	force := fs.Bool("force", false, "install even from a dev build, or with approvals waiting")
	restartOnly := fs.Bool("restart-only", false, "don't download: restart the daemon and Lasagna's panes on this binary")
	popup := fs.Bool("popup", false, "wait for Enter at the end (the rail's U popup)")
	_ = fs.Parse(args)
	err := doUpdate(*force, *restartOnly, os.Stdout)
	if *popup {
		if err != nil {
			fmt.Println("\nlasagna:", err)
		}
		fmt.Print("\nPress Enter to close.")
		_, _ = bufio.NewReader(os.Stdin).ReadString('\n')
		return nil
	}
	return err
}

// doUpdate installs the latest release over this binary and restarts
// Lasagna's own parts on it: the daemon, and every rail, work pane and
// welcome pane. Agents keep running.
func doUpdate(force, restartOnly bool, out io.Writer) error {
	unlock, err := updateLock(config.Home())
	if err != nil {
		return err
	}
	defer unlock()
	exe, err := release.Executable()
	if err != nil {
		return err
	}
	tag := version
	if !restartOnly {
		r, err := release.Latest()
		if err != nil {
			return err
		}
		newer, ok := release.Newer(r.Tag, version)
		switch {
		case !ok && !force:
			return fmt.Errorf("this lasagna is a %q build, which can't be compared with %s; run `lasagna update --force` to install %s", version, r.Tag, r.Tag)
		case ok && !newer && !force:
			fmt.Fprintf(out, "lasagna %s is the latest release.\n", version)
			if macapp.Missing() {
				if msg := macapp.Update(r.Tag); msg != "" {
					fmt.Fprintln(out, msg)
				}
			}
			return nil
		}
		tag = r.Tag
		fmt.Fprintf(out, "Updating lasagna %s -> %s\n\n", version, r.Tag)
		if notes := trimLines(r.Body, notesLines); notes != "" {
			fmt.Fprintln(out, notes)
		} else if r.URL != "" {
			fmt.Fprintln(out, "What's new:", r.URL)
		}
		fmt.Fprintln(out)
	}

	// An agent waiting on the user's yes would lose its request when the
	// daemon restarts.
	if c, err := client.Local(); err == nil && c.Health() == nil {
		if works, err := c.List(); err == nil {
			if pending := update.Pending(works); len(pending) > 0 && !force {
				return errors.New("approvals are waiting; answer them first, or run with --force:\n  " + strings.Join(pending, "\n  "))
			}
		}
	}

	if !restartOnly {
		path, err := release.Download(tag, filepath.Dir(exe))
		if err != nil {
			return err
		}
		if err := os.Rename(path, exe); err != nil {
			os.Remove(path)
			return fmt.Errorf("replacing %s: %w", exe, err)
		}
		fmt.Fprintf(out, "Installed %s to %s.\n", tag, exe)
		// The Mac app is optional: a failure is only a warning.
		if msg := macapp.Update(tag); msg != "" {
			fmt.Fprintln(out, msg)
		}
	}

	t := tmux.Tmux{Socket: config.Socket()}
	panes, err := update.Panes(t)
	if err != nil {
		return err
	}
	stopped, err := uninstall.StopDaemon(config.Home())
	if err != nil {
		return fmt.Errorf("stopping the daemon: %w", err)
	}
	restarted := false
	if stopped || len(panes) > 0 {
		// The new daemon reads the same database and socket, and finds the
		// works' sessions where the old one left them.
		if _, err := ensureDaemon(); err != nil {
			return err
		}
		restarted = true
	}
	n, err := update.Respawn(t, func(role string) string { return tmux.Quote(exe) + " " + role })
	if err != nil {
		return fmt.Errorf("restarting Lasagna's panes: %w", err)
	}

	from := version
	if !restartOnly {
		fmt.Fprintf(out, "\nlasagna %s -> %s.", from, tag)
	} else {
		fmt.Fprintf(out, "\nlasagna %s.", tag)
	}
	if restarted {
		fmt.Fprint(out, " Daemon restarted.")
	}
	fmt.Fprintf(out, " %d Lasagna pane%s refreshed; agents untouched.\n", n, plural(n))
	return nil
}

// updateLock makes sure one update runs at a time on this machine, whether
// it was started here, from the rail or from the main machine: it holds an
// exclusive lock on <home>/update.lock until the update ends.
func updateLock(home string) (func(), error) {
	if err := os.MkdirAll(home, 0o700); err != nil {
		return nil, err
	}
	f, err := os.OpenFile(filepath.Join(home, "update.lock"), os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, err
	}
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		f.Close()
		return nil, errors.New("an update is already running on this machine")
	}
	return func() {
		_ = syscall.Flock(int(f.Fd()), syscall.LOCK_UN)
		f.Close()
	}, nil
}

func trimLines(s string, n int) string {
	lines := strings.Split(strings.TrimSpace(s), "\n")
	if len(lines) > n {
		lines = append(lines[:n], "…")
	}
	return strings.TrimSpace(strings.Join(lines, "\n"))
}

func plural(n int) string {
	if n == 1 {
		return ""
	}
	return "s"
}
