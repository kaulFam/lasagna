// Package update restarts Lasagna's own parts after its binary is
// replaced: the daemon, and the rail, work pane and welcome panes of every
// session. Agent panes are never touched, so Claude keeps running.
package update

import (
	"regexp"
	"strings"

	"github.com/vaibhavkaul/lasagna/internal/api"
	"github.com/vaibhavkaul/lasagna/internal/tmux"
)

// RoleOption is the pane option that names what a Lasagna pane is.
const RoleOption = "@lasagna_role"

// Roles of Lasagna's own panes.
const (
	RoleRail     = "rail"
	RoleWorkpane = "workpane"
	RoleWelcome  = "welcome"
)

// startCommand matches the start command of a Lasagna pane made before
// panes carried RoleOption: the binary, then only the role.
var startCommand = regexp.MustCompile(`^'?[^' ]*lasagna'? (rail|workpane|welcome)$`)

// Pane is one of Lasagna's own panes.
type Pane struct {
	ID   string
	Role string
}

// Panes lists Lasagna's own panes on the server: ones marked with
// RoleOption, and older ones by their start command.
func Panes(t tmux.Tmux) ([]Pane, error) {
	out, err := t.Run("list-panes", "-a", "-F", "#{pane_id}\t#{"+RoleOption+"}\t#{pane_start_command}")
	if err != nil {
		if tmux.NoServer(err) {
			return nil, nil
		}
		return nil, err
	}
	var panes []Pane
	for _, line := range strings.Split(strings.TrimSpace(out), "\n") {
		f := strings.SplitN(line, "\t", 3)
		if len(f) < 2 || f[0] == "" {
			continue
		}
		role := f[1]
		if role == "" && len(f) == 3 {
			cmd := strings.Trim(strings.TrimSpace(f[2]), `"`)
			if m := startCommand.FindStringSubmatch(cmd); m != nil {
				role = m[1]
			}
		}
		switch role {
		case RoleRail, RoleWorkpane, RoleWelcome:
			panes = append(panes, Pane{ID: f[0], Role: role})
		}
	}
	return panes, nil
}

// Respawn restarts every Lasagna pane with command(role), marking it with
// its role, and returns how many it restarted.
func Respawn(t tmux.Tmux, command func(role string) string) (int, error) {
	panes, err := Panes(t)
	if err != nil {
		return 0, err
	}
	n := 0
	for _, p := range panes {
		if _, err := t.Run("respawn-pane", "-k", "-t", p.ID, command(p.Role)); err != nil {
			return n, err
		}
		_, _ = t.Run("set-option", "-p", "-t", p.ID, RoleOption, p.Role)
		n++
	}
	return n, nil
}

// Pending lists the approvals waiting in works, as lines to show.
func Pending(works []api.Work) []string {
	var out []string
	for _, w := range works {
		for _, a := range w.Approvals {
			out = append(out, w.ID+": "+a.Summary)
		}
	}
	return out
}
