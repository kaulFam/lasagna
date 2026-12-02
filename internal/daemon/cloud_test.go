package daemon_test

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/vaibhavkaul/lasagna/internal/api"
	"github.com/vaibhavkaul/lasagna/internal/client"
	"github.com/vaibhavkaul/lasagna/internal/cloud"
	"github.com/vaibhavkaul/lasagna/internal/daemon"
	"github.com/vaibhavkaul/lasagna/internal/setup"
)

// fakeCloud is a provider in memory: one valid key, machines that run
// as soon as they're made, and commands that pass unless the machine is
// named "broken".
type fakeCloud struct {
	key string
	mu  *sync.Mutex
	ms  map[string]*cloud.Machine
	ran *[]string
}

func (f fakeCloud) Name() string                   { return "daytona" }
func (f fakeCloud) UnitPrices() (float64, float64) { return 0.05, 0.016 }
func (f fakeCloud) Price(v, m, d int) float64      { return float64(v)*0.05 + float64(m)*0.016 }
func (f fakeCloud) Check(context.Context) (cloud.Account, error) {
	if f.key != "dtn_sample_123" {
		return cloud.Account{}, &cloud.APIError{Status: 401, Message: "Daytona: invalid API key"}
	}
	return cloud.Account{Name: "Sample Org / default", MaxVCPU: 16, MaxMemoryGiB: 32}, nil
}
func (f fakeCloud) Create(_ context.Context, s cloud.Spec) (cloud.Machine, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	id := "sb-" + s.Name
	m := &cloud.Machine{ID: id, Name: s.Name, State: cloud.Running, VCPU: s.VCPU, MemoryGiB: s.MemoryGiB,
		DiskGiB: s.DiskGiB, Labels: s.Labels, CreatedAt: time.Now(), StartedAt: time.Now()}
	f.ms[id] = m
	return *m, nil
}
func (f fakeCloud) Get(_ context.Context, id string) (cloud.Machine, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if m := f.ms[id]; m != nil {
		return *m, nil
	}
	return cloud.Machine{}, cloud.ErrNotFound
}
func (f fakeCloud) List(context.Context) ([]cloud.Machine, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []cloud.Machine
	for _, m := range f.ms {
		out = append(out, *m)
	}
	return out, nil
}
func (f fakeCloud) set(id, state string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.ms[id] == nil {
		return cloud.ErrNotFound
	}
	f.ms[id].State = state
	return nil
}
func (f fakeCloud) Start(_ context.Context, id string) error { return f.set(id, cloud.Running) }
func (f fakeCloud) Stop(_ context.Context, id string) error  { return f.set(id, cloud.Stopped) }
func (f fakeCloud) Delete(_ context.Context, id string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	delete(f.ms, id)
	return nil
}
func (f fakeCloud) Run(_ context.Context, id, cmd string, _ time.Duration) (cloud.Result, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	*f.ran = append(*f.ran, cmd)
	if strings.HasSuffix(id, "broken") {
		return cloud.Result{ExitCode: 100, Output: "==> base packages\nE: Unable to locate package nope\n"}, nil
	}
	return cloud.Result{Output: "==> ready\n"}, nil
}

func waitPhase(t *testing.T, c *client.Client, name, phase string) api.CloudBox {
	t.Helper()
	for i := 0; i < 300; i++ {
		list, err := c.Machines()
		if err != nil {
			t.Fatal(err)
		}
		for _, m := range list {
			if m.Name == name && m.Cloud != nil && m.Cloud.Phase == phase {
				return *m.Cloud
			}
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("%s never reached %q", name, phase)
	return api.CloudBox{}
}

// A key is checked before it's saved, saved readable by the person only
// and never sent back; a machine is made from the scan, gets its tools
// installed, shows in Machines with its price, and stops and goes; a failed
// install says why.
func TestCloudMachines(t *testing.T) {
	var mu sync.Mutex
	machines := map[string]*cloud.Machine{}
	var ran []string
	defer daemon.UseProvider(func(_, key string) cloud.Provider {
		return fakeCloud{key: key, mu: &mu, ms: machines, ran: &ran}
	})()
	t.Setenv("DAYTONA_API_KEY", "")
	c, _ := start(t)
	dir := stateDir[c.Base]

	ps, err := c.Providers()
	if err != nil || len(ps) != 1 || ps[0].Name != "daytona" || ps[0].Configured || ps[0].KeyURL == "" {
		t.Fatalf("providers before: %+v %v", ps, err)
	}
	if _, err := c.SetProviderKey("daytona", "wrong"); err == nil || !strings.Contains(err.Error(), "invalid API key") {
		t.Fatalf("a bad key: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "providers", "daytona.key")); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("a key that didn't work was saved")
	}
	p, err := c.SetProviderKey("daytona", "dtn_sample_123")
	if err != nil || !p.Configured || !p.OK || p.Source != cloud.SourceFile || p.MaxVCPU != 16 {
		t.Fatalf("saved: %+v %v", p, err)
	}
	if b, _ := json.Marshal(p); strings.Contains(string(b), "dtn_sample_123") {
		t.Fatal("the key came back in the answer")
	}
	if info, err := os.Stat(filepath.Join(dir, "providers", "daytona.key")); err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("key file: %v %v", info, err)
	}

	web := filepath.Join(t.TempDir(), "web")
	os.MkdirAll(web, 0o755)
	os.WriteFile(filepath.Join(web, "package.json"), []byte(`{"engines":{"node":"22"}}`), 0o644)
	os.WriteFile(filepath.Join(web, "compose.yaml"), []byte("services:\n  db:\n    image: postgres:16\n"), 0o644)
	if err := setup.Save(dir, setup.Config{Workdir: filepath.Dir(web), Repos: []setup.Repo{{Name: "web", Path: web}}}); err != nil {
		t.Fatal(err)
	}
	scan, err := c.ScanRepos([]string{"web"})
	if err != nil || len(scan.Needs) != 2 || scan.VCPU != 4 {
		t.Fatalf("scan: %+v %v", scan, err)
	}

	box, err := c.NewMachine(api.NewMachine{Provider: "daytona", Name: "web-box", Repos: []string{"web"},
		Needs: scan.Needs, VCPU: scan.VCPU, MemoryGiB: scan.MemoryGiB, AutoStopMinutes: 45})
	if err != nil || box.ID != "sb-web-box" || box.PricePerHour == 0 {
		t.Fatalf("new machine: %+v %v", box, err)
	}
	got := waitPhase(t, c, "web-box", api.PhaseReady)
	if got.State != api.CloudRunning || got.VCPU != 4 || got.DiskGiB != cloud.DefaultDiskGiB || len(got.Repos) != 1 {
		t.Fatalf("ready box: %+v", got)
	}
	mu.Lock()
	install := ran[0]
	mu.Unlock()
	if !strings.Contains(install, "mise use -g --yes node@22") || !strings.Contains(install, "postgresql") {
		t.Fatalf("install script:\n%s", install)
	}

	if _, err := c.NewMachine(api.NewMachine{Provider: "daytona", Name: "broken", VCPU: 2, MemoryGiB: 4}); err != nil {
		t.Fatal(err)
	}
	failed := waitPhase(t, c, "broken", api.PhaseFailed)
	if !strings.Contains(failed.Error, "exit code 100") || !strings.Contains(failed.LogTail, "Unable to locate package") {
		t.Fatalf("failed box: %+v", failed)
	}

	if err := c.CloudMachine("daytona", "sb-web-box", "stop"); err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	state := machines["sb-web-box"].State
	mu.Unlock()
	if state != cloud.Stopped {
		t.Fatalf("after stop: %s", state)
	}
	if err := c.CloudMachine("daytona", "sb-web-box", "delete"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, "boxes", "sb-web-box.json")); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("a deleted machine's record stayed")
	}
	if p, err := c.RemoveProviderKey("daytona"); err != nil || p.Configured {
		t.Fatalf("remove: %+v %v", p, err)
	}
}
