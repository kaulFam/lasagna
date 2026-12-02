package main

import (
	"strings"
	"testing"
)

// A directory in one of the work's worktrees maps to the same place on the
// box; anywhere else isn't on the box.
func TestRemoteCwd(t *testing.T) {
	dirs := map[string]string{"/w/billing-service": "lasagna/w-1/billing-service", "/w/web": "lasagna/w-1/web"}
	if got, ok := RemoteCwd("/w/web/packages/app", dirs); !ok || got != "lasagna/w-1/web/packages/app" {
		t.Fatalf("nested: %q %v", got, ok)
	}
	if got, ok := RemoteCwd("/w/billing-service", dirs); !ok || got != "lasagna/w-1/billing-service" {
		t.Fatalf("root: %q %v", got, ok)
	}
	if _, ok := RemoteCwd("/tmp", dirs); ok {
		t.Fatal("a directory outside the worktrees mapped")
	}
	s := RemoteScript("abc", "lasagna/w-1/web", "npm test -- --grep 'it works'")
	if !strings.Contains(s, "cd 'lasagna/w-1/web'") || !strings.Contains(s, `exec bash -lc 'npm test -- --grep '\''it works'\'''`) || !strings.Contains(s, ".lasagna-runs/abc") || !strings.Contains(s, `MISE_TRUSTED_CONFIG_PATHS="$HOME/lasagna"`) || !strings.Contains(s, "LC_ALL=C.UTF-8") {
		t.Fatalf("script: %s", s)
	}
}
