// Package helpers finds the other models a work's agent can hand tasks to
// through brigade (github.com/sddamico/brigade): whether brigade and the
// CLIs its agents run in are installed and logged in, and brigade's roster.
// Claude stays each work's lead agent; brigade runs a task on another model
// in that model's own CLI and returns its reply.
package helpers

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/vaibhavkaul/lasagna/internal/api"
)

// The CLIs helpers use: brigade itself, and the harnesses of its built-in
// roster's non-Claude accounts.
const (
	Brigade = "brigade"
	Codex   = "codex"
	Agy     = "agy"
)

// Finder finds the CLIs and asks brigade for its roster. Tests replace
// LookPath, Run and Home.
type Finder struct {
	LookPath func(string) (string, error)
	// Run runs a command and returns its standard output.
	Run  func(ctx context.Context, name string, args ...string) ([]byte, error)
	Home string
}

// Default is the Finder for this machine.
func Default() Finder {
	home, _ := os.UserHomeDir()
	return Finder{
		LookPath: exec.LookPath,
		Run: func(ctx context.Context, name string, args ...string) ([]byte, error) {
			return exec.CommandContext(ctx, name, args...).Output()
		},
		Home: home,
	}
}

// Tools reports brigade, Codex CLI and Antigravity's CLI: installed or
// not, and logged in where that is cheap to tell without running them.
func (f Finder) Tools() []api.HelperTool {
	tool := func(name, title string) api.HelperTool {
		t := api.HelperTool{Name: name, Title: title}
		if p, err := f.LookPath(name); err == nil {
			t.Installed, t.Path = true, p
		}
		return t
	}
	brigade := tool(Brigade, "brigade")
	codex := tool(Codex, "Codex CLI")
	if codex.Installed {
		// Codex keeps its login in $CODEX_HOME/auth.json.
		dir := os.Getenv("CODEX_HOME")
		if dir == "" {
			dir = filepath.Join(f.Home, ".codex")
		}
		_, err := os.Stat(filepath.Join(dir, "auth.json"))
		in := err == nil
		codex.LoggedIn = &in
	}
	agy := tool(Agy, "Antigravity CLI")
	return []api.HelperTool{brigade, codex, agy}
}

// Roster asks brigade for its agents (`brigade agents --json`), within a
// few seconds.
func (f Finder) Roster(path string) ([]api.HelperAgent, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	out, err := f.Run(ctx, path, "agents", "--json")
	if err != nil {
		return nil, err
	}
	return ParseRoster(out)
}

// ParseRoster reads `brigade agents --json`: {"agents": [{name,
// description, best_for, free, routes: [{harness, product, model, state,
// ...}]}]}. A route's state is brigade's own word (free, full, a limit),
// kept as given.
func ParseRoster(b []byte) ([]api.HelperAgent, error) {
	var report struct {
		Agents []struct {
			Name        string `json:"name"`
			Description string `json:"description"`
			BestFor     string `json:"best_for"`
			Free        bool   `json:"free"`
			Benchmark   struct {
				CostPerTask float64 `json:"cost_per_task"`
			} `json:"benchmark"`
			Routes []struct {
				Harness string `json:"harness"`
				Product string `json:"product"`
				Model   string `json:"model"`
				State   string `json:"state"`
				Running int    `json:"running"`
			} `json:"routes"`
		} `json:"agents"`
	}
	if err := json.Unmarshal(b, &report); err != nil {
		return nil, err
	}
	out := make([]api.HelperAgent, 0, len(report.Agents))
	for _, a := range report.Agents {
		h := api.HelperAgent{Name: a.Name, Description: a.Description, BestFor: a.BestFor, Free: a.Free,
			CostPerTask: a.Benchmark.CostPerTask}
		if len(a.Routes) > 0 {
			r := a.Routes[0]
			h.Harness, h.Product, h.Model, h.State, h.Running = r.Harness, r.Product, r.Model, r.State, r.Running
		}
		out = append(out, h)
	}
	return out, nil
}

// Allowed is the roster's agents a work may use: those in allowed, or all
// of them when allowed is empty, sorted by name.
func Allowed(roster []api.HelperAgent, allowed []string) []string {
	keep := map[string]bool{}
	for _, a := range allowed {
		keep[strings.TrimSpace(a)] = true
	}
	var names []string
	for _, a := range roster {
		if len(keep) == 0 || keep[a.Name] {
			names = append(names, a.Name)
		}
	}
	sort.Strings(names)
	return names
}

// MCPServer is brigade's MCP server, as an entry of a --mcp-config.
func MCPServer(path string) map[string]any {
	return map[string]any{"type": "stdio", "command": path, "args": []string{"mcp"}}
}

// Instructions is what a work's agent is told about its helpers: who they
// are, and when to hand them a task. names may be empty when the roster
// couldn't be read; the agent then asks brigade.
func Instructions(names []string) string {
	who := "the agents brigade's `agents` tool lists"
	if len(names) > 0 {
		who = strings.Join(names, ", ")
	}
	return "## Other models (brigade)\n\n" +
		"You lead this work, and you can hand tasks to other models through the brigade tools: " + who + ". " +
		"Each runs in its own CLI on its own model and returns its reply. " +
		"Use one for a second opinion, a review of your change, or research that can run while you work: " +
		"call `run` with the agent and the whole task, then `wait` for its reply. " +
		"Runs are read-only unless you pass `write`; give a writing run its own `worktree`. " +
		"The rules for this work still hold for what they change, and you check their work before you rely on it.\n"
}

// toolFor is the CLI a brigade harness runs in; claude needs nothing
// extra, since Lasagna already needs Claude Code.
func toolFor(harness string) string {
	switch harness {
	case "codex":
		return Codex
	case "agy", "antigravity":
		return Agy
	}
	return ""
}

// WithStatus sets each helper's Status from its CLI (installed, signed in)
// and brigade's own state: brigade says "free" for a CLI it can't run, so
// the CLI is checked first.
func WithStatus(roster []api.HelperAgent, tools []api.HelperTool) []api.HelperAgent {
	byName := map[string]api.HelperTool{}
	for _, t := range tools {
		byName[t.Name] = t
	}
	out := make([]api.HelperAgent, len(roster))
	for i, a := range roster {
		a.Status, a.Detail = api.HelperReady, ""
		if name := toolFor(a.Harness); name != "" {
			t := byName[name]
			switch {
			case !t.Installed:
				a.Status = api.HelperNotInstalled
			case t.LoggedIn != nil && !*t.LoggedIn:
				a.Status = api.HelperNotSignedIn
			}
		}
		if a.Status == api.HelperReady && !a.Free {
			if a.State == "full" || a.State == "busy" {
				a.Status = api.HelperBusy
			} else {
				a.Status, a.Detail = api.HelperLimited, a.State
			}
		}
		if a.Status == api.HelperReady && a.Running > 0 {
			a.Detail = fmt.Sprintf("%d running", a.Running)
		}
		out[i] = a
	}
	return out
}
