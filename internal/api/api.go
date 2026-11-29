// Package api holds the types the daemon and its clients exchange.
package api

// Statuses a space can be in. They come from Claude Code hooks, not from
// reading the terminal.
const (
	StatusStarting   = "starting"    // session started, no hook heard yet
	StatusIdle       = "idle"        // waiting for a prompt, or finished a turn
	StatusWorking    = "working"     // a prompt or tool call is in progress
	StatusNeedsInput = "needs_input" // Claude asked for permission or input
	StatusEnded      = "ended"       // the agent or its session is gone
	StatusRunning    = "running"     // not an agent Lasagna can hear from
)

// Space is one agent's workspace on a node: a tmux session, usually in its
// own git worktree.
type Space struct {
	ID       int64  `json:"id"`
	Name     string `json:"name"`
	Repo     string `json:"repo,omitempty"`     // main checkout the worktree came from
	Worktree string `json:"worktree,omitempty"` // empty for a space in a plain dir
	Branch   string `json:"branch,omitempty"`
	Session  string `json:"session"`
	Dir      string `json:"dir"`
	Status   string `json:"status"`
	Created  int64  `json:"created"`
}

// CreateSpace is the body of POST /spaces. With Repo and Key the daemon
// makes a worktree; with only Dir it starts the command in that dir.
type CreateSpace struct {
	Repo    string `json:"repo,omitempty"`
	Key     string `json:"key,omitempty"`
	Name    string `json:"name,omitempty"`
	Dir     string `json:"dir,omitempty"`
	Command string `json:"command,omitempty"`
}

// Event is one message on GET /events. The first message is a snapshot.
type Event struct {
	Type   string  `json:"type"` // snapshot, created, removed, status
	Spaces []Space `json:"spaces,omitempty"`
	Space  *Space  `json:"space,omitempty"`
	Name   string  `json:"name,omitempty"`
	Status string  `json:"status,omitempty"`
}

// Resize is the text message a client sends on an attach stream.
type Resize struct {
	Type string `json:"type"` // "resize"
	Cols int    `json:"cols"`
	Rows int    `json:"rows"`
}

// Hook is what `lasagna hook` posts for one Claude Code hook event.
type Hook struct {
	Space   string         `json:"space"`
	Event   string         `json:"event"`
	Payload map[string]any `json:"payload,omitempty"`
}
