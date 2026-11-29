// Package api holds the types the daemon and its clients exchange.
package api

// Space is one agent's workspace: a tmux session on the node.
type Space struct {
	Name    string `json:"name"`
	Dir     string `json:"dir"`
	Created int64  `json:"created"`
	// Status is fake in the spike. Later it comes from Claude Code hooks.
	Status string `json:"status"`
}

// CreateSpace is the body of POST /spaces.
type CreateSpace struct {
	Name    string `json:"name"`
	Dir     string `json:"dir,omitempty"`
	Command string `json:"command,omitempty"`
}

// Event is one message on GET /events. The first message is a snapshot.
type Event struct {
	Type   string  `json:"type"` // snapshot, created, removed, status
	Spaces []Space `json:"spaces,omitempty"`
	Space  *Space  `json:"space,omitempty"`
	Name   string  `json:"name,omitempty"`
}

// Resize is the text message a client sends on an attach stream.
type Resize struct {
	Type string `json:"type"` // "resize"
	Cols int    `json:"cols"`
	Rows int    `json:"rows"`
}
