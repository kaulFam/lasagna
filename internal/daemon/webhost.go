package daemon

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"time"

	"github.com/vaibhavkaul/lasagna/internal/api"
	"github.com/vaibhavkaul/lasagna/internal/setup"
)

// Tailnet is this machine on Tailscale: its address, and its MagicDNS name
// when Tailscale knows one.
type Tailnet struct {
	IP   string
	Name string
}

// Host is what a link to this machine names: the MagicDNS name, else the IP.
func (t Tailnet) Host() string {
	if t.Name != "" {
		return t.Name
	}
	return t.IP
}

// tailscaleCLIs are where the tailscale command may be: on PATH, or inside
// the Mac app.
var tailscaleCLIs = []string{"tailscale", "/Applications/Tailscale.app/Contents/MacOS/Tailscale"}

// FindTailnet asks the tailscale command for this machine's address and
// name, and falls back to any local address in Tailscale's range
// (100.64.0.0/10). It only reads: it never changes Tailscale.
func FindTailnet() (Tailnet, error) {
	for _, bin := range tailscaleCLIs {
		path, err := exec.LookPath(bin)
		if err != nil {
			continue
		}
		out, err := runQuiet(path, "ip", "-4")
		if err != nil {
			continue
		}
		ip := strings.TrimSpace(strings.SplitN(out, "\n", 2)[0])
		if net.ParseIP(ip) == nil {
			continue
		}
		t := Tailnet{IP: ip}
		if st, err := runQuiet(path, "status", "--json"); err == nil {
			t.Name = magicDNSName(st)
		}
		return t, nil
	}
	if ip := tailnetInterfaceIP(); ip != "" {
		return Tailnet{IP: ip}, nil
	}
	return Tailnet{}, errors.New("no Tailscale address on this machine: is Tailscale running?")
}

func runQuiet(name string, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, name, args...).Output()
	return string(out), err
}

// magicDNSName reads Self.DNSName from `tailscale status --json`.
func magicDNSName(status string) string {
	var st struct {
		Self struct {
			DNSName string `json:"DNSName"`
		} `json:"Self"`
	}
	if json.Unmarshal([]byte(status), &st) != nil {
		return ""
	}
	return strings.TrimSuffix(st.Self.DNSName, ".")
}

var cgnat = &net.IPNet{IP: net.IPv4(100, 64, 0, 0), Mask: net.CIDRMask(10, 32)}

func tailnetInterfaceIP() string {
	addrs, err := net.InterfaceAddrs()
	if err != nil {
		return ""
	}
	for _, a := range addrs {
		if n, ok := a.(*net.IPNet); ok && n.IP.To4() != nil && cgnat.Contains(n.IP) {
			return n.IP.String()
		}
	}
	return ""
}

// webHost is the web UI's listener on the tailnet.
type webHost struct {
	enabled bool
	srv     *http.Server
	addr    string
	host    string
	err     string
	// retrying is set while a goroutine waits for Tailscale to come up.
	retrying bool
}

// webRetry is how often a daemon whose web UI is on, but has no Tailscale
// address yet (Tailscale starts after it at login), looks again.
var webRetry = 30 * time.Second

func (s *Server) tailnet() (Tailnet, error) {
	if s.Tailnet != nil {
		return s.Tailnet()
	}
	return FindTailnet()
}

// mainAddr is the daemon's own listener, for the local link and the
// default port.
func (s *Server) mainAddr() string {
	if s.Addr != "" {
		return s.Addr
	}
	return "127.0.0.1:7433"
}

func (s *Server) link(host string, port string) string {
	return "http://" + net.JoinHostPort(host, port) + "/?token=" + url.QueryEscape(s.Token)
}

// WebStatus is what GET /web says.
func (s *Server) WebStatus() api.WebStatus {
	s.wmu.Lock()
	defer s.wmu.Unlock()
	return s.webStatusLocked()
}

func (s *Server) webStatusLocked() api.WebStatus {
	h, p, err := net.SplitHostPort(s.mainAddr())
	if err != nil || h == "" || h == "0.0.0.0" || h == "::" {
		h = "127.0.0.1"
	}
	st := api.WebStatus{Enabled: s.web.enabled, URLLocal: s.link(h, p), Error: s.web.err}
	// The listener may be up for joined nodes only; the web UI is served on
	// it only when it is on.
	if s.web.srv != nil && s.web.enabled {
		st.Listening = s.web.addr
		_, port, _ := net.SplitHostPort(s.web.addr)
		st.URLTailnet = s.link(s.web.host, port)
	}
	return st
}

// SetWeb turns the web UI on the tailnet on or off, and keeps the choice in
// the config so a restarted daemon does the same. Turning it on fails when
// this machine has no Tailscale address.
func (s *Server) SetWeb(on bool) (api.WebStatus, error) {
	s.wmu.Lock()
	var err error
	if on {
		err = s.startWebLocked()
	} else if !s.nodesWant() {
		s.stopWebLocked()
	}
	if err == nil {
		s.web.enabled = on
		s.web.err = ""
		s.saveWebLocked()
	}
	st := s.webStatusLocked()
	s.wmu.Unlock()
	s.webChanged(st)
	return st, err
}

// RestoreWeb starts the tailnet listener when the config says the web UI
// was on, or when other machines have joined this one. Without a Tailscale
// address yet, it keeps looking until one appears or neither is wanted.
func (s *Server) RestoreWeb(ctx context.Context) {
	cfg, _ := setup.Load(s.StateDir)
	if !cfg.Web.Enabled && !s.nodesWant() {
		return
	}
	s.wmu.Lock()
	s.web.enabled = cfg.Web.Enabled
	if err := s.startWebLocked(); err != nil {
		s.web.err = err.Error()
		s.web.retrying = true
		go s.retryWeb(ctx)
	}
	st := s.webStatusLocked()
	s.wmu.Unlock()
	s.webChanged(st)
}

func (s *Server) retryWeb(ctx context.Context) {
	t := time.NewTicker(webRetry)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		s.wmu.Lock()
		if !(s.web.enabled || s.nodesWant()) || s.web.srv != nil {
			s.web.retrying = false
			s.wmu.Unlock()
			return
		}
		if err := s.startWebLocked(); err != nil {
			s.web.err = err.Error()
			s.wmu.Unlock()
			continue
		}
		s.web.err = ""
		s.web.retrying = false
		st := s.webStatusLocked()
		s.wmu.Unlock()
		s.webChanged(st)
		return
	}
}

// StopWeb closes the tailnet listener without changing the config, for a
// daemon that is shutting down.
func (s *Server) StopWeb() {
	s.wmu.Lock()
	defer s.wmu.Unlock()
	s.stopWebLocked()
}

func (s *Server) startWebLocked() error {
	if s.web.srv != nil {
		return nil
	}
	t, err := s.tailnet()
	if err != nil {
		return err
	}
	cfg, _ := setup.Load(s.StateDir)
	ports := []int{cfg.Web.Port}
	if cfg.Web.Port == 0 {
		// The daemon's own port, or the next free one after it.
		_, p, _ := net.SplitHostPort(s.mainAddr())
		base, _ := strconv.Atoi(p)
		ports = nil
		for i := 0; i < 10; i++ {
			ports = append(ports, base+i)
		}
	}
	var ln net.Listener
	for _, p := range ports {
		if ln, err = net.Listen("tcp", net.JoinHostPort(t.IP, strconv.Itoa(p))); err == nil {
			break
		}
	}
	if err != nil {
		return fmt.Errorf("serving on %s: %w", t.IP, err)
	}
	srv := &http.Server{Handler: s.tailnetHandler(), ReadHeaderTimeout: 10 * time.Second}
	go func() { _ = srv.Serve(ln) }()
	s.web.srv, s.web.addr, s.web.host = srv, ln.Addr().String(), t.Host()
	return nil
}

// tailnetHandler is what the tailnet listener serves: the joined nodes'
// routes always, and everything else only while the web UI is on.
func (s *Server) tailnetHandler() http.Handler {
	all := s.Handler()
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/nodes/join" || r.URL.Path == "/nodes/connect" {
			all.ServeHTTP(w, r)
			return
		}
		s.wmu.Lock()
		on := s.web.enabled
		s.wmu.Unlock()
		if !on {
			http.Error(w, "the web UI is off on this machine (`lasagna web on`)", http.StatusNotFound)
			return
		}
		all.ServeHTTP(w, r)
	})
}

func (s *Server) stopWebLocked() {
	if s.web.srv != nil {
		_ = s.web.srv.Close()
	}
	s.web.srv, s.web.addr, s.web.host = nil, "", ""
}

// saveWebLocked keeps web.enabled in the config. A node without a config
// (not set up, or a test) keeps it in memory only: writing one would make
// the installer think setup had run.
func (s *Server) saveWebLocked() {
	cfg, err := setup.Load(s.StateDir)
	if errors.Is(err, os.ErrNotExist) || err != nil {
		return
	}
	if cfg.Web.Enabled == s.web.enabled {
		return
	}
	cfg.Web.Enabled = s.web.enabled
	_ = setup.Save(s.StateDir, cfg)
}

// webChanged tells the rails, which show whether the web UI is on.
func (s *Server) webChanged(st api.WebStatus) {
	on := "off"
	if st.Listening != "" {
		on = "on"
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.broadcast(api.Event{Type: "web", Status: on})
}

func (s *Server) webStatusHandler(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, s.WebStatus())
}

func (s *Server) setWebHandler(w http.ResponseWriter, r *http.Request) {
	var req api.SetWeb
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	// A web UI that couldn't be turned on is still a status: its Error
	// says why.
	st, err := s.SetWeb(req.Enabled)
	if err != nil {
		st.Error = err.Error()
	}
	writeJSON(w, http.StatusOK, st)
}
