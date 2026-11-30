// Package termview shows a work's agent pane inside a terminal by drawing
// the frames the daemon streams (GET /works/{id}/screen) and sending what is
// typed back. The main machine runs it, as `lasagna attach`, in the agent
// pane of a session that shows another machine's work.
package termview

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"
	"golang.org/x/term"

	"github.com/vaibhavkaul/lasagna/internal/client"
)

// Frame is one screen of the pane, as the daemon sends it.
type Frame struct {
	Cols   int      `json:"cols"`
	Rows   int      `json:"rows"`
	Lines  []string `json:"lines"`
	CX     int      `json:"cx"`
	CY     int      `json:"cy"`
	Cursor bool     `json:"cursor"`
}

// Render is the escape sequences that draw f over the whole screen, rows
// lines tall, and leave the cursor where the pane has it.
func Render(f Frame, rows int) string {
	var b strings.Builder
	b.WriteString("\x1b[?25l\x1b[H")
	lines := f.Lines
	if rows > 0 && len(lines) > rows {
		lines = lines[:rows]
	}
	for i, l := range lines {
		// Each line starts and ends plain, so colours don't run on.
		b.WriteString("\x1b[0m" + l + "\x1b[0m\x1b[K")
		if i < len(lines)-1 {
			b.WriteString("\r\n")
		}
	}
	b.WriteString("\x1b[0m\x1b[J")
	fmt.Fprintf(&b, "\x1b[%d;%dH", f.CY+1, f.CX+1)
	if f.Cursor {
		b.WriteString("\x1b[?25h")
	}
	return b.String()
}

// Message is a screen that only says msg.
func Message(msg string) string {
	return "\x1b[0m\x1b[2J\x1b[H\x1b[?25l\r\n  " + msg + "\r\n"
}

// retry is how long to wait before reconnecting.
const retry = 2 * time.Second

// Run shows work id in this terminal until the process is killed. When the
// stream drops (the other machine went offline, the agent ended) it says so
// and reconnects; it never stops the agent.
func Run(c *client.Client, id string) error {
	node, _, _ := strings.Cut(id, ":")
	fd := int(os.Stdin.Fd())
	if old, err := term.MakeRaw(fd); err == nil {
		defer term.Restore(fd, old)
	}
	out := os.Stdout
	// No wrapping: a frame wider than this pane is cut, not folded.
	// Bracketed paste: a paste reaches the agent as one, as typed here.
	io.WriteString(out, "\x1b[?7l\x1b[?2004h")
	defer io.WriteString(out, "\x1b[?7h\x1b[?2004l\x1b[0m\x1b[?25h")

	input := make(chan []byte, 64)
	go func() {
		buf := make([]byte, 4096)
		for {
			n, err := os.Stdin.Read(buf)
			if n > 0 {
				input <- append([]byte(nil), buf[:n]...)
			}
			if err != nil {
				close(input)
				return
			}
		}
	}()
	winch := make(chan os.Signal, 1)
	signal.Notify(winch, syscall.SIGWINCH)
	size := func() (int, int) {
		w, h, err := term.GetSize(fd)
		if err != nil {
			return 80, 24
		}
		return w, h
	}

	io.WriteString(out, Message("connecting to "+node+"…"))
	for {
		reason := session(c, id, input, winch, size, out)
		if reason == errStdinClosed {
			return nil
		}
		io.WriteString(out, Message(reason.Error()))
		// Keys typed while there's no stream go nowhere.
		deadline := time.After(retry)
	wait:
		for {
			select {
			case _, ok := <-input:
				if !ok {
					return nil
				}
			case <-winch:
			case <-deadline:
				break wait
			}
		}
	}
}

var errStdinClosed = errors.New("stdin closed")

// session streams the work until the stream ends, and says why it did.
func session(c *client.Client, id string, input <-chan []byte, winch <-chan os.Signal, size func() (int, int), out io.Writer) error {
	node, _, _ := strings.Cut(id, ":")
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	dctx, dcancel := context.WithTimeout(ctx, 15*time.Second)
	conn, err := c.Screen(dctx, id)
	dcancel()
	if err != nil {
		return Why(node, err)
	}
	defer conn.CloseNow()
	fit := func() {
		w, h := size()
		_ = wsjson.Write(ctx, conn, map[string]any{"t": "fit", "cols": w, "rows": h})
	}
	fit()
	done := make(chan error, 1)
	go func() {
		for {
			_, data, err := conn.Read(ctx)
			if err != nil {
				done <- err
				return
			}
			var f Frame
			if json.Unmarshal(data, &f) != nil {
				continue
			}
			_, h := size()
			io.WriteString(out, Render(f, h))
		}
	}()
	for {
		select {
		case err := <-done:
			return Why(node, err)
		case b, ok := <-input:
			if !ok {
				return errStdinClosed
			}
			_ = wsjson.Write(ctx, conn, map[string]any{"t": "input", "data": string(b)})
		case <-winch:
			fit()
		}
	}
}

// Why says, for the person looking at the pane, why the stream isn't up.
func Why(node string, err error) error {
	var ce websocket.CloseError
	msg := err.Error()
	if errors.As(err, &ce) {
		msg = ce.Reason
	}
	switch {
	case strings.Contains(msg, "offline"), strings.Contains(msg, "connection refused"), strings.Contains(msg, "EOF"):
		return fmt.Errorf("%s is offline, reconnecting…", node)
	case strings.Contains(msg, "pane is gone"), strings.Contains(msg, "no running agent"):
		return errors.New("its agent ended · press enter on its card to resume it")
	case strings.Contains(msg, "older Lasagna"):
		return errors.New(msg)
	}
	return fmt.Errorf("%s · reconnecting…", msg)
}
