// Package daemon is the node daemon: it owns the works on one machine (a
// folder with a worktree per repo, and a tmux session for the lead agent)
// and serves them over HTTP and WebSockets.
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
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"
	"github.com/creack/pty"

	"github.com/vaibhavkaul/lasagna/internal/api"
	"github.com/vaibhavkaul/lasagna/internal/links"
	"github.com/vaibhavkaul/lasagna/internal/setup"
	"github.com/vaibhavkaul/lasagna/internal/store"
	"github.com/vaibhavkaul/lasagna/internal/tmux"
	"github.com/vaibhavkaul/lasagna/internal/work"
	"github.com/vaibhavkaul/lasagna/internal/worktree"
)

// Server is one node's daemon.
type Server struct {
	Tmux  tmux.Tmux
	Token string
	Store *store.Store
	// StateDir holds the works, the config and the generated Claude settings.
	StateDir string
	// Exe is the lasagna binary Claude's hooks run (`<Exe> hook <event>`).
	Exe string
	// HookSocket is the unix socket hooks post to. Empty means agents are
	// started without hooks.
	HookSocket string
	// RailCommand and WorkpaneCommand, when set, are the shell commands of
	// the narrow panes left and right of every work's agent. Empty means no
	// pane (tests, remote-only nodes).
	RailCommand     string
	WorkpaneCommand string
	// PaneEnv is extra NAME=value environment for every pane.
	PaneEnv []string
	// ClaudeConfig is Claude Code's ~/.claude.json, where work folders are
	// pre-trusted. Empty means the real one.
	ClaudeConfig string

	mu       sync.Mutex
	subs     map[chan api.Event]struct{}
	setup    sync.Once
	kick     chan struct{}
	kickInit sync.Once
	// changing serializes changes to works, so two add-repos can't race.
	changing sync.Mutex
}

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
	mux.HandleFunc("GET /works", guard(s.listHandler))
	mux.HandleFunc("POST /works", guard(s.createHandler))
	mux.HandleFunc("GET /works/{id}", guard(s.getHandler))
	mux.HandleFunc("PATCH /works/{id}", guard(s.patchHandler))
	mux.HandleFunc("DELETE /works/{id}", guard(s.deleteHandler))
	mux.HandleFunc("POST /works/{id}/repos", guard(s.addRepoHandler))
	mux.HandleFunc("POST /works/{id}/tickets", guard(s.linkTicketHandler))
	mux.HandleFunc("POST /hooks", guard(s.hookHandler))
	mux.HandleFunc("GET /events", guard(s.eventsHandler))
	mux.HandleFunc("GET /works/{id}/attach", guard(s.attachHandler))
	mux.HandleFunc("GET /view/{id}", guard(s.viewHandler))
	return mux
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

// Watch marks works whose tmux session has gone as ended, and runs until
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

// Works lists the node's works.
func (s *Server) Works() ([]api.Work, error) { return s.Store.List() }

func (s *Server) config() setup.Config {
	cfg, _ := setup.Load(s.StateDir)
	return cfg
}

// isClaude reports whether command starts Claude Code, which then gets the
// hooks that report its status and a pre-trusted folder.
func isClaude(command string) bool {
	f := strings.Fields(command)
	return len(f) > 0 && filepath.Base(f[0]) == "claude"
}

// Create starts a new piece of work: it links the tickets named in the
// summary (or creates one in req.JiraSpace when none is named), makes the
// folder and its CLAUDE.md, and starts the lead agent there. A work starts
// with no repos; the agent adds them as it needs them.
func (s *Server) Create(req api.CreateWork) (api.Work, error) {
	s.changing.Lock()
	defer s.changing.Unlock()
	summary := strings.TrimSpace(req.Summary)
	if summary == "" {
		return api.Work{}, errors.New("a work needs a summary")
	}
	cfg := s.config()

	var tickets []api.Ticket
	var refreshErr string
	if keys := work.Keys(summary); len(keys) > 0 {
		found, err := links.Tickets(keys)
		switch {
		case errors.Is(err, links.ErrNotFound):
			return api.Work{}, err
		case err != nil:
			// Jira can't be asked right now: link the keys anyway and say why
			// their details are missing.
			refreshErr = err.Error()
		}
		for _, k := range keys {
			t := found[k]
			t.Key, t.How = k, api.TicketLinked
			tickets = append(tickets, t)
		}
	} else if space := strings.ToUpper(strings.TrimSpace(req.JiraSpace)); space != "" {
		issueType := cfg.Jira.IssueType
		if issueType == "" {
			issueType = "Task"
		}
		t, err := links.CreateTicket(space, issueType, summary)
		if err != nil {
			return api.Work{}, err
		}
		tickets = append(tickets, t)
	}

	id := work.NewID()
	for {
		if _, err := s.Store.Get(id); errors.Is(err, store.ErrNotFound) {
			break
		}
		id = work.NewID()
	}
	folder := filepath.Join(s.StateDir, "work", id)
	if err := os.MkdirAll(folder, 0o755); err != nil {
		return api.Work{}, err
	}
	command := req.Command
	if command == "" {
		command = "claude"
	}
	status := api.StatusRunning
	if isClaude(command) && s.HookSocket != "" {
		status = api.StatusStarting
	}
	w, err := s.Store.Insert(api.Work{ID: id, Summary: summary, Folder: folder, Session: id, Status: status})
	if err != nil {
		return api.Work{}, err
	}
	for _, t := range tickets {
		if err := s.Store.AddTicket(id, t); err != nil {
			return api.Work{}, err
		}
	}
	if refreshErr != "" {
		_, _ = s.Store.SetError(id, refreshErr)
	}
	if w, err = s.Store.Get(id); err != nil {
		return api.Work{}, err
	}
	if err := work.WriteClaudeMD(w, repoRefs(cfg), cfg.Workdir); err != nil {
		return api.Work{}, err
	}
	if err := s.start(w, command); err != nil {
		_, _ = s.Tmux.Run("kill-session", "-t", "="+w.Session)
		_ = s.Store.Delete(id)
		_ = os.RemoveAll(folder)
		return api.Work{}, err
	}
	s.publish("created", w)
	s.Refresh()
	return w, nil
}

func repoRefs(cfg setup.Config) []work.RepoRef {
	refs := make([]work.RepoRef, 0, len(cfg.Repos))
	for _, r := range cfg.Repos {
		refs = append(refs, work.RepoRef{Name: r.Name, Path: r.Path})
	}
	return refs
}

// start opens the work's tmux session with the lead agent, then the rail
// and work panes beside it.
func (s *Server) start(w api.Work, command string) error {
	if isClaude(command) {
		if s.HookSocket != "" {
			settings, err := s.claudeSettings()
			if err != nil {
				return err
			}
			command += " --settings " + tmux.Quote(settings)
		}
		path := s.ClaudeConfig
		if path == "" {
			path = work.ClaudeConfigPath()
		}
		if err := work.PreTrust(path, w.Folder); err != nil {
			return fmt.Errorf("pre-trusting %s for Claude: %w", w.Folder, err)
		}
	}
	env := []string{"LASAGNA_WORK=" + w.ID}
	if s.HookSocket != "" {
		env = append(env, "LASAGNA_HOOK_SOCKET="+s.HookSocket)
	}
	env = append(env, s.PaneEnv...)
	args := []string{"new-session", "-d", "-s", w.Session, "-c", w.Folder, "-x", "220", "-y", "60"}
	for _, kv := range env {
		args = append(args, "-e", kv)
	}
	if _, err := s.Tmux.Run(append(args, command)...); err != nil {
		return err
	}
	s.setup.Do(s.serverOptions)
	split := func(pane string, extra ...string) (string, error) {
		a := []string{"split-window", "-h", "-t", "=" + w.Session + ":", "-c", w.Folder, "-P", "-F", "#{pane_id}"}
		a = append(a, extra...)
		for _, kv := range env {
			a = append(a, "-e", kv)
		}
		return s.Tmux.Run(append(a, pane)...)
	}
	// The rail and work pane keep their widths whatever the terminal's size:
	// a client attaching or resizing changes only the agent pane.
	var fixed []string
	if s.WorkpaneCommand != "" {
		pane, err := split(s.WorkpaneCommand, "-l", "46")
		if err != nil {
			return err
		}
		fixed = append(fixed, "resize-pane -t "+pane+" -x 46")
		// Back to the agent, so the rail splits off its left side.
		if _, err := s.Tmux.Run("select-pane", "-t", "="+w.Session+":.0"); err != nil {
			return err
		}
	}
	if s.RailCommand != "" {
		pane, err := split(s.RailCommand, "-b", "-l", "34")
		if err != nil {
			return err
		}
		fixed = append(fixed, "resize-pane -t "+pane+" -x 34")
		if _, err := s.Tmux.Run("select-pane", "-t", pane); err != nil {
			return err
		}
	}
	if len(fixed) > 0 {
		if _, err := s.Tmux.Run("set-hook", "-w", "-t", "="+w.Session+":", "window-resized", strings.Join(fixed, " ; ")); err != nil {
			return err
		}
	}
	return nil
}

// claudeSettings writes the settings file every lead agent is given with
// --settings: hooks that report status to this daemon. It is loaded on top
// of the user's own settings and changes nothing of theirs.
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

// Get returns one work.
func (s *Server) Get(id string) (api.Work, error) { return s.Store.Get(id) }

// SetSummary changes a work's summary and rewrites its CLAUDE.md. Branches
// already made keep their names.
func (s *Server) SetSummary(id, summary string) (api.Work, error) {
	s.changing.Lock()
	defer s.changing.Unlock()
	summary = strings.TrimSpace(summary)
	if summary == "" {
		return api.Work{}, errors.New("a work needs a summary")
	}
	if err := s.Store.SetSummary(id, summary); err != nil {
		return api.Work{}, err
	}
	return s.changed(id)
}

// AddRepo makes a worktree of one of the work dir's repos inside the work's
// folder, on the work's branch.
func (s *Server) AddRepo(id, name string) (api.Work, error) {
	s.changing.Lock()
	defer s.changing.Unlock()
	w, err := s.Store.Get(id)
	if err != nil {
		return api.Work{}, err
	}
	for _, r := range w.Repos {
		if r.Name == name {
			return w, nil // already there
		}
	}
	cfg := s.config()
	ref, ok := cfg.Repo(name)
	if !ok {
		var names []string
		for _, r := range cfg.Repos {
			names = append(names, r.Name)
		}
		return api.Work{}, fmt.Errorf("%q is not a repo of the work dir (%s); run `lasagna setup` if it is new", name, strings.Join(names, ", "))
	}
	repo, err := worktree.Open(ref.Path)
	if err != nil {
		return api.Work{}, err
	}
	branch := work.Branch(w)
	path := filepath.Join(w.Folder, name)
	if _, err := repo.Create(branch, path); err != nil {
		return api.Work{}, err
	}
	if err := s.Store.AddRepo(id, api.WorkRepo{Name: name, Path: repo.Root, Worktree: path, Branch: branch}); err != nil {
		_ = repo.Remove(path)
		return api.Work{}, err
	}
	return s.changed(id)
}

// LinkTicket links another ticket to a work, after checking Jira knows it.
func (s *Server) LinkTicket(id, key string) (api.Work, error) {
	s.changing.Lock()
	defer s.changing.Unlock()
	key = strings.ToUpper(strings.TrimSpace(key))
	if !work.IsKey(key) {
		return api.Work{}, fmt.Errorf("%q is not an issue key", key)
	}
	if _, err := s.Store.Get(id); err != nil {
		return api.Work{}, err
	}
	t := api.Ticket{Key: key, How: api.TicketLinked}
	found, err := links.Tickets([]string{key})
	if errors.Is(err, links.ErrNotFound) {
		return api.Work{}, err
	}
	if f, ok := found[key]; ok {
		t.Title, t.Status, t.URL = f.Title, f.Status, f.URL
	}
	if err := s.Store.AddTicket(id, t); err != nil {
		return api.Work{}, err
	}
	return s.changed(id)
}

// changed rewrites a work's CLAUDE.md, tells the clients, and refreshes its
// links. The caller holds s.changing.
func (s *Server) changed(id string) (api.Work, error) {
	w, err := s.Store.Get(id)
	if err != nil {
		return api.Work{}, err
	}
	cfg := s.config()
	if err := work.WriteClaudeMD(w, repoRefs(cfg), cfg.Workdir); err != nil {
		return api.Work{}, err
	}
	s.publish("updated", w)
	s.Refresh()
	return w, nil
}

func (s *Server) publish(kind string, w api.Work) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.broadcast(api.Event{Type: kind, Work: &w})
}

// StatusFor maps a Claude Code hook event to a work status. Empty means the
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
	return s.setStatus(h.Work, status)
}

func (s *Server) setStatus(id, status string) error {
	changed, err := s.Store.SetStatus(id, status)
	if err != nil || !changed {
		return err
	}
	s.mu.Lock()
	s.broadcast(api.Event{Type: "status", ID: id, Status: status})
	s.mu.Unlock()
	return nil
}

// serverOptions sets what every UI on this socket relies on: no delay on
// Escape, and no status line (the rail shows the works).
func (s *Server) serverOptions() {
	_, _ = s.Tmux.Run("set-option", "-s", "escape-time", "0")
	_, _ = s.Tmux.Run("set-option", "-g", "status", "off")
}

// Delete ends a work's session and forgets it. Its folder and worktrees
// stay unless remove, which also deletes each branch git calls merged.
func (s *Server) Delete(id string, remove bool) error {
	s.changing.Lock()
	defer s.changing.Unlock()
	w, err := s.Store.Get(id)
	if err != nil {
		return err
	}
	if _, err := s.Tmux.Run("kill-session", "-t", "="+w.Session); err != nil && !strings.Contains(err.Error(), "can't find") && !tmux.NoServer(err) {
		return err
	}
	if remove {
		for _, r := range w.Repos {
			repo, err := worktree.Open(r.Path)
			if err != nil {
				continue
			}
			if err := repo.Remove(r.Worktree); err != nil {
				return err
			}
			// -d, not -D: a branch with commits nowhere else is kept.
			_ = exec.Command("git", "-C", repo.Root, "branch", "-d", r.Branch).Run()
		}
		if err := os.RemoveAll(w.Folder); err != nil {
			return err
		}
	}
	if err := s.Store.Delete(id); err != nil {
		return err
	}
	s.mu.Lock()
	s.broadcast(api.Event{Type: "removed", ID: id})
	s.mu.Unlock()
	return nil
}

// reap marks works whose session is gone as ended.
func (s *Server) reap() {
	works, err := s.Store.List()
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
	for _, w := range works {
		if !alive[w.Session] && w.Status != api.StatusEnded {
			_ = s.setStatus(w.ID, api.StatusEnded)
		}
	}
}

func (s *Server) listHandler(w http.ResponseWriter, _ *http.Request) {
	works, err := s.Works()
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	writeJSON(w, http.StatusOK, works)
}

func (s *Server) getHandler(w http.ResponseWriter, r *http.Request) {
	wk, err := s.Get(r.PathValue("id"))
	reply(w, http.StatusOK, wk, err)
}

func (s *Server) createHandler(w http.ResponseWriter, r *http.Request) {
	var req api.CreateWork
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	wk, err := s.Create(req)
	reply(w, http.StatusCreated, wk, err)
}

func (s *Server) patchHandler(w http.ResponseWriter, r *http.Request) {
	var req api.Patch
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	wk, err := s.SetSummary(r.PathValue("id"), req.Summary)
	reply(w, http.StatusOK, wk, err)
}

func (s *Server) addRepoHandler(w http.ResponseWriter, r *http.Request) {
	var req api.AddRepo
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	wk, err := s.AddRepo(r.PathValue("id"), req.Repo)
	reply(w, http.StatusOK, wk, err)
}

func (s *Server) linkTicketHandler(w http.ResponseWriter, r *http.Request) {
	var req api.LinkTicket
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	wk, err := s.LinkTicket(r.PathValue("id"), req.Key)
	reply(w, http.StatusOK, wk, err)
}

func (s *Server) deleteHandler(w http.ResponseWriter, r *http.Request) {
	err := s.Delete(r.PathValue("id"), r.URL.Query().Get("remove") == "1")
	if err != nil {
		reply(w, 0, nil, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// reply writes v, or err with 404 for an unknown work and 400 otherwise.
func reply(w http.ResponseWriter, status int, v any, err error) {
	switch {
	case errors.Is(err, store.ErrNotFound):
		http.Error(w, err.Error(), http.StatusNotFound)
	case err != nil:
		http.Error(w, err.Error(), http.StatusBadRequest)
	default:
		writeJSON(w, status, v)
	}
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

	works, err := s.Works()
	if err != nil {
		return
	}
	if err := wsjson.Write(ctx, c, api.Event{Type: "snapshot", Works: works}); err != nil {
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

// attachHandler streams a work's terminal: a tmux client runs in a PTY here,
// its output goes to the WebSocket as binary messages, binary messages
// coming back are typed into it, and a text message {"type":"resize"} sizes it.
func (s *Server) attachHandler(w http.ResponseWriter, r *http.Request) {
	wk, err := s.Store.Get(r.PathValue("id"))
	if err != nil {
		http.Error(w, "no such work", http.StatusNotFound)
		return
	}
	if _, err := s.Tmux.Run("has-session", "-t", "="+wk.Session); err != nil {
		http.Error(w, "work has no session", http.StatusNotFound)
		return
	}
	c, err := websocket.Accept(w, r, nil)
	if err != nil {
		return
	}
	defer c.CloseNow()
	c.SetReadLimit(1 << 20)

	cmd := s.Tmux.Command("attach-session", "-t", "="+wk.Session)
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
