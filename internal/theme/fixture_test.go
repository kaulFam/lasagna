package theme

import (
	"bytes"
	"encoding/json"
	"flag"
	"os"
	"path/filepath"
	"testing"
)

var update = flag.Bool("update", false, "rewrite the Mac app's copy of GET /appearance")

// The Mac app's tests decode a copy of GET /appearance; it must match these
// themes. go test ./internal/theme -update rewrites it.
func TestMacAppFixture(t *testing.T) {
	path := filepath.Join("..", "..", "macapp", "Tests", "LasagnaTests", "appearance.json")
	want, err := json.MarshalIndent(map[string]any{"mode": ModeSystem, "theme": Default, "themes": All()}, "", " ")
	if err != nil {
		t.Fatal(err)
	}
	want = append(want, '\n')
	if *update {
		if err := os.WriteFile(path, want, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, want) {
		t.Fatalf("%s is stale: run go test ./internal/theme -update", path)
	}
}
