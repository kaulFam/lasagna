package daemon_test

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/vaibhavkaul/lasagna/internal/api"
	"github.com/vaibhavkaul/lasagna/internal/client"
	"github.com/vaibhavkaul/lasagna/internal/daemon"
	"github.com/vaibhavkaul/lasagna/internal/hook"
	"github.com/vaibhavkaul/lasagna/internal/store"
	"github.com/vaibhavkaul/lasagna/internal/tmux"
)

// start runs a daemon on a tmux socket of its own, so tests never meet a
// real server. It returns the API client and the daemon's local socket.
func start(t *testing.T) (*client.Client, string) {
	t.Helper()
	if _, err := exec.LookPath("tmux"); err != nil {
		t.Skip("tmux not installed")
	}
	// A short dir: unix socket paths are limited to about 100 bytes.
	dir, err := os.MkdirTemp("", "lsg")
	if err != nil {
		t.Fatal(err)
	}
	db, err := store.Open(filepath.Join(dir, "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	sock := filepath.Join(dir, "d.sock")
	tm := tmux.Tmux{Socket: fmt.Sprintf("lasagna-spike-test-%d-%s", os.Getpid(), t.Name()), Config: "/dev/null"}
	srv := &daemon.Server{Tmux: tm, Token: "test-token", Store: db, StateDir: dir, HookSocket: sock}
	hs := httptest.NewServer(srv.Handler())
	ln, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	local := &http.Server{Handler: srv.LocalHandler()}
	go func() { _ = local.Serve(ln) }()
	t.Cleanup(func() {
		hs.Close()
		_ = local.Close()
		_, _ = tm.Run("kill-server")
		// tmux leaves the socket file behind after kill-server.
		tmpdir := os.Getenv("TMUX_TMPDIR")
		if tmpdir == "" {
			tmpdir = "/tmp"
		}
		_ = os.Remove(filepath.Join(tmpdir, fmt.Sprintf("tmux-%d", os.Getuid()), tm.Socket))
		_ = db.Close()
		_ = os.RemoveAll(dir)
	})
	return &client.Client{Base: hs.URL, Token: "test-token"}, sock
}

func TestSpacesCreateListDelete(t *testing.T) {
	c, _ := start(t)
	if _, err := c.Create(api.CreateSpace{Name: "alpha", Dir: t.TempDir(), Command: "sh"}); err != nil {
		t.Fatal(err)
	}
	spaces, err := c.List()
	if err != nil {
		t.Fatal(err)
	}
	if len(spaces) != 1 || spaces[0].Name != "alpha" || spaces[0].Status != api.StatusRunning {
		t.Fatalf("spaces = %+v, want one running space named alpha", spaces)
	}
	if err := c.Delete("alpha", false); err != nil {
		t.Fatal(err)
	}
	if spaces, _ = c.List(); len(spaces) != 0 {
		t.Fatalf("spaces after delete = %+v, want none", spaces)
	}
	bad := &client.Client{Base: c.Base, Token: "wrong"}
	if _, err := bad.List(); err == nil || !strings.Contains(err.Error(), "401") {
		t.Fatalf("wrong token: err = %v, want 401", err)
	}
}

// A hook posted on the local socket changes the space's status, and /events
// subscribers hear it.
func TestHookStatusEvent(t *testing.T) {
	c, sock := start(t)
	if _, err := c.Create(api.CreateSpace{Name: "agent", Dir: t.TempDir(), Command: "sh"}); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	events := make(chan api.Event, 16)
	go func() { _ = c.Events(ctx, func(ev api.Event) { events <- ev }) }()
	if ev := <-events; ev.Type != "snapshot" {
		t.Fatalf("first event = %+v, want snapshot", ev)
	}
	for _, step := range []struct{ event, want string }{
		{"UserPromptSubmit", api.StatusWorking},
		{"Notification", api.StatusNeedsInput},
		{"Stop", api.StatusIdle},
	} {
		if err := hook.Send(ctx, sock, "agent", step.event, strings.NewReader(`{"hook_event_name":"`+step.event+`"}`)); err != nil {
			t.Fatal(err)
		}
		select {
		case ev := <-events:
			if ev.Type != "status" || ev.Name != "agent" || ev.Status != step.want {
				t.Fatalf("after %s: event = %+v, want status %s", step.event, ev, step.want)
			}
		case <-ctx.Done():
			t.Fatalf("no event after %s", step.event)
		}
	}
	spaces, _ := c.List()
	if spaces[0].Status != api.StatusIdle {
		t.Fatalf("stored status = %q, want idle", spaces[0].Status)
	}
}

func TestAttachStreamRoundTrip(t *testing.T) {
	c, _ := start(t)
	if _, err := c.Create(api.CreateSpace{Name: "stream", Dir: t.TempDir(), Command: "sh"}); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	conn, err := c.Attach(ctx, "stream")
	if err != nil {
		t.Fatal(err)
	}
	defer conn.CloseNow()
	if err := conn.Write(ctx, websocket.MessageText, []byte(`{"type":"resize","cols":100,"rows":30}`)); err != nil {
		t.Fatal(err)
	}
	time.Sleep(300 * time.Millisecond)
	if err := conn.Write(ctx, websocket.MessageBinary, []byte("echo hello-from-stream\r")); err != nil {
		t.Fatal(err)
	}
	var seen strings.Builder
	for !strings.Contains(seen.String(), "hello-from-stream\r\n") || strings.Count(seen.String(), "hello-from-stream") < 2 {
		_, data, err := conn.Read(ctx)
		if err != nil {
			t.Fatalf("reading stream: %v; got %q", err, seen.String())
		}
		seen.Write(data)
	}
}
