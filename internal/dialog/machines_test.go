package dialog

import (
	"fmt"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"github.com/vaibhavkaul/lasagna/internal/api"
)

type fakeMachines struct {
	machines []api.Machine
	acts     []string
	set      []string
}

func (f *fakeMachines) Machines() ([]api.Machine, error) { return f.machines, nil }
func (f *fakeMachines) List() ([]api.Work, error) {
	return []api.Work{{ID: "w-12", Summary: "Retry failed invoices"}}, nil
}
func (f *fakeMachines) CloudMachine(provider, id, action string) error {
	f.acts = append(f.acts, provider+" "+id+" "+action)
	return nil
}
func (f *fakeMachines) ResizeBox(provider, id string, req api.ResizeBox) error {
	f.acts = append(f.acts, fmt.Sprintf("%s %s resize %d/%d", provider, id, req.VCPU, req.MemoryGiB))
	return nil
}
func (f *fakeMachines) SetBuildBox(id string, b *api.BuildBox) (api.Work, error) {
	to := "this Mac"
	if b != nil {
		to = b.Provider + " " + b.ID + " " + b.Name
	}
	f.set = append(f.set, id+" -> "+to)
	return api.Work{ID: id, BuildBox: b}, nil
}

func sampleMachines() []api.Machine {
	return []api.Machine{
		{Name: "studio", Kind: api.KindLasagna, This: true, Online: true, Version: "v1.4.0",
			Stats: &api.MachineStats{Cores: 10, Load1: 2.1, MemTotal: 32 << 30, MemUsed: 18 << 30, DiskFree: 210 << 30,
				Works: 5, Working: 2, Waiting: 1, Room: 3}},
		{Name: "crispy-rigatoni", Kind: api.KindBuild, Online: true, Cloud: &api.CloudBox{
			ID: "bx-1", Provider: "daytona", State: api.CloudRunning, Phase: api.PhaseReady,
			VCPU: 8, MemoryGiB: 16, DiskGiB: 20, PricePerHour: 0.92, StoppedPerHour: 0.0016, CostSoFar: 3.4,
			AutoStopMinutes: 30, Repos: []string{"api", "web"},
			Sync: &api.BoxSync{Works: []string{"w-12"}, Ports: []api.BoxPort{{Remote: 3000, Local: 3000}},
				Health: []api.SyncHealth{{Name: "lasagna-w-12-web", Status: "watching", Conflicts: 1}}}}},
		{Name: "cheesy-fettuccine", Kind: api.KindBuild, Cloud: &api.CloudBox{
			ID: "bx-2", Provider: "daytona", State: api.CloudStopped, VCPU: 4, MemoryGiB: 8, DiskGiB: 20, PricePerHour: 0.46}},
	}
}

func press(m tea.Model, keys ...string) tea.Model {
	for _, k := range keys {
		m, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(k)})
	}
	return m
}

// The machines popup shows this Mac's load and room, and each build box's
// state, size, price, works, sync and ports; s stops a running box and
// starts a stopped one, and D destroys one only after y.
func TestMachinesPopup(t *testing.T) {
	f := &fakeMachines{machines: sampleMachines()}
	var m tea.Model = NewMachinesModel(f)
	m, _ = m.Update(tea.WindowSizeMsg{Width: 84, Height: 40})
	v := ansi.Strip(m.View())
	for _, want := range []string{
		"studio", "this machine", "room for about 3 more agents", "5 works · 2 working · 1 waiting",
		"crispy-rigatoni", "daytona · Ready", "8 vCPU · 16 GiB · 20 GiB disk", "$0.92/h running · ~$1.17/mo stopped · $3.40 so far · stops after 30 min idle",
		"builds w-12 Retry failed invoices", "sync web: watching · 1 conflict", "ports localhost:3000",
		"cheesy-fettuccine", "daytona · Stopped",
	} {
		if !strings.Contains(v, want) {
			t.Fatalf("%q missing:\n%s", want, v)
		}
	}
	m = press(m, "s") // on this Mac: nothing to start
	m = press(m, "j", "s", "j", "s")
	if got := fmt.Sprint(f.acts); got != "[daytona bx-1 stop daytona bx-2 start]" {
		t.Fatalf("acts %s", got)
	}
	m = press(m, "D")
	if v := ansi.Strip(m.View()); !strings.Contains(v, "destroy cheesy-fettuccine") {
		t.Fatalf("no confirmation:\n%s", v)
	}
	m = press(m, "n", "D", "y")
	if got := fmt.Sprint(f.acts); got != "[daytona bx-1 stop daytona bx-2 start daytona bx-2 delete]" {
		t.Fatalf("acts %s", got)
	}
}

// The build box picker starts on the work's box and sets the one chosen,
// or this Mac.
func TestBoxPicker(t *testing.T) {
	f := &fakeMachines{machines: sampleMachines()}
	w := api.Work{ID: "w-12", Summary: "Retry failed invoices", BuildBox: &api.BuildBox{Provider: "daytona", ID: "bx-1", Name: "crispy-rigatoni"}}
	var m tea.Model = NewBoxModel(f, w)
	if v := ansi.Strip(m.View()); !strings.Contains(v, "▸ ▣ crispy-rigatoni  (now)") {
		t.Fatalf("not on the work's box:\n%s", v)
	}
	m = press(m, "j")
	m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = press(m, "k", "k")
	m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if got := fmt.Sprint(f.set); got != "[w-12 -> daytona bx-2 cheesy-fettuccine w-12 -> this Mac]" {
		t.Fatalf("set %s", got)
	}
}

// The new-work form offers the build boxes while this machine runs the
// work, and drops the choice for a joined machine.
func TestNewWorkBuildsOn(t *testing.T) {
	f := NewWorkForm("").WithRunOn([]api.Node{{Name: "mini", Connected: true}}).WithBuildsOn(sampleMachines())
	if !strings.Contains(ansi.Strip(f.View()), "builds on:") || f.BuildsOn() != nil {
		t.Fatalf("default:\n%s", ansi.Strip(f.View()))
	}
	for range 3 {
		f.Key(tea.KeyMsg{Type: tea.KeyTab})
	}
	f.Key(tea.KeyMsg{Type: tea.KeyRight})
	if b := f.BuildsOn(); b == nil || b.ID != "bx-1" {
		t.Fatalf("picked %+v", b)
	}
	f.Key(tea.KeyMsg{Type: tea.KeyShiftTab})
	f.Key(tea.KeyMsg{Type: tea.KeyRight})
	if f.RunOn() != "mini" || f.BuildsOn() != nil || strings.Contains(ansi.Strip(f.View()), "builds on:") {
		t.Fatalf("on mini: %q %+v", f.RunOn(), f.BuildsOn())
	}
}

// z offers the next size up for the selected box, z again the one after,
// and y resizes it to that.
func TestMachinesResize(t *testing.T) {
	f := &fakeMachines{machines: sampleMachines()}
	m := press(NewMachinesModel(f), "j", "z")
	if v := ansi.Strip(m.View()); !strings.Contains(v, "resize crispy-rigatoni to 8 vCPU · 32 GiB?") {
		t.Fatalf("offer:\n%s", v)
	}
	press(m, "z", "y")
	if len(f.acts) != 1 || f.acts[0] != "daytona bx-1 resize 16/32" {
		t.Fatalf("acts %v", f.acts)
	}
}
