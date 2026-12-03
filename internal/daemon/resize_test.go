package daemon_test

import (
	"context"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/vaibhavkaul/lasagna/internal/api"
	"github.com/vaibhavkaul/lasagna/internal/boxsync"
	"github.com/vaibhavkaul/lasagna/internal/cloud"
	"github.com/vaibhavkaul/lasagna/internal/daemon"
)

// Resizing a box makes a new one of the new size with the old one's repos,
// needs and auto-stop, moves the works building on it there, and deletes
// the old one. A resize that fails leaves the old box and its works as
// they were.
func TestResizeBox(t *testing.T) {
	var mu sync.Mutex
	machines := map[string]*cloud.Machine{}
	var ran []string
	defer daemon.UseProvider(func(_, key string) cloud.Provider {
		return fakeCloud{key: key, mu: &mu, ms: machines, ran: &ran, polls: map[string]int{}, hold: map[string]bool{}}
	})()
	defer daemon.UseRemoteMkdir(func(context.Context, string, string, string) error { return nil })()
	defer daemon.UseMutagen(func(stateDir string) boxsync.Mutagen {
		return boxsync.Mutagen{DataDir: filepath.Join(stateDir, "mutagen"), SSHPath: filepath.Join(stateDir, "ssh", "bin"),
			Run: func(context.Context, []string, string, ...string) ([]byte, error) { return []byte("[]"), nil }}
	})()
	t.Setenv("DAYTONA_API_KEY", "dtn_sample_123")
	c, _ := start(t)
	w, _ := workWithRepo(t, c, "Ledger export")
	needs := []api.Need{{Kind: "tool", Name: "java", Version: "21"}}
	old, err := c.NewMachine(api.NewMachine{Provider: "daytona", Name: "al-dente-penne", Repos: []string{"billing-service"},
		Needs: needs, VCPU: 4, MemoryGiB: 8, AutoStopMinutes: 45})
	if err != nil {
		t.Fatal(err)
	}
	waitPhase(t, c, "al-dente-penne", api.PhaseReady)
	if _, err := c.SetBuildBox(w.ID, &api.BuildBox{Provider: "daytona", ID: old.ID, Fallback: api.FallbackLocal}); err != nil {
		t.Fatal(err)
	}

	// Too big for the plan: the old box stays, with the reason.
	if err := c.ResizeBox("daytona", old.ID, api.ResizeBox{VCPU: 32, MemoryGiB: 64}); err != nil {
		t.Fatal(err)
	}
	waitFor(t, func() bool {
		b := boxNamed(t, c, "al-dente-penne")
		return b != nil && b.Resize != nil && b.Resize.State == api.ResizeFailed
	}, "the failed resize")
	if b := boxNamed(t, c, "al-dente-penne"); !strings.Contains(b.Resize.Error, "CPU limit") {
		t.Fatalf("failed resize: %+v", b.Resize)
	}
	if got, _ := c.Get(w.ID); got.BuildBox == nil || got.BuildBox.ID != old.ID {
		t.Fatalf("the work moved off a box that stayed: %+v", got.BuildBox)
	}

	if err := c.ResizeBox("daytona", old.ID, api.ResizeBox{VCPU: 8, MemoryGiB: 32}); err != nil {
		t.Fatal(err)
	}
	if err := c.ResizeBox("daytona", old.ID, api.ResizeBox{VCPU: 8, MemoryGiB: 16}); err == nil {
		t.Fatal("a second resize started while one ran")
	}
	waitFor(t, func() bool { return boxNamed(t, c, "al-dente-penne") == nil }, "the old box gone")
	got, err := c.Get(w.ID)
	if err != nil || got.BuildBox == nil || got.BuildBox.ID == old.ID || got.BuildBox.Fallback != api.FallbackLocal {
		t.Fatalf("the work's box: %+v %v", got.BuildBox, err)
	}
	nb := boxNamed(t, c, got.BuildBox.Name)
	if nb == nil || nb.VCPU != 8 || nb.MemoryGiB != 32 || nb.AutoStopMinutes != 45 || len(nb.Repos) != 1 || nb.Phase != api.PhaseReady {
		t.Fatalf("new box: %+v", nb)
	}
}

// The person's own command list: a default turned off stays on the Mac, an
// added one goes to the box, and Reset brings the defaults back.
func TestBoxCommands(t *testing.T) {
	c, _ := start(t)
	got, err := c.SetBoxCommands(api.SetBoxCommands{Off: []string{"make", "nope"}, Extra: []string{" just ", "git", "just"}})
	if err != nil || strings.Join(got.Extra, ",") != "just" || len(got.MacOnly) == 0 {
		t.Fatalf("set: %+v %v", got, err)
	}
	for _, d := range got.Defaults {
		if (d.Name == "make") == d.On {
			t.Fatalf("make on=%v, %s on=%v", d.On, d.Name, d.On)
		}
	}
	if got, err = c.SetBoxCommands(api.SetBoxCommands{}); err != nil || len(got.Extra) != 0 {
		t.Fatalf("reset: %+v %v", got, err)
	}
}
