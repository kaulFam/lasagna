package daemon_test

import (
	"context"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/vaibhavkaul/lasagna/internal/api"
	"github.com/vaibhavkaul/lasagna/internal/boxsync"
	"github.com/vaibhavkaul/lasagna/internal/client"
	"github.com/vaibhavkaul/lasagna/internal/cloud"
	"github.com/vaibhavkaul/lasagna/internal/daemon"
)

// goneSetup is a daemon with a fake provider holding one ready box, and a
// work building on it.
func goneSetup(t *testing.T, box string) (srv *daemon.Server, c *client.Client, workID, boxID string, mu *sync.Mutex, machines map[string]*cloud.Machine) {
	t.Helper()
	mu = &sync.Mutex{}
	machines = map[string]*cloud.Machine{}
	var ran []string
	t.Cleanup(daemon.UseProvider(func(_, key string) cloud.Provider {
		return fakeCloud{key: key, mu: mu, ms: machines, ran: &ran, polls: map[string]int{}, hold: map[string]bool{}}
	}))
	t.Cleanup(daemon.UseRemoteMkdir(func(context.Context, string, string, string) error { return nil }))
	t.Cleanup(daemon.UseMutagen(func(stateDir string) boxsync.Mutagen {
		return boxsync.Mutagen{DataDir: filepath.Join(stateDir, "mutagen"), SSHPath: filepath.Join(stateDir, "ssh", "bin"),
			Run: func(context.Context, []string, string, ...string) ([]byte, error) { return []byte("[]"), nil }}
	}))
	t.Setenv("DAYTONA_API_KEY", "dtn_sample_123")
	cl, _, s := startServer(t)
	w, _ := workWithRepo(t, cl, "Invoice retries")
	b, err := cl.NewMachine(api.NewMachine{Provider: "daytona", Name: box, Repos: []string{"billing-service"}, VCPU: 2, MemoryGiB: 4})
	if err != nil {
		t.Fatal(err)
	}
	waitPhase(t, cl, box, api.PhaseReady)
	if _, err := cl.SetBuildBox(w.ID, &api.BuildBox{Provider: "daytona", ID: b.ID}); err != nil {
		t.Fatal(err)
	}
	return s, cl, w.ID, b.ID, mu, machines
}

// Destroying a box moves the works building on it back to this Mac.
func TestDestroyDetachesWorks(t *testing.T) {
	_, c, workID, boxID, _, _ := goneSetup(t, "toasty-macaroni")
	if err := c.CloudMachine("daytona", boxID, "delete"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, func() bool {
		w, err := c.Get(workID)
		return err == nil && w.BuildBox == nil
	}, "the work back on this Mac")
}

// A box deleted at the provider, found by the background check, moves its
// works back to this Mac and tells the user; so does a command finding it
// gone.
func TestGoneBoxDetachesWithNotice(t *testing.T) {
	srv, c, workID, boxID, mu, machines := goneSetup(t, "toasty-macaroni")
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	events := make(chan api.Event, 64)
	go func() { _ = c.Events(ctx, func(ev api.Event) { events <- ev }) }()
	time.Sleep(100 * time.Millisecond)

	// Still there: nothing moves.
	srv.CheckGoneBoxes(ctx)
	if w, _ := c.Get(workID); w.BuildBox == nil {
		t.Fatal("a box that's there lost its work")
	}

	mu.Lock()
	delete(machines, boxID)
	mu.Unlock()
	srv.CheckGoneBoxes(ctx)
	if w, _ := c.Get(workID); w.BuildBox != nil {
		t.Fatalf("still pointing at the gone box: %+v", w.BuildBox)
	}
	deadline := time.After(5 * time.Second)
	for {
		select {
		case ev := <-events:
			if ev.Type == "notify" && ev.Notice != nil && ev.Notice.Work == workID {
				if want := "toasty-macaroni no longer exists, so Invoice retries builds on this Mac now"; ev.Notice.Body != want {
					t.Fatalf("notice %q, want %q", ev.Notice.Body, want)
				}
				goto prepared
			}
		case <-deadline:
			t.Fatal("no notice")
		}
	}
prepared:
	// A command on a work whose box went: it runs here, and the work stays here.
	w2, _ := workWithRepo(t, c, "Ledger export")
	mu.Lock()
	machines["sb-crispy-gnocchi"] = &cloud.Machine{ID: "sb-crispy-gnocchi", Name: "crispy-gnocchi", State: cloud.Running}
	mu.Unlock()
	if _, err := c.SetBuildBox(w2.ID, &api.BuildBox{Provider: "daytona", ID: "sb-crispy-gnocchi"}); err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	delete(machines, "sb-crispy-gnocchi")
	mu.Unlock()
	p, _, err := c.PrepareBox(w2.ID, true)
	if err != nil || !p.Local || !strings.Contains(p.Reason, "crispy-gnocchi no longer exists") {
		t.Fatalf("prepare on a gone box: %+v %v", p, err)
	}
	if w, _ := c.Get(w2.ID); w.BuildBox != nil {
		t.Fatalf("prepare left the work on the gone box: %+v", w.BuildBox)
	}
}
