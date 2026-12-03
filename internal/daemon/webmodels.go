package daemon

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
)

// ClaudeModels is the body of GET /web/claude-models: the models the
// user's Claude settings name, for the web UI's model picker. The Mac app
// reads the same file itself; a browser can't.
type ClaudeModels struct {
	Model     string   `json:"model,omitempty"`
	Available []string `json:"available"`
}

// readClaudeModels reads `model` and `availableModels` from Claude Code's
// settings in home. A missing or unreadable file names none.
func readClaudeModels(home string) ClaudeModels {
	out := ClaudeModels{Available: []string{}}
	b, err := os.ReadFile(filepath.Join(home, ".claude", "settings.json"))
	if err != nil {
		return out
	}
	var raw struct {
		Model     any   `json:"model"`
		Available []any `json:"availableModels"`
	}
	if json.Unmarshal(b, &raw) != nil {
		return out
	}
	if m, ok := raw.Model.(string); ok {
		out.Model = m
	}
	for _, a := range raw.Available {
		if s, ok := a.(string); ok && s != "" {
			out.Available = append(out.Available, s)
		}
	}
	return out
}

// claudeModelsHandler is GET /web/claude-models. It reads the settings and
// never writes them.
func (s *Server) claudeModelsHandler(w http.ResponseWriter, _ *http.Request) {
	home, err := os.UserHomeDir()
	if err != nil {
		writeJSON(w, http.StatusOK, ClaudeModels{Available: []string{}})
		return
	}
	writeJSON(w, http.StatusOK, readClaudeModels(home))
}
