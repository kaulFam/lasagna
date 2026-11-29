// Package daemon is the node daemon: it owns the spaces (tmux sessions) on
// one machine and serves them over HTTP and WebSockets.
package daemon

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"
	"github.com/creack/pty"

	"github.com/vaibhavkaul/lasagna/internal/api"
	"github.com/vaibhavkaul/lasagna/internal/tmux"
)

// Server is one node's daemon.
type Server struct {
	Tmux  tmux.Tmux
	Token string
	// RailCommand, when set, is the shell command for a narrow rail pane
	// added to the left of every space. Empty means no rail (tests, remote-
	// only nodes).
	RailCommand string
	// PaneEnv is extra NAME=value environment for every pane.
	PaneEnv []string

	mu    sync.Mutex
	subs  map[chan api.Event]struct{}
	known map[string]api.Space
	setup sync.Once
}

var validName = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)

// Handler returns the daemon's HTTP routes.
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /health", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "socket": s.Tmux.Socket})
	})
	mux.HandleFunc("GET /spaces", s.auth(s.listHandler))
	mux.HandleFunc("POST /spaces", s.auth(s.createHandler))
	mux.HandleFunc("DELETE /spaces/{name}", s.auth(s.deleteHandler))
	mux.HandleFunc("GET /events", s.auth(s.eventsHandler))
	mux.HandleFunc("GET /spaces/{name}/attach", s.auth(s.attachHandler))
	mux.HandleFunc("GET /view/{name}", s.auth(s.viewHandler))
	return mux
}

// Watch polls tmux so spaces made or ended outside the API still reach
// /events subscribers. It runs until ctx ends.
func (s *Server) Watch(ctx context.Context) {
	t := time.NewTicker(time.Second)
	defer t.Stop()
	for {
		s.refresh()
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

func (s *Server) auth(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		got := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
		if got == "" {
			got = r.URL.Query().Get("token")
		}
		if subtle.ConstantTimeCompare([]byte(got), []byte(s.Token)) != 1 {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		next(w, r)
	}
}

// Spaces lists the tmux sessions on the daemon's socket.
func (s *Server) Spaces() ([]api.Space, error) {
	out, err := s.Tmux.Run("list-sessions", "-F", "#{session_name}\t#{session_path}\t#{session_created}")
	if tmux.NoServer(err) {
		return []api.Space{}, nil
	}
	if err != nil {
		return nil, err
	}
	spaces := []api.Space{}
	for _, line := range strings.Split(out, "\n") {
		f := strings.Split(line, "\t")
		if len(f) != 3 {
			continue
		}
		created, _ := strconv.ParseInt(f[2], 10, 64)
		spaces = append(spaces, api.Space{Name: f[0], Dir: f[1], Created: created, Status: "running"})
	}
	return spaces, nil
}

// Create starts a space: a session running command in dir, plus the rail.
func (s *Server) Create(req api.CreateSpace) (api.Space, error) {
	if !validName.MatchString(req.Name) {
		return api.Space{}, fmt.Errorf("invalid space name %q", req.Name)
	}
	if req.Dir == "" {
		req.Dir, _ = os.UserHomeDir()
	}
	if req.Command == "" {
		req.Command = os.Getenv("SHELL")
		if req.Command == "" {
			req.Command = "/bin/sh"
		}
	}
	args := []string{"new-session", "-d", "-s", req.Name, "-c", req.Dir, "-x", "220", "-y", "60",
		"-e", "LASAGNA_SPACE=" + req.Name}
	for _, kv := range s.PaneEnv {
		args = append(args, "-e", kv)
	}
	args = append(args, req.Command)
	if _, err := s.Tmux.Run(args...); err != nil {
		return api.Space{}, err
	}
	s.setup.Do(s.serverOptions)
	if s.RailCommand != "" {
		split := []string{"split-window", "-h", "-b", "-l", "34", "-t", "=" + req.Name + ":", "-c", req.Dir,
			"-P", "-F", "#{pane_id}", "-e", "LASAGNA_SPACE=" + req.Name}
		for _, kv := range s.PaneEnv {
			split = append(split, "-e", kv)
		}
		pane, err := s.Tmux.Run(append(split, s.RailCommand)...)
		if err != nil {
			return api.Space{}, err
		}
		if _, err := s.Tmux.Run("select-pane", "-t", pane); err != nil {
			return api.Space{}, err
		}
	}
	s.refresh()
	return api.Space{Name: req.Name, Dir: req.Dir, Status: "running"}, nil
}

// serverOptions sets what every UI on this socket relies on: no delay on
// Escape, and no status line (the rail shows the spaces).
func (s *Server) serverOptions() {
	_, _ = s.Tmux.Run("set-option", "-s", "escape-time", "0")
	_, _ = s.Tmux.Run("set-option", "-g", "status", "off")
}

// Delete ends a space's session.
func (s *Server) Delete(name string) error {
	if _, err := s.Tmux.Run("kill-session", "-t", "="+name); err != nil {
		return err
	}
	s.refresh()
	return nil
}

func (s *Server) listHandler(w http.ResponseWriter, _ *http.Request) {
	spaces, err := s.Spaces()
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	writeJSON(w, http.StatusOK, spaces)
}

func (s *Server) createHandler(w http.ResponseWriter, r *http.Request) {
	var req api.CreateSpace
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	space, err := s.Create(req)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	writeJSON(w, http.StatusCreated, space)
}

func (s *Server) deleteHandler(w http.ResponseWriter, r *http.Request) {
	if err := s.Delete(r.PathValue("name")); err != nil {
		http.Error(w, err.Error(), http.StatusNotFound)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// refresh compares tmux with what subscribers last heard and sends the
// difference.
func (s *Server) refresh() {
	spaces, err := s.Spaces()
	if err != nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.known == nil {
		s.known = map[string]api.Space{}
	}
	now := map[string]api.Space{}
	for _, sp := range spaces {
		now[sp.Name] = sp
		if _, ok := s.known[sp.Name]; !ok {
			sp := sp
			s.broadcast(api.Event{Type: "created", Space: &sp})
		}
	}
	for name := range s.known {
		if _, ok := now[name]; !ok {
			s.broadcast(api.Event{Type: "removed", Name: name})
		}
	}
	s.known = now
}

// broadcast sends ev to every subscriber; the caller holds s.mu. A
// subscriber that has fallen behind loses the event rather than blocking.
func (s *Server) broadcast(ev api.Event) {
	for ch := range s.subs {
		select {
		case ch <- ev:
		default:
		}
	}
}

func (s *Server) eventsHandler(w http.ResponseWriter, r *http.Request) {
	c, err := websocket.Accept(w, r, nil)
	if err != nil {
		return
	}
	defer c.CloseNow()
	ctx := c.CloseRead(r.Context())

	ch := make(chan api.Event, 64)
	s.mu.Lock()
	if s.subs == nil {
		s.subs = map[chan api.Event]struct{}{}
	}
	s.subs[ch] = struct{}{}
	s.mu.Unlock()
	defer func() {
		s.mu.Lock()
		delete(s.subs, ch)
		s.mu.Unlock()
	}()

	spaces, err := s.Spaces()
	if err != nil {
		return
	}
	if err := wsjson.Write(ctx, c, api.Event{Type: "snapshot", Spaces: spaces}); err != nil {
		return
	}
	for {
		select {
		case <-ctx.Done():
			return
		case ev := <-ch:
			if err := wsjson.Write(ctx, c, ev); err != nil {
				return
			}
		}
	}
}

// attachHandler streams a space's terminal: a tmux client runs in a PTY
// here, its output goes to the WebSocket as binary messages, binary messages
// coming back are typed into it, and a text message {"type":"resize"} sizes it.
func (s *Server) attachHandler(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	if !validName.MatchString(name) {
		http.Error(w, "invalid space name", http.StatusBadRequest)
		return
	}
	if _, err := s.Tmux.Run("has-session", "-t", "="+name); err != nil {
		http.Error(w, "no such space", http.StatusNotFound)
		return
	}
	c, err := websocket.Accept(w, r, nil)
	if err != nil {
		return
	}
	defer c.CloseNow()
	c.SetReadLimit(1 << 20)

	cmd := s.Tmux.Command("attach-session", "-t", "="+name)
	cmd.Env = append(cmd.Env, "TERM=xterm-256color")
	f, err := pty.StartWithSize(cmd, &pty.Winsize{Cols: 80, Rows: 24})
	if err != nil {
		_ = c.Close(websocket.StatusInternalError, err.Error())
		return
	}
	defer func() {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
		_ = f.Close()
	}()

	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()
	go func() {
		defer cancel()
		buf := make([]byte, 32*1024)
		for {
			n, err := f.Read(buf)
			if n > 0 {
				if werr := c.Write(ctx, websocket.MessageBinary, buf[:n]); werr != nil {
					return
				}
			}
			if err != nil {
				return
			}
		}
	}()
	for {
		typ, data, err := c.Read(ctx)
		if err != nil {
			return
		}
		if typ == websocket.MessageText {
			var rs api.Resize
			if json.Unmarshal(data, &rs) == nil && rs.Type == "resize" && rs.Cols > 0 && rs.Rows > 0 {
				_ = pty.Setsize(f, &pty.Winsize{Cols: uint16(rs.Cols), Rows: uint16(rs.Rows)})
			}
			continue
		}
		if _, err := f.Write(data); err != nil {
			if !errors.Is(err, io.EOF) {
				return
			}
		}
	}
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}
