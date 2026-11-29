// Package hook is `lasagna hook <event>`, which Claude Code runs for each
// hook event of a work's lead agent. It tells the daemon and gets out of the
// way: a short timeout, and it never fails, so it can't slow Claude down or
// stop it.
package hook

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"os"
	"time"

	"github.com/vaibhavkaul/lasagna/internal/api"
)

// Timeout bounds the whole hook.
const Timeout = 300 * time.Millisecond

// Send posts one event to the daemon on socket. Errors are returned for
// tests; the command ignores them.
func Send(ctx context.Context, socket, workID, event string, stdin io.Reader) error {
	var payload map[string]any
	if stdin != nil {
		b, _ := io.ReadAll(io.LimitReader(stdin, 1<<20))
		_ = json.Unmarshal(b, &payload)
	}
	body, err := json.Marshal(api.Hook{Work: workID, Event: event, Payload: payload})
	if err != nil {
		return err
	}
	c := &http.Client{Transport: &http.Transport{
		DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			var d net.Dialer
			return d.DialContext(ctx, "unix", socket)
		},
	}}
	req, err := http.NewRequestWithContext(ctx, "POST", "http://lasagna/hooks", bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := c.Do(req)
	if err != nil {
		return err
	}
	resp.Body.Close()
	return nil
}

// Run is the command. It always exits 0.
func Run(args []string) {
	socket, workID := os.Getenv("LASAGNA_HOOK_SOCKET"), os.Getenv("LASAGNA_WORK")
	if len(args) < 1 || socket == "" || workID == "" {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), Timeout)
	defer cancel()
	var in io.Reader = os.Stdin
	if st, err := os.Stdin.Stat(); err == nil && st.Mode()&os.ModeCharDevice != 0 {
		in = nil // run by hand from a terminal: no event JSON to read
	}
	_ = Send(ctx, socket, workID, args[0], in)
}
