package daemon_test

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/vaibhavkaul/lasagna/internal/api"
	"github.com/vaibhavkaul/lasagna/internal/boxsync"
	"github.com/vaibhavkaul/lasagna/internal/cloud"
	"github.com/vaibhavkaul/lasagna/internal/daemon"
)

// A work set to build on a stopped box: its heavy commands are rewritten
// to `lasagna box exec`, a line that needs this Mac stays here and says
// why; preparing wakes the box once however many ask, refreshes its ssh
// login, starts and flushes the work's sync in Lasagna's own Mutagen data
// dir; the box can't be stopped while a command runs; done flushes back.
func TestBuildBox(t *testing.T) {
	var mu sync.Mutex
	machines := map[string]*cloud.Machine{}
	var ran []string
	defer daemon.UseProvider(func(_, key string) cloud.Provider {
		return fakeCloud{key: key, mu: &mu, ms: machines, ran: &ran, polls: map[string]int{}, hold: map[string]bool{}}
	})()
	defer daemon.UseSSHProgram("/usr/bin/false")()
	var made []string
	defer daemon.UseRemoteMkdir(func(_ context.Context, _, alias, remote string) error {
		mu.Lock()
		defer mu.Unlock()
		made = append(made, alias+":"+remote)
		return nil
	})()
	var calls []string
	var mmu sync.Mutex
	sessions := map[string]bool{}
	defer daemon.UseMutagen(func(stateDir string) boxsync.Mutagen {
		return boxsync.Mutagen{DataDir: filepath.Join(stateDir, "mutagen"), SSHPath: filepath.Join(stateDir, "ssh", "bin"),
			Run: func(_ context.Context, env []string, _ string, args ...string) ([]byte, error) {
				mmu.Lock()
				defer mmu.Unlock()
				if !strings.Contains(strings.Join(env, "\n"), "MUTAGEN_DATA_DIRECTORY="+filepath.Join(stateDir, "mutagen")) {
					t.Errorf("mutagen ran without Lasagna's data dir: %v", args)
				}
				calls = append(calls, strings.Join(args[:2], " "))
				if args[0] == "sync" && args[1] == "list" && len(args) == 3 && !sessions[args[2]] {
					return nil, errors.New("no session")
				}
				if args[0] == "sync" && args[1] == "create" {
					sessions[args[3]] = true
				}
				return []byte("[]"), nil
			}}
	})()
	t.Setenv("DAYTONA_API_KEY", "dtn_sample_123")
	c, _, srv := startServer(t)
	w, tree := workWithRepo(t, c, "Invoice retries")
	mu.Lock()
	machines["sb-al-dente-penne"] = &cloud.Machine{ID: "sb-al-dente-penne", Name: "al-dente-penne", State: cloud.Stopped}
	mu.Unlock()

	w, err := c.SetBuildBox(w.ID, &api.BuildBox{Provider: "daytona", ID: "sb-al-dente-penne"})
	if err != nil || w.BuildBox == nil || w.BuildBox.Name != "al-dente-penne" {
		t.Fatalf("set: %+v %v", w.BuildBox, err)
	}

	// Routing, through the guard.
	d, err := c.Guard(api.Guard{Work: w.ID, Tool: "Bash", Cwd: tree, ToolUseID: "toolu_heavy", Input: map[string]any{"command": "./gradlew test", "run_in_background": true}})
	if err != nil || d.UpdatedInput == nil || d.UpdatedInput["command"] != "lasagna box exec --work "+w.ID+" -- './gradlew test'" || d.UpdatedInput["run_in_background"] != true {
		t.Fatalf("heavy: %+v %v", d, err)
	}
	if d, _ := c.Guard(api.Guard{Work: w.ID, Tool: "Bash", Cwd: tree, ToolUseID: "toolu_mixed", Input: map[string]any{"command": "npm test && open coverage/index.html"}}); d.UpdatedInput != nil || !strings.Contains(d.Context, "open") {
		t.Fatalf("mixed: %+v", d)
	}
	// The chat marks each call with where it ran, from the daemon's own
	// record: the transcript keeps Claude's command, not the rewritten one.
	marked := srv.MarkRoutes(w.ID, []api.ChatItem{{Kind: api.ChatTools, Calls: []api.ChatCall{
		{ID: "toolu_heavy", Tool: "Bash", Summary: "./gradlew test"},
		{ID: "toolu_mixed", Tool: "Bash", Summary: "npm test && open coverage/index.html"},
		{ID: "toolu_other", Tool: "Bash", Summary: "ls"},
	}}})
	if cs := marked[0].Calls; cs[0].Box != "al-dente-penne" || cs[1].Box != "" || !strings.Contains(cs[1].Local, "open") || cs[2].Box != "" || cs[2].Local != "" {
		t.Fatalf("marked calls: %+v", cs)
	}
	if d, _ := c.Guard(api.Guard{Work: w.ID, Tool: "Bash", Cwd: tree, Input: map[string]any{"command": "LASAGNA_LOCAL=1 npm test"}}); d.UpdatedInput != nil || d.Context != "" {
		t.Fatalf("forced local: %+v", d)
	}

	// Waking: the first ask says so at once; three at once wake it once.
	if _, waking, err := c.PrepareBox(w.ID, false); err != nil || !waking {
		t.Fatalf("first prepare: waking %v %v", waking, err)
	}
	var wg sync.WaitGroup
	preps := make([]api.BoxPrepare, 3)
	for i := range preps {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			p, _, err := c.PrepareBox(w.ID, true)
			if err != nil {
				t.Errorf("prepare: %v", err)
			}
			preps[i] = p
		}(i)
	}
	wg.Wait()
	mu.Lock()
	starts := 0
	for _, r := range ran {
		if r == "start sb-al-dente-penne" {
			starts++
		}
	}
	mu.Unlock()
	if starts != 1 {
		t.Fatalf("started %d times: %v", starts, ran)
	}
	p := preps[0]
	if p.Alias != boxsync.Alias("sb-al-dente-penne") || p.Dirs[tree] != daemon.RemoteDir(w.ID, "billing-service") || p.Run == "" {
		t.Fatalf("prepared: %+v", p)
	}
	mmu.Lock()
	order := strings.Join(calls, ",")
	mmu.Unlock()
	if !strings.HasPrefix(order, "sync list,sync create,sync resume,sync flush") {
		t.Fatalf("mutagen calls: %s", order)
	}
	mu.Lock()
	if len(made) == 0 || made[0] != p.Alias+":"+p.Dirs[tree] {
		t.Fatalf("box folder not made before the sync: %v", made)
	}
	mu.Unlock()

	// Busy: stopping waits for the commands to finish.
	if err := c.CloudMachine("daytona", "sb-al-dente-penne", "stop"); err == nil || !strings.Contains(err.Error(), "running") {
		t.Fatalf("stop while busy: %v", err)
	}
	for _, p := range preps {
		if err := c.DoneBox(w.ID, p.Run); err != nil {
			t.Fatal(err)
		}
	}
	if err := c.CloudMachine("daytona", "sb-al-dente-penne", "stop"); err != nil {
		t.Fatalf("stop when idle: %v", err)
	}
	mmu.Lock()
	order = strings.Join(calls, ",")
	mmu.Unlock()
	if !strings.HasSuffix(order, "sync flush") {
		t.Fatalf("done didn't flush back: %s", order)
	}

	// Back to this Mac: the work's sessions end, and nothing is rewritten.
	if w, err = c.SetBuildBox(w.ID, nil); err != nil || w.BuildBox != nil {
		t.Fatalf("clear: %+v %v", w.BuildBox, err)
	}
	if d, _ := c.Guard(api.Guard{Work: w.ID, Tool: "Bash", Cwd: tree, Input: map[string]any{"command": "./gradlew test"}}); d.UpdatedInput != nil {
		t.Fatalf("still rewritten: %+v", d)
	}
	time.Sleep(10 * time.Millisecond)
}

func TestParsePorts(t *testing.T) {
	out := "LISTEN 0 4096 0.0.0.0:22 0.0.0.0:*\nLISTEN 0 511 *:5173 *:*\nLISTEN 0 128 127.0.0.1:5432 0.0.0.0:*\nLISTEN 0 511 [::]:5173 [::]:*\nLISTEN 0 4096 *:2280 *:*\n"
	got := daemon.ParsePorts(out)
	if len(got) != 2 || got[0] != 5173 || got[1] != 5432 {
		t.Fatalf("ports = %v", got)
	}
}
