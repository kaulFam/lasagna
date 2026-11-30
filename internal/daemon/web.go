package daemon

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"

	"github.com/vaibhavkaul/lasagna/internal/api"
	"github.com/vaibhavkaul/lasagna/internal/web"
)

// The browser UI signs in once and then carries a session cookie, so the
// token never sits in the page, and a link with the token is redirected
// to one without it.
const (
	sessionCookie = "lasagna_session"
	sessionTTL    = 30 * 24 * time.Hour
	// A login code (POST /web/code) signs a browser in once, and only for
	// a short while.
	loginCodeTTL = 10 * time.Minute
)

// webState is the browser UI's sign-ins: session ids and one-time login
// codes, each with when it expires. Nothing is written down: a restarted
// daemon asks browsers to sign in again.
type webState struct {
	mu       sync.Mutex
	sessions map[string]time.Time
	codes    map[string]time.Time
	// now is time.Now, swapped by tests.
	now func() time.Time
}

var webStates sync.Map // *Server -> *webState

// webAuth is the server's sign-in state, made on first use.
func (s *Server) webAuth() *webState {
	v, _ := webStates.LoadOrStore(s, &webState{sessions: map[string]time.Time{}, codes: map[string]time.Time{}, now: time.Now})
	return v.(*webState)
}

// SetWebClock replaces the clock sign-ins expire by. For tests.
func (s *Server) SetWebClock(now func() time.Time) {
	st := s.webAuth()
	st.mu.Lock()
	st.now = now
	st.mu.Unlock()
}

func randomHex(n int) string {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	return hex.EncodeToString(b)
}

// LoginCode makes a one-time code that signs a browser in.
func (s *Server) LoginCode() string {
	st := s.webAuth()
	st.mu.Lock()
	defer st.mu.Unlock()
	code := randomHex(16)
	st.codes[code] = st.now().Add(loginCodeTTL)
	return code
}

// takeCode spends a login code, reporting whether it was good.
func (st *webState) takeCode(code string) bool {
	st.mu.Lock()
	defer st.mu.Unlock()
	exp, ok := st.codes[code]
	delete(st.codes, code)
	return ok && st.now().Before(exp)
}

func (st *webState) newSession() string {
	st.mu.Lock()
	defer st.mu.Unlock()
	id := randomHex(32)
	st.sessions[id] = st.now().Add(sessionTTL)
	return id
}

func (st *webState) valid(id string) bool {
	st.mu.Lock()
	defer st.mu.Unlock()
	exp, ok := st.sessions[id]
	if ok && !st.now().Before(exp) {
		delete(st.sessions, id)
		return false
	}
	return ok
}

// webSignedIn reports whether a request carries a live session cookie.
func (s *Server) webSignedIn(r *http.Request) bool {
	c, err := r.Cookie(sessionCookie)
	return err == nil && c.Value != "" && s.webAuth().valid(c.Value)
}

// setSession signs the browser in. The cookie is Secure when the page came
// over HTTPS (directly, or through a proxy such as tailscale serve).
func (s *Server) setSession(w http.ResponseWriter, r *http.Request) {
	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookie,
		Value:    s.webAuth().newSession(),
		Path:     "/",
		MaxAge:   int(sessionTTL / time.Second),
		HttpOnly: true,
		SameSite: http.SameSiteStrictMode,
		Secure:   r.TLS != nil || r.Header.Get("X-Forwarded-Proto") == "https",
	})
}

// webRoutes adds the browser UI and the calls only it needs.
func (s *Server) webRoutes(mux *http.ServeMux, guard func(http.HandlerFunc) http.HandlerFunc) {
	mux.HandleFunc("GET /{$}", s.page)
	mux.Handle("GET /app/", web.Assets())
	// /login?code=... signs in with a one-time code; /login?token=... and
	// /?token=... with the link `lasagna web` prints; plain /login is the
	// page, which asks for the token.
	mux.HandleFunc("GET /login", func(w http.ResponseWriter, r *http.Request) {
		if code := r.URL.Query().Get("code"); code != "" {
			if !s.webAuth().takeCode(code) {
				http.Redirect(w, r, "/?login=expired", http.StatusSeeOther)
				return
			}
			s.setSession(w, r)
			http.Redirect(w, r, "/", http.StatusSeeOther)
			return
		}
		s.page(w, r)
	})
	mux.HandleFunc("GET /web", guard(s.webStatusHandler))
	mux.HandleFunc("POST /web", guard(s.setWebHandler))
	mux.HandleFunc("POST /session", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Token string `json:"token"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		if subtle.ConstantTimeCompare([]byte(strings.TrimSpace(req.Token)), []byte(s.Token)) != 1 {
			http.Error(w, "that isn't this daemon's token", http.StatusUnauthorized)
			return
		}
		s.setSession(w, r)
		w.WriteHeader(http.StatusNoContent)
	})
	mux.HandleFunc("POST /logout", func(w http.ResponseWriter, r *http.Request) {
		if c, err := r.Cookie(sessionCookie); err == nil {
			st := s.webAuth()
			st.mu.Lock()
			delete(st.sessions, c.Value)
			st.mu.Unlock()
		}
		http.SetCookie(w, &http.Cookie{Name: sessionCookie, Value: "", Path: "/", MaxAge: -1, HttpOnly: true, SameSite: http.SameSiteStrictMode})
		w.WriteHeader(http.StatusNoContent)
	})
	mux.HandleFunc("GET /web/me", guard(func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusOK, map[string]string{"version": s.Version})
	}))
	mux.HandleFunc("POST /web/code", guard(func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusOK, map[string]string{"code": s.LoginCode()})
	}))
	mux.HandleFunc("POST /works/{id}/send", guard(s.sendHandler))
	mux.HandleFunc("POST /works/{id}/keys", guard(s.keysHandler))
	mux.HandleFunc("GET /works/{id}/screen", guard(s.screenHandler))
}

// page serves the app. A link with ?token= signs the browser in and is
// sent on without the token, so it leaves the address bar and history.
func (s *Server) page(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Referrer-Policy", "no-referrer")
	q := r.URL.Query()
	tok, ok := q["token"]
	if !ok {
		web.Index(w, r)
		return
	}
	if len(tok) != 1 || subtle.ConstantTimeCompare([]byte(strings.TrimSpace(tok[0])), []byte(s.Token)) != 1 {
		http.Redirect(w, r, "/login?login=bad", http.StatusSeeOther)
		return
	}
	s.setSession(w, r)
	q.Del("token")
	to := "/"
	if len(q) > 0 {
		to += "?" + q.Encode()
	}
	http.Redirect(w, r, to, http.StatusSeeOther)
}

// agentPane is the tmux target of a work's agent pane.
func (s *Server) agentPane(w api.Work) (string, error) {
	if _, err := s.Tmux.Run("has-session", "-t", "="+w.Session); err != nil {
		return "", errors.New("this work has no running agent")
	}
	target, err := s.Tmux.Run("show-options", "-v", "-t", "="+w.Session+":", "@lasagna_agent")
	target = strings.TrimSpace(target)
	if err != nil || target == "" {
		return "=" + w.Session + ":", nil
	}
	return target, nil
}

// Send is the body of POST /works/{id}/send.
type Send struct {
	Text  string `json:"text"`
	Enter bool   `json:"enter"`
}

// sendHandler types text into a work's agent as a paste, so several lines
// arrive as one message, then presses Enter when asked.
func (s *Server) sendHandler(w http.ResponseWriter, r *http.Request) {
	wk, err := s.Store.Get(r.PathValue("id"))
	if err != nil {
		http.Error(w, "no such work", http.StatusNotFound)
		return
	}
	var req Send
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	pane, err := s.agentPane(wk)
	if err != nil {
		http.Error(w, err.Error(), http.StatusConflict)
		return
	}
	if req.Text != "" {
		buf := "lasagna-web-" + randomHex(4)
		if _, err := s.Tmux.Run("set-buffer", "-b", buf, "--", req.Text); err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		// -p pastes as a bracketed paste when the program asked for one,
		// as Claude Code does, so newlines don't send the message early.
		if _, err := s.Tmux.Run("paste-buffer", "-p", "-d", "-b", buf, "-t", pane); err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
	}
	if req.Enter {
		if _, err := s.Tmux.Run("send-keys", "-t", pane, "Enter"); err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
	}
	w.WriteHeader(http.StatusNoContent)
}

// QuickKeys are the keys the web UI's buttons may press, by tmux name.
var QuickKeys = map[string]bool{
	"Escape": true, "C-c": true, "Enter": true, "Tab": true, "BTab": true, "BSpace": true, "Space": true,
	"Up": true, "Down": true, "Left": true, "Right": true,
	"1": true, "2": true, "3": true, "4": true, "5": true, "y": true, "n": true,
}

// keysHandler presses named keys in a work's agent pane.
func (s *Server) keysHandler(w http.ResponseWriter, r *http.Request) {
	wk, err := s.Store.Get(r.PathValue("id"))
	if err != nil {
		http.Error(w, "no such work", http.StatusNotFound)
		return
	}
	var req struct {
		Keys []string `json:"keys"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	if len(req.Keys) == 0 {
		http.Error(w, "no keys", http.StatusBadRequest)
		return
	}
	for _, k := range req.Keys {
		if !QuickKeys[k] {
			http.Error(w, fmt.Sprintf("key %q isn't one the web UI may press", k), http.StatusBadRequest)
			return
		}
	}
	pane, err := s.agentPane(wk)
	if err != nil {
		http.Error(w, err.Error(), http.StatusConflict)
		return
	}
	if _, err := s.Tmux.Run(append([]string{"send-keys", "-t", pane}, req.Keys...)...); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// Screen is one frame of a work's agent pane on GET /works/{id}/screen:
// the pane's size, its lines with their colours, and the cursor.
type Screen struct {
	T    string   `json:"t"` // "screen"
	Cols int      `json:"cols"`
	Rows int      `json:"rows"`
	Text []string `json:"lines"`
	CX   int      `json:"cx"`
	CY   int      `json:"cy"`
	// Fitted says the window was resized to this browser's screen.
	Fitted bool `json:"fitted"`
}

// screenMsg is what the browser sends on the screen stream: typed input, or
// a request to resize the work's window to its screen and back.
type screenMsg struct {
	T    string `json:"t"` // input, fit, unfit
	Data string `json:"data,omitempty"`
	Cols int    `json:"cols,omitempty"`
	Rows int    `json:"rows,omitempty"`
}

// screenInterval is how often the screen stream looks at the pane.
const screenInterval = 120 * time.Millisecond

// screenHandler streams the agent pane alone, not the whole window the TUI
// shows it in, by reading the pane's contents and sending what the browser
// types as keys. Reading beats attaching a client here: an attached client
// gets the rail and the work pane too.
func (s *Server) screenHandler(w http.ResponseWriter, r *http.Request) {
	wk, err := s.Store.Get(r.PathValue("id"))
	if err != nil {
		http.Error(w, "no such work", http.StatusNotFound)
		return
	}
	pane, err := s.agentPane(wk)
	if err != nil {
		http.Error(w, err.Error(), http.StatusNotFound)
		return
	}
	c, err := websocket.Accept(w, r, nil)
	if err != nil {
		return
	}
	defer c.CloseNow()
	c.SetReadLimit(1 << 20)
	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()

	var fitMu sync.Mutex
	fitted := false
	unfit := func() {
		fitMu.Lock()
		defer fitMu.Unlock()
		if !fitted {
			return
		}
		fitted = false
		// Back to following the most recent client, as the TUI expects.
		_, _ = s.Tmux.Run("set-option", "-w", "-t", "="+wk.Session+":", "window-size", "latest")
		_, _ = s.Tmux.Run("resize-window", "-A", "-t", "="+wk.Session+":")
	}
	defer unfit()

	go func() {
		defer cancel()
		for {
			var m screenMsg
			if err := wsjson.Read(ctx, c, &m); err != nil {
				return
			}
			switch m.T {
			case "input":
				_ = s.typeRaw(pane, m.Data)
			case "fit":
				if m.Cols < 20 || m.Rows < 5 {
					continue
				}
				// The window also holds the rail and the work pane, so it
				// is made wider than the agent pane by their width.
				geo, err := s.Tmux.Run("display-message", "-p", "-t", pane, "#{window_width} #{pane_width} #{window_height} #{pane_height}")
				if err != nil {
					continue
				}
				f := strings.Fields(geo)
				if len(f) != 4 {
					continue
				}
				ww, pw, wh, ph := atoi(f[0]), atoi(f[1]), atoi(f[2]), atoi(f[3])
				fitMu.Lock()
				fitted = true
				fitMu.Unlock()
				_, _ = s.Tmux.Run("resize-window", "-t", "="+wk.Session+":",
					"-x", strconv.Itoa(m.Cols+ww-pw), "-y", strconv.Itoa(m.Rows+wh-ph))
			case "unfit":
				unfit()
			}
		}
	}()

	var last string
	t := time.NewTicker(screenInterval)
	defer t.Stop()
	for {
		frame, err := s.capture(pane)
		if err != nil {
			_ = c.Close(websocket.StatusNormalClosure, "the agent's pane is gone")
			return
		}
		fitMu.Lock()
		frame.Fitted = fitted
		fitMu.Unlock()
		b, _ := json.Marshal(frame)
		if string(b) != last {
			last = string(b)
			if err := c.Write(ctx, websocket.MessageText, b); err != nil {
				return
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

func atoi(s string) int { n, _ := strconv.Atoi(s); return n }

// capture reads a pane's size, cursor and lines with their colours.
func (s *Server) capture(pane string) (Screen, error) {
	geo, err := s.Tmux.Run("display-message", "-p", "-t", pane, "#{pane_width} #{pane_height} #{cursor_x} #{cursor_y}")
	if err != nil {
		return Screen{}, err
	}
	f := strings.Fields(geo)
	if len(f) != 4 {
		return Screen{}, fmt.Errorf("unexpected pane geometry %q", geo)
	}
	text, err := s.Tmux.Run("capture-pane", "-p", "-e", "-t", pane)
	if err != nil {
		return Screen{}, err
	}
	lines := strings.Split(strings.TrimRight(text, "\n"), "\n")
	return Screen{T: "screen", Cols: atoi(f[0]), Rows: atoi(f[1]), CX: atoi(f[2]), CY: atoi(f[3]), Text: lines}, nil
}

// typeRaw sends what a browser terminal produced (letters, Enter, escape
// sequences for arrows) to a pane byte for byte.
func (s *Server) typeRaw(pane, data string) error {
	if data == "" {
		return nil
	}
	const chunk = 256
	b := []byte(data)
	for len(b) > 0 {
		n := min(chunk, len(b))
		args := []string{"send-keys", "-t", pane, "-H"}
		for _, c := range b[:n] {
			args = append(args, fmt.Sprintf("%02x", c))
		}
		if _, err := s.Tmux.Run(args...); err != nil {
			return err
		}
		b = b[n:]
	}
	return nil
}
