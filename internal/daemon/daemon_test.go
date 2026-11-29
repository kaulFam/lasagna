package daemon_test

import (
	"context"
	"fmt"
	"net/http/httptest"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/vaibhavkaul/lasagna/internal/api"
	"github.com/vaibhavkaul/lasagna/internal/client"
	"github.com/vaibhavkaul/lasagna/internal/daemon"
	"github.com/vaibhavkaul/lasagna/internal/tmux"
)

// start runs a daemon on a tmux socket of its own, so tests never meet a
// real server.
func start(t *testing.T) *client.Client {
	t.Helper()
	if _, err := exec.LookPath("tmux"); err != nil {
		t.Skip("tmux not installed")
	}
	tm := tmux.Tmux{Socket: fmt.Sprintf("lasagna-spike-test-%d-%s", os.Getpid(), t.Name()), Config: "/dev/null"}
	srv := &daemon.Server{Tmux: tm, Token: "test-token"}
	hs := httptest.NewServer(srv.Handler())
	t.Cleanup(func() {
		hs.Close()
		_, _ = tm.Run("kill-server")
	})
	return &client.Client{Base: hs.URL, Token: "test-token"}
}

func TestSpacesCreateListDelete(t *testing.T) {
	c := start(t)
	if _, err := c.Create(api.CreateSpace{Name: "alpha", Dir: t.TempDir(), Command: "sh"}); err != nil {
		t.Fatal(err)
	}
	spaces, err := c.List()
	if err != nil {
		t.Fatal(err)
	}
	if len(spaces) != 1 || spaces[0].Name != "alpha" {
		t.Fatalf("spaces = %+v, want one named alpha", spaces)
	}
	if err := c.Delete("alpha"); err != nil {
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

func TestAttachStreamRoundTrip(t *testing.T) {
	c := start(t)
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
