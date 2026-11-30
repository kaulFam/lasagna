// Package migrate moves the state of the first builds of the rewrite
// (~/.lasagna-spike, tmux socket lasagna-spike) to ~/.lasagna, once.
package migrate

import (
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"strings"
	"time"

	"github.com/vaibhavkaul/lasagna/internal/config"
	"github.com/vaibhavkaul/lasagna/internal/store"
	"github.com/vaibhavkaul/lasagna/internal/tmux"
	"github.com/vaibhavkaul/lasagna/internal/work"
)

// Options say what to move where. Zero values mean the real locations.
type Options struct {
	From, To string
	// Socket is the old tmux socket, checked for works still running.
	Socket string
}

// Run moves From to To when To doesn't exist and From does. It refuses
// while the old daemon answers or works still run on the old tmux socket,
// since moving state from under them would break both. It returns whether
// it moved anything.
func Run(o Options, out io.Writer) (bool, error) {
	if o.From == "" {
		o.From = config.LegacyHome()
	}
	if o.To == "" {
		o.To = config.Home()
	}
	if o.Socket == "" {
		o.Socket = config.LegacySocket
	}
	if _, err := os.Stat(o.To); err == nil {
		return false, nil
	}
	if _, err := os.Stat(o.From); err != nil {
		return false, nil
	}
	if daemonAlive(o.From) {
		return false, fmt.Errorf("an older Lasagna daemon is still running from %s; stop it first (pkill -f 'lasagna daemon'), then run this again", o.From)
	}
	if sessions, _ := (tmux.Tmux{Socket: o.Socket}).Run("list-sessions", "-F", "#{session_name}"); strings.TrimSpace(sessions) != "" {
		return false, fmt.Errorf("works from %s are still running on tmux socket %q; end them first (tmux -L %s kill-server), then run this again", o.From, o.Socket, o.Socket)
	}
	if err := os.Rename(o.From, o.To); err != nil {
		return false, fmt.Errorf("moving %s to %s: %w", o.From, o.To, err)
	}
	if err := repoint(o.From, o.To); err != nil {
		return true, fmt.Errorf("moved %s to %s, but updating its works failed: %w", o.From, o.To, err)
	}
	fmt.Fprintf(out, "Moved Lasagna's state from %s to %s.\n", o.From, o.To)
	return true, nil
}

// daemonAlive reports whether something answers on the old state's unix
// socket.
func daemonAlive(home string) bool {
	c, err := net.DialTimeout("unix", config.HookSocket(home), 300*time.Millisecond)
	if err != nil {
		return false
	}
	c.Close()
	return true
}

// repoint updates the stored paths, repairs each moved worktree's link to
// its main checkout, and rewrites each work's CLAUDE.md.
func repoint(from, to string) error {
	db, err := store.Open(config.DBPath(to))
	if err != nil {
		return err
	}
	defer db.Close()
	if err := db.RewritePrefix(from, to); err != nil {
		return err
	}
	works, err := db.List()
	if err != nil {
		return err
	}
	var errs []error
	for _, w := range works {
		for _, r := range w.Repos {
			// A worktree's .git file and its main checkout's record of it both
			// name the old path; repair rewrites both.
			if out, err := exec.Command("git", "-C", r.Path, "worktree", "repair", r.Worktree).CombinedOutput(); err != nil {
				errs = append(errs, fmt.Errorf("git worktree repair %s: %w: %s", r.Worktree, err, strings.TrimSpace(string(out))))
			}
		}
		if _, err := os.Stat(w.Folder); err == nil {
			if err := work.WriteClaudeMD(w); err != nil {
				errs = append(errs, err)
			}
		}
	}
	return errors.Join(errs...)
}
