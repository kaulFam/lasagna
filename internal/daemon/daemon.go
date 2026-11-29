// Package daemon is the node daemon: it owns the spaces (a git worktree and
// a tmux session each) on one machine and serves them over HTTP and
// WebSockets.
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
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"
	"github.com/creack/pty"

	"github.com/vaibhavkaul/lasagna/internal/api"
	"github.com/vaibhavkaul/lasagna/internal/store"
	"github.com/vaibhavkaul/lasagna/internal/tmux"
	"github.com/vaibhavkaul/lasagna/internal/worktree"
)

// Server is one node's daemon.
type Server struct {
	Tmux  tmux.Tmux
	Token string
	Store *store.Store
	// StateDir holds the worktrees and the generated Claude settings.
	StateDir string
	// Exe is the lasagna binary Claude's hooks run (`<Exe> hook <event>`).
	Exe string
	// HookSocket is the unix socket hooks post to. Empty means agents are
	// started without hooks.
	HookSocket string
	// RailCommand, when set, is the shell command for a narrow rail pane
	// added to the left of every space. Empty means no rail (tests, remote-
	// only nodes).
	RailCommand string
	// PaneEnv is extra NAME=value environment for every pane.
	PaneEnv []string

	mu    sync.Mutex
	subs  map[chan api.Event]struct{}
	setup sync.Once
}

var validName = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)

// Handler returns the daemon's HTTP routes behind the bearer token.
func (s *Server) Handler() http.Handler { return s.routes(s.auth) }

// LocalHandler is the same routes without the token, for the unix socket in
// the state dir: only this user can reach it.
func (s *Server) LocalHandler() http.Handler {
	return s.routes(func(h http.HandlerFunc) http.HandlerFunc { return h })
}

func (s *Server) routes(guard func(http.HandlerFunc) http.HandlerFunc) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /health", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "socket": s.Tmux.Socket})
	})
	mux.HandleFunc("GET /spaces", guard(s.listHandler))
	mux.HandleFunc("POST /spaces", guard(s.createHandler))
	mux.HandleFunc("DELETE /spaces/{name}", guard(s.deleteHandler))
	mux.HandleFunc("POST /hooks", guard(s.hookHandler))
	mux.HandleFunc("GET /events", guard(s.eventsHandler))
	mux.HandleFunc("GET /spaces/{name}/attach", guard(s.attachHandler))
	mux.HandleFunc("GET /view/{name}", guard(s.viewHandler))
	return mux
}

// Watch marks spaces whose tmux session has gone as ended, and runs until
// ctx ends.
func (s *Server) Watch(ctx context.Context) {
	t := time.NewTicker(2 * time.Second)
	defer t.Stop()
	for {
		s.reap()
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

// Spaces lists the node's spaces.
func (s *Server) Spaces() ([]api.Space, error) { return s.Store.List() }

// isClaude reports whether command starts Claude Code, which then gets the
// hooks that report its status.
func isClaude(command string) bool {
	f := strings.Fields(command)
	return len(f) > 0 && filepath.Base(f[0]) == "claude"
}

// sessionName turns repo and key into a tmux session name (no dots or
// colons).
func sessionName(repo, key string) string {
	r := strings.NewReplacer(".", "_", ":", "_", " ", "_")
	return r.Replace(repo + "-" + key)
}

// Create starts a space. With a repo and key it first makes the worktree.
func (s *Server) Create(req api.CreateSpace) (api.Space, error) {
	sp := api.Space{Name: req.Name}
	var repo worktree.Repo
	if req.Repo != "" {
		var err error
		if repo, err = worktree.Open(req.Repo); err != nil {
			return api.Space{}, err
		}
		if !worktree.ValidKey.MatchString(req.Key) {
			return api.Space{}, fmt.Errorf("invalid key %q", req.Key)
		}
		if sp.Name == "" {
			sp.Name = sessionName(repo.Name, req.Key)
		}
		if err := repo.Check(); err != nil {
			return api.Space{}, err
		}
	} else if req.Dir == "" {
		req.Dir, _ = os.UserHomeDir()
	}
	if !validName.MatchString(sp.Name) {
		return api.Space{}, fmt.Errorf("invalid space name %q", sp.Name)
	}
	if _, err := s.Store.Get(sp.Name); err == nil {
		return api.Space{}, fmt.Errorf("space %q already exists", sp.Name)
	}
	sp.Session = sp.Name
	sp.Dir = req.Dir
	if req.Repo != "" {
		path := filepath.Join(s.StateDir, "worktrees", repo.Name, req.Key)
		branch, err := repo.Create(req.Key, path)
		if err != nil {
			return api.Space{}, err
		}
		sp.Repo, sp.Worktree, sp.Branch, sp.Dir = repo.Root, path, branch, path
	}
	if req.Command == "" {
		req.Command = "claude"
	}
	sp.Status = api.StatusRunning
	command := req.Command
	if isClaude(command) && s.HookSocket != "" {
		settings, err := s.claudeSettings()
		if err != nil {
			return api.Space{}, err
		}
		command += " --settings " + tmux.Quote(settings)
		sp.Status = api.StatusStarting
	}
	sp, err := s.Store.Insert(sp)
	if err != nil {
		return api.Space{}, err
	}
	if err := s.startSession(sp, command); err != nil {
		_ = s.Store.Delete(sp.Name)
		if sp.Worktree != "" {
			_ = repo.Remove(sp.Worktree)
		}
		return api.Space{}, err
	}
	s.mu.Lock()
	created := sp
	s.broadcast(api.Event{Type: "created", Space: &created})
	s.mu.Unlock()
	return sp, nil
}

func (s *Server) startSession(sp api.Space, command string) error {
	env := []string{"LASAGNA_SPACE=" + sp.Name}
	if s.HookSocket != "" {
		env = append(env, "LASAGNA_HOOK_SOCKET="+s.HookSocket)
	}
	env = append(env, s.PaneEnv...)
	args := []string{"new-session", "-d", "-s", sp.Session, "-c", sp.Dir, "-x", "220", "-y", "60"}
	for _, kv := range env {
		args = append(args, "-e", kv)
	}
	if _, err := s.Tmux.Run(append(args, command)...); err != nil {
		return err
	}
	s.setup.Do(s.serverOptions)
	if s.RailCommand == "" {
		return nil
	}
	split := []string{"split-window", "-h", "-b", "-l", "34", "-t", "=" + sp.Session + ":", "-c", sp.Dir, "-P", "-F", "#{pane_id}"}
	for _, kv := range env {
		split = append(split, "-e", kv)
	}
	pane, err := s.Tmux.Run(append(split, s.RailCommand)...)
	if err != nil {
		return err
	}
	_, err = s.Tmux.Run("select-pane", "-t", pane)
	return err
}

// claudeSettings writes (once) the settings file every Claude a space starts
// is given with --settings: hooks that report status to this daemon. It is
// loaded on top of the user's own settings and changes nothing of theirs.
func (s *Server) claudeSettings() (string, error) {
	path := filepath.Join(s.StateDir, "claude-settings.json")
	hook := func(event string) []map[string]any {
		entry := map[string]any{"hooks": []map[string]any{{
			"type":    "command",
			"command": tmux.Quote(s.Exe) + " hook " + event,
			"timeout": 5,
		}}}
		if event == "PreToolUse" {
			entry["matcher"] = "*"
		}
		return []map[string]any{entry}
	}
	hooks := map[string]any{}
	for _, ev := range []string{"SessionStart", "UserPromptSubmit", "PreToolUse", "Notification", "Stop", "SessionEnd"} {
		hooks[ev] = hook(ev)
	}
	b, err := json.MarshalIndent(map[string]any{"hooks": hooks}, "", "  ")
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(s.StateDir, 0o700); err != nil {
		return "", err
	}
	return path, os.WriteFile(path, b, 0o600)
}

// StatusFor maps a Claude Code hook event to a space status. Empty means the
// event says nothing about status.
func StatusFor(event string) string {
	switch event {
	case "SessionStart", "Stop":
		return api.StatusIdle
	case "UserPromptSubmit", "PreToolUse", "PostToolUse":
		return api.StatusWorking
	case "Notification":
		return api.StatusNeedsInput
	case "SessionEnd":
		return api.StatusEnded
	}
	return ""
}

// Hook applies one hook event.
func (s *Server) Hook(h api.Hook) error {
	status := StatusFor(h.Event)
	if status == "" {
		return nil
	}
	return s.setStatus(h.Space, status)
}

func (s *Server) setStatus(name, status string) error {
	changed, err := s.Store.SetStatus(name, status)
	if err != nil || !changed {
		return err
	}
	s.mu.Lock()
	s.broadcast(api.Event{Type: "status", Name: name, Status: status})
	s.mu.Unlock()
	return nil
}

// serverOptions sets what every UI on this socket relies on: no delay on
// Escape, and no status line (the rail shows the spaces).
func (s *Server) serverOptions() {
	_, _ = s.Tmux.Run("set-option", "-s", "escape-time", "0")
	_, _ = s.Tmux.Run("set-option", "-g", "status", "off")
}

// Delete ends a space's session and forgets it. The worktree stays unless
// removeWorktree.
func (s *Server) Delete(name string, removeWorktree bool) error {
	sp, err := s.Store.Get(name)
	if err != nil {
		return err
	}
	if _, err := s.Tmux.Run("kill-session", "-t", "="+sp.Session); err != nil && !strings.Contains(err.Error(), "can't find") && !tmux.NoServer(err) {
		return err
	}
	if removeWorktree && sp.Worktree != "" {
		if repo, err := worktree.Open(sp.Repo); err == nil {
			if err := repo.Remove(sp.Worktree); err != nil {
				return err
			}
		}
	}
	if err := s.Store.Delete(name); err != nil {
		return err
	}
	s.mu.Lock()
	s.broadcast(api.Event{Type: "removed", Name: name})
	s.mu.Unlock()
	return nil
}

// reap marks spaces whose session is gone as ended.
func (s *Server) reap() {
	spaces, err := s.Store.List()
	if err != nil {
		return
	}
	out, err := s.Tmux.Run("list-sessions", "-F", "#{session_name}")
	if err != nil && !tmux.NoServer(err) {
		return
	}
	alive := map[string]bool{}
	for _, n := range strings.Split(out, "\n") {
		alive[n] = true
	}
	for _, sp := range spaces {
		if !alive[sp.Session] && sp.Status != api.StatusEnded {
			_ = s.setStatus(sp.Name, api.StatusEnded)
		}
	}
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
	err := s.Delete(r.PathValue("name"), r.URL.Query().Get("remove_worktree") == "1")
	if errors.Is(err, store.ErrNotFound) {
		http.Error(w, err.Error(), http.StatusNotFound)
		return
	}
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) hookHandler(w http.ResponseWriter, r *http.Request) {
	var h api.Hook
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&h); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	if err := s.Hook(h); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	w.WriteHeader(http.StatusNoContent)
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
	sp, err := s.Store.Get(r.PathValue("name"))
	if err != nil {
		http.Error(w, "no such space", http.StatusNotFound)
		return
	}
	if _, err := s.Tmux.Run("has-session", "-t", "="+sp.Session); err != nil {
		http.Error(w, "space has no session", http.StatusNotFound)
		return
	}
	c, err := websocket.Accept(w, r, nil)
	if err != nil {
		return
	}
	defer c.CloseNow()
	c.SetReadLimit(1 << 20)

	cmd := s.Tmux.Command("attach-session", "-t", "="+sp.Session)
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
