package selfupdate

import (
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/vaibhavkaul/lasagna/internal/macapp"
	"github.com/vaibhavkaul/lasagna/internal/release"
)

// serveRelease publishes tag's CLI binary at a fake release server. With
// bad, checksums.txt lists a wrong sum for it.
func serveRelease(t *testing.T, tag, bin string, bad bool) {
	t.Helper()
	sum := sha256.Sum256([]byte(bin))
	h := hex.EncodeToString(sum[:])
	if bad {
		h = strings.Repeat("0", 64)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/download/" + tag + "/checksums.txt":
			_, _ = w.Write([]byte(h + "  " + release.Asset() + "\n"))
		case "/download/" + tag + "/" + release.Asset():
			_, _ = w.Write([]byte(bin))
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	t.Setenv("LASAGNA_RELEASES_URL", srv.URL)
}

// install is a fake machine: a CLI binary and an app in temp folders.
func install(t *testing.T, cli, app string) Paths {
	t.Helper()
	root := t.TempDir()
	p := Paths{Home: filepath.Join(root, "home"), Exe: filepath.Join(root, "bin", "lasagna"), AppDir: filepath.Join(root, "Applications")}
	writeFile(t, p.Exe, cli)
	writeFile(t, filepath.Join(p.AppDir, macapp.Name, "Contents", "Info.plist"), app)
	old := macapp.Running
	macapp.Running = func(string) bool { return false }
	t.Cleanup(func() { macapp.Running = old })
	return p
}

func writeFile(t *testing.T, path, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0o755); err != nil {
		t.Fatal(err)
	}
}

func read(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// An update goes downloading -> verifying -> ready -> installing, replaces
// the CLI and keeps the old one; a release whose checksum doesn't match
// stops before anything is replaced.
func TestUpdateStagesAndChecksum(t *testing.T) {
	p := install(t, "cli v1.0.0", "app v1.0.0")
	serveRelease(t, "v1.1.0", "cli v1.1.0", false)
	var stages []string
	emit := func(e Event) {
		if len(stages) == 0 || stages[len(stages)-1] != e.Stage {
			stages = append(stages, e.Stage)
		}
		if e.Stage == StageDownloading && e.Done > 0 && e.Done != int64(len("cli v1.1.0")) {
			t.Errorf("downloaded %d bytes of %d", e.Done, e.Total)
		}
	}
	st, err := Prepare(p, "v1.1.0", emit)
	if err != nil {
		t.Fatal(err)
	}
	if read(t, p.Exe) != "cli v1.0.0" {
		t.Fatal("Prepare replaced the CLI")
	}
	if _, err := Install(p, st, "v1.0.0", emit); err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(stages, " "); got != "downloading verifying ready installing" {
		t.Errorf("stages = %s", got)
	}
	if read(t, p.Exe) != "cli v1.1.0" || Previous(p.Home) != "v1.0.0" ||
		read(t, filepath.Join(p.PreviousDir(), "lasagna")) != "cli v1.0.0" {
		t.Fatalf("after install: cli %q, previous %q", read(t, p.Exe), Previous(p.Home))
	}

	serveRelease(t, "v1.2.0", "cli v1.2.0", true)
	if _, err := Prepare(p, "v1.2.0", func(Event) {}); err == nil || !strings.Contains(err.Error(), "doesn't match") {
		t.Fatalf("bad checksum: err = %v", err)
	}
	if read(t, p.Exe) != "cli v1.1.0" || IsStaged(p.Home, "v1.2.0") || Previous(p.Home) != "v1.0.0" {
		t.Fatal("a bad download changed what's installed")
	}
}

// Revert puts the previous CLI and app back and keeps the ones it replaces,
// so it can be undone the same way.
func TestRevert(t *testing.T) {
	p := install(t, "cli v1.1.0", "app v1.1.0")
	writeFile(t, filepath.Join(p.PreviousDir(), "lasagna"), "cli v1.0.0")
	writeFile(t, filepath.Join(p.PreviousDir(), macapp.Name, "Contents", "Info.plist"), "app v1.0.0")
	writeFile(t, filepath.Join(p.PreviousDir(), "version"), "v1.0.0\n")

	st, res, err := Revert(p, "v1.1.0", func(Event) {})
	if err != nil {
		t.Fatal(err)
	}
	app := filepath.Join(p.AppDir, macapp.Name, "Contents", "Info.plist")
	if st.Tag != "v1.0.0" || !res.AppInstalled || read(t, p.Exe) != "cli v1.0.0" || read(t, app) != "app v1.0.0" {
		t.Fatalf("reverted to %s: cli %q app %q", st.Tag, read(t, p.Exe), read(t, app))
	}
	if Previous(p.Home) != "v1.1.0" || read(t, filepath.Join(p.PreviousDir(), "lasagna")) != "cli v1.1.0" {
		t.Fatalf("previous is now %q", Previous(p.Home))
	}
	if _, _, err := Revert(Paths{Home: t.TempDir(), Exe: p.Exe}, "v1.0.0", func(Event) {}); err == nil {
		t.Fatal("revert with nothing kept should fail")
	}
}

// The window opens by itself once per version; Skip hides a version (and
// its notices) until a newer one; Later waits a day, then asks again.
func TestSkipAndLater(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	var a Answers
	if !a.Prompt("v1.1.0", now) || a.Prompt("", now) {
		t.Fatal("a new version should prompt; none shouldn't")
	}
	a = a.Shown("v1.1.0")
	if a.Prompt("v1.1.0", now) || !a.Notice("v1.1.0") {
		t.Fatal("shown once: no second prompt, notice stays")
	}
	a = a.Skip("v1.1.0")
	if a.Prompt("v1.1.0", now) || a.Notice("v1.1.0") || !a.Prompt("v1.2.0", now) {
		t.Fatal("skipped: hidden until a newer version")
	}
	a = a.Later(now)
	if a.Prompt("v1.2.0", now.Add(23*time.Hour)) || !a.Prompt("v1.2.0", now.Add(25*time.Hour)) {
		t.Fatal("later: quiet for a day, then asks again")
	}
}
