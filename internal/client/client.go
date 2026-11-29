// Package client talks to a node daemon's API.
package client

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"

	"github.com/vaibhavkaul/lasagna/internal/api"
	"github.com/vaibhavkaul/lasagna/internal/config"
)

// Client is one daemon's API.
type Client struct {
	Base  string // http://host:port
	Token string
}

// Local returns a client for the daemon that recorded its address in the
// spike's home directory.
func Local() (*Client, error) {
	home := config.Home()
	addr, err := config.ReadAddr(home)
	if err != nil {
		return nil, fmt.Errorf("no daemon address in %s (is `lasagna daemon` running?): %w", home, err)
	}
	token, err := config.ReadToken(home)
	if err != nil {
		return nil, err
	}
	return &Client{Base: "http://" + addr, Token: token}, nil
}

func (c *Client) do(method, path string, body any, out any) error {
	var r io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return err
		}
		r = bytes.NewReader(b)
	}
	req, err := http.NewRequest(method, c.Base+path, r)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+c.Token)
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 {
		msg, _ := io.ReadAll(resp.Body)
		return fmt.Errorf("%s %s: %s: %s", method, path, resp.Status, strings.TrimSpace(string(msg)))
	}
	if out != nil {
		return json.NewDecoder(resp.Body).Decode(out)
	}
	return nil
}

// Health checks the daemon answers.
func (c *Client) Health() error { return c.do("GET", "/health", nil, nil) }

// List returns the node's spaces.
func (c *Client) List() ([]api.Space, error) {
	var spaces []api.Space
	return spaces, c.do("GET", "/spaces", nil, &spaces)
}

// Create starts a space.
func (c *Client) Create(req api.CreateSpace) (api.Space, error) {
	var sp api.Space
	return sp, c.do("POST", "/spaces", req, &sp)
}

// Delete ends a space. Its worktree stays unless removeWorktree.
func (c *Client) Delete(name string, removeWorktree bool) error {
	q := ""
	if removeWorktree {
		q = "?remove_worktree=1"
	}
	return c.do("DELETE", "/spaces/"+url.PathEscape(name)+q, nil, nil)
}

func (c *Client) wsURL(path string) string {
	return "ws" + strings.TrimPrefix(c.Base, "http") + path
}

func (c *Client) dial(ctx context.Context, path string) (*websocket.Conn, error) {
	conn, _, err := websocket.Dial(ctx, c.wsURL(path), &websocket.DialOptions{
		HTTPHeader: http.Header{"Authorization": {"Bearer " + c.Token}},
	})
	if err != nil {
		return nil, err
	}
	conn.SetReadLimit(1 << 20)
	return conn, nil
}

// Events calls fn for every event until ctx ends or the stream breaks.
func (c *Client) Events(ctx context.Context, fn func(api.Event)) error {
	conn, err := c.dial(ctx, "/events")
	if err != nil {
		return err
	}
	defer conn.CloseNow()
	for {
		var ev api.Event
		if err := wsjson.Read(ctx, conn, &ev); err != nil {
			return err
		}
		fn(ev)
	}
}

// Attach opens a space's terminal stream.
func (c *Client) Attach(ctx context.Context, name string) (*websocket.Conn, error) {
	return c.dial(ctx, "/spaces/"+url.PathEscape(name)+"/attach")
}
