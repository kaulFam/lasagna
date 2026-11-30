package update

import (
	"fmt"
	"os"
	"os/exec"
	"strings"
	"testing"

	"github.com/vaibhavkaul/lasagna/internal/api"
	"github.com/vaibhavkaul/lasagna/internal/tmux"
)

// Respawn restarts the panes marked as Lasagna's, and older ones known by
// their start command, and never the agent's pane.
func TestRespawnOnlyLasagnaPanes(t *testing.T) {
	if _, err := exec.LookPath("tmux"); err != nil {
		t.Skip("tmux not installed")
	}
	tm := tmux.Tmux{Socket: fmt.Sprintf("lasagna-update-test-%d", os.Getpid()), Config: "/dev/null"}
	t.Cleanup(func() { _, _ = tm.Run("kill-server") })
	agent, err := tm.Run("new-session", "-d", "-s", "w-1", "-x", "120", "-y", "30", "-P", "-F", "#{pane_id}", "sleep 1000")
	if err != nil {
		t.Fatal(err)
	}
	agent = strings.TrimSpace(agent)
	// A pane whose program is gone keeps its start command for the match.
	_, _ = tm.Run("set-option", "-g", "remain-on-exit", "on")
	rail, _ := tm.Run("split-window", "-h", "-t", "=w-1:", "-P", "-F", "#{pane_id}", "sleep 1000")
	rail = strings.TrimSpace(rail)
	if _, err := tm.Run("set-option", "-p", "-t", rail, RoleOption, RoleRail); err != nil {
		t.Fatal(err)
	}
	old, _ := tm.Run("split-window", "-h", "-t", "=w-1:", "-P", "-F", "#{pane_id}", "'/x/lasagna' workpane")
	old = strings.TrimSpace(old)

	pid := func(pane string) string {
		out, _ := tm.Run("display-message", "-p", "-t", pane, "#{pane_pid}")
		return strings.TrimSpace(out)
	}
	agentPID, railPID := pid(agent), pid(rail)
	n, err := Respawn(tm, func(role string) string { return "sleep 1001" })
	if err != nil {
		t.Fatal(err)
	}
	if n != 2 {
		t.Fatalf("respawned %d panes, want the rail and the old work pane", n)
	}
	if pid(agent) != agentPID {
		t.Fatal("the agent's pane was restarted")
	}
	if pid(rail) == railPID {
		t.Fatal("the rail wasn't restarted")
	}
	if role, _ := tm.Run("show-options", "-pv", "-t", old, RoleOption); strings.TrimSpace(role) != RoleWorkpane {
		t.Fatalf("old work pane role = %q", role)
	}
}

func TestPending(t *testing.T) {
	works := []api.Work{{ID: "w-1", Approvals: []api.Approval{{Summary: "Create a ticket in B2B"}}}, {ID: "w-2"}}
	if got := Pending(works); len(got) != 1 || got[0] != "w-1: Create a ticket in B2B" {
		t.Fatalf("Pending = %q", got)
	}
}
