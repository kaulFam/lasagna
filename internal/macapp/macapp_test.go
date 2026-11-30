package macapp

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/vaibhavkaul/lasagna/internal/release"
)

// appZip is a release's Lasagna.app.zip holding an app of that version.
func appZip(t *testing.T, version string) []byte {
	t.Helper()
	var buf bytes.Buffer
	z := zip.NewWriter(&buf)
	for name, body := range map[string]string{
		"Lasagna.app/Contents/Info.plist":    "<plist>" + version + "</plist>",
		"Lasagna.app/Contents/MacOS/Lasagna": "binary " + version,
	} {
		w, err := z.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		_, _ = w.Write([]byte(body))
	}
	if err := z.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

// serve publishes a release with the given files, listed in checksums.txt
// unless broken names one to list with a wrong sum.
func serve(t *testing.T, files map[string][]byte, broken string) {
	t.Helper()
	var sums strings.Builder
	for name, data := range files {
		sum := sha256.Sum256(data)
		h := hex.EncodeToString(sum[:])
		if name == broken {
			h = strings.Repeat("0", 64)
		}
		sums.WriteString(h + "  " + name + "\n")
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		name := filepath.Base(r.URL.Path)
		if name == "checksums.txt" {
			_, _ = w.Write([]byte(sums.String()))
			return
		}
		if data, ok := files[name]; ok && strings.HasPrefix(r.URL.Path, "/download/v1.2.3/") {
			_, _ = w.Write(data)
			return
		}
		http.NotFound(w, r)
	}))
	t.Cleanup(srv.Close)
	t.Setenv("LASAGNA_RELEASES_URL", srv.URL)
}

func plist(t *testing.T, app string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(app, "Contents", "Info.plist"))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestInstallReplacesTheApp(t *testing.T) {
	serve(t, map[string][]byte{Asset: appZip(t, "new")}, "")
	Running = func(string) bool { return false }
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, Name, "Contents"), 0o755); err != nil {
		t.Fatal(err)
	}
	_ = os.WriteFile(filepath.Join(dir, Name, "Contents", "Info.plist"), []byte("old"), 0o644)
	r, err := Install("v1.2.3", dir)
	if err != nil || r != Installed {
		t.Fatalf("Install = %v, %v", r, err)
	}
	if got := plist(t, filepath.Join(dir, Name)); !strings.Contains(got, "new") {
		t.Fatalf("app after install: %s", got)
	}
	left, _ := filepath.Glob(filepath.Join(dir, ".*"))
	if len(left) != 0 {
		t.Fatalf("left behind: %v", left)
	}
}

// While the app runs it isn't touched: the new one waits beside it.
func TestInstallWaitsForARunningApp(t *testing.T) {
	serve(t, map[string][]byte{Asset: appZip(t, "new")}, "")
	Running = func(string) bool { return true }
	t.Cleanup(func() { Running = func(string) bool { return false } })
	dir := t.TempDir()
	_ = os.MkdirAll(filepath.Join(dir, Name, "Contents"), 0o755)
	_ = os.WriteFile(filepath.Join(dir, Name, "Contents", "Info.plist"), []byte("old"), 0o644)
	r, err := Install("v1.2.3", dir)
	if err != nil || r != Waiting {
		t.Fatalf("Install = %v, %v", r, err)
	}
	if got := plist(t, filepath.Join(dir, Name)); got != "old" {
		t.Fatalf("the running app changed: %s", got)
	}
	if got := plist(t, filepath.Join(dir, Staged)); !strings.Contains(got, "new") {
		t.Fatalf("staged app: %s", got)
	}
}

func TestInstallRefusesABadOrMissingApp(t *testing.T) {
	Running = func(string) bool { return false }
	serve(t, map[string][]byte{Asset: appZip(t, "new")}, Asset)
	dir := t.TempDir()
	if _, err := Install("v1.2.3", dir); err == nil || !strings.Contains(err.Error(), "checksum") {
		t.Fatalf("a wrong checksum: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, Name)); err == nil {
		t.Fatal("installed an app that failed its checksum")
	}
	serve(t, map[string][]byte{"lasagna-darwin-arm64": []byte("x")}, "")
	if _, err := Install("v1.2.3", dir); !errors.Is(err, release.ErrNoAsset) {
		t.Fatalf("a release without the app: %v", err)
	}
}
