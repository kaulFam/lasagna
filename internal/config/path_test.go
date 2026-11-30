package config

import (
	"os"
	"testing"
)

// A daemon started with the bare PATH an app or launchd gets still finds
// Homebrew's and ~/.local/bin's tools; a full PATH is left as it is.
func TestWithToolDirs(t *testing.T) {
	all := func(string) bool { return true }
	sep := string(os.PathListSeparator)
	got := WithToolDirs("/usr/bin:/bin:/usr/sbin:/sbin", "/Users/me", all)
	want := "/usr/bin:/bin:/usr/sbin:/sbin:/Users/me/.local/bin:/opt/homebrew/bin:/usr/local/bin:/Users/me/.local/share/mise/shims"
	if sep == ":" && got != want {
		t.Fatalf("bare PATH became %q", got)
	}
	full := "/opt/homebrew/bin:/Users/me/.local/bin:/usr/bin:/usr/local/bin:/Users/me/.local/share/mise/shims"
	if got := WithToolDirs(full, "/Users/me", all); got != full {
		t.Fatalf("full PATH changed to %q", got)
	}
	none := func(string) bool { return false }
	if got := WithToolDirs("/usr/bin", "/Users/me", none); got != "/usr/bin" {
		t.Fatalf("missing folders were added: %q", got)
	}
}
