package daemon

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"time"

	"github.com/vaibhavkaul/lasagna/internal/api"
	"github.com/vaibhavkaul/lasagna/internal/release"
)

// updateCheckEvery is how often the daemon asks for the latest release.
const updateCheckEvery = 24 * time.Hour

type latestCache struct {
	Tag     string `json:"tag"`
	Checked int64  `json:"checked"`
}

func (s *Server) latestPath() string { return filepath.Join(s.StateDir, "latest-release.json") }

// LatestVersion is the newest release the daemon knows of when it is newer
// than the daemon itself, else "".
func (s *Server) LatestVersion() string {
	b, err := os.ReadFile(s.latestPath())
	if err != nil {
		return ""
	}
	var c latestCache
	if json.Unmarshal(b, &c) != nil {
		return ""
	}
	if newer, ok := release.Newer(c.Tag, s.Version); ok && newer {
		return c.Tag
	}
	return ""
}

// CheckUpdates looks up the latest release at most once a day, keeping the
// answer in the state directory, and tells the UIs when it is newer. A
// failed lookup is silent.
func (s *Server) CheckUpdates(ctx context.Context) {
	for {
		var c latestCache
		if b, err := os.ReadFile(s.latestPath()); err == nil {
			_ = json.Unmarshal(b, &c)
		}
		if time.Since(time.Unix(c.Checked, 0)) >= updateCheckEvery {
			if r, err := release.Latest(); err == nil {
				c = latestCache{Tag: r.Tag, Checked: time.Now().Unix()}
				if b, err := json.Marshal(c); err == nil {
					_ = os.WriteFile(s.latestPath(), b, 0o600)
				}
			}
		}
		if v := s.LatestVersion(); v != "" {
			s.mu.Lock()
			s.broadcast(api.Event{Type: "update", Status: v})
			s.mu.Unlock()
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(time.Hour):
		}
	}
}
