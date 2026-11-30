package daemon_test

import (
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/vaibhavkaul/lasagna/internal/client"
	"github.com/vaibhavkaul/lasagna/internal/daemon"
	"github.com/vaibhavkaul/lasagna/internal/setup"
)

// webServer is a daemon with only what the web routes need, on a set-up
// node (it has a config), whose tailnet is the loopback address.
func webServer(t *testing.T, dir string, tailnet func() (daemon.Tailnet, error)) (*daemon.Server, *client.Client) {
	t.Helper()
	srv := &daemon.Server{Token: "test-token", StateDir: dir, Tailnet: tailnet}
	hs := httptest.NewServer(srv.Handler())
	srv.Addr = strings.TrimPrefix(hs.URL, "http://")
	t.Cleanup(func() { srv.StopWeb(); hs.Close() })
	return srv, &client.Client{Base: hs.URL, Token: "test-token"}
}

func setUpNode(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	if err := setup.Save(dir, setup.Config{Workdir: dir}); err != nil {
		t.Fatal(err)
	}
	return dir
}

var loopback = func() (daemon.Tailnet, error) {
	return daemon.Tailnet{IP: "127.0.0.1", Name: "mac.tail1234.ts.net"}, nil
}

// The link `lasagna web` prints signs a browser in and leaves the address
// without the token.
func TestWebTokenLink(t *testing.T) {
	_, c := webServer(t, t.TempDir(), loopback)
	resp := req(t, c, "GET", "/?token=test-token&work=w-1", "", false, nil)
	if resp.StatusCode != http.StatusSeeOther || resp.Header.Get("Location") != "/?work=w-1" {
		t.Fatalf("token link: %d to %q", resp.StatusCode, resp.Header.Get("Location"))
	}
	cookie := sessionCookie(t, resp)
	if resp := req(t, c, "GET", "/web", "", false, cookie); resp.StatusCode != http.StatusOK {
		t.Fatalf("web status with the cookie: %d", resp.StatusCode)
	}
	if resp := req(t, c, "GET", "/login?token=test-token", "", false, nil); resp.StatusCode != http.StatusSeeOther || resp.Header.Get("Location") != "/" {
		t.Fatalf("token on /login: %d to %q", resp.StatusCode, resp.Header.Get("Location"))
	}
	resp = req(t, c, "GET", "/?token=wrong", "", false, nil)
	if resp.Header.Get("Location") != "/login?login=bad" || len(resp.Cookies()) != 0 {
		t.Fatalf("a wrong token: %d to %q, cookies %v", resp.StatusCode, resp.Header.Get("Location"), resp.Cookies())
	}
}

// Turning the web UI on serves it on the tailnet address, remembers that
// in the config for the next start, and turning it off stops it.
func TestWebOnTailnet(t *testing.T) {
	dir := setUpNode(t)
	srv, c := webServer(t, dir, loopback)
	st, err := c.SetWeb(true)
	if err != nil {
		t.Fatal(err)
	}
	if !st.Enabled || st.Listening == "" {
		t.Fatalf("on: %+v", st)
	}
	_, port, _ := net.SplitHostPort(st.Listening)
	if want := "http://mac.tail1234.ts.net:" + port + "/?token=test-token"; st.URLTailnet != want {
		t.Fatalf("tailnet link %q, want %q", st.URLTailnet, want)
	}
	if want := c.Base + "/?token=test-token"; st.URLLocal != want {
		t.Fatalf("local link %q, want %q", st.URLLocal, want)
	}
	// The daemon's own port is taken by its local listener, so the next
	// one is used.
	if st.Listening == srv.Addr {
		t.Fatalf("served on the daemon's own listener %s", st.Listening)
	}
	onTailnet := &client.Client{Base: "http://" + st.Listening, Token: "test-token"}
	if got, err := onTailnet.WebStatus(); err != nil || got.Listening != st.Listening {
		t.Fatalf("the API over the tailnet: %+v %v", got, err)
	}
	resp, err := http.Get("http://" + st.Listening + "/works")
	if err != nil {
		t.Fatal(err)
	}
	io.Copy(io.Discard, resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("the tailnet listener without a token: %d, want 401", resp.StatusCode)
	}
	if cfg, _ := setup.Load(dir); !cfg.Web.Enabled {
		t.Fatalf("config after on: %+v", cfg.Web)
	}

	// A restarted daemon serves it again.
	srv.StopWeb()
	again, c2 := webServer(t, dir, loopback)
	again.RestoreWeb(t.Context())
	if st, _ := c2.WebStatus(); st.Listening == "" {
		t.Fatalf("not restored: %+v", st)
	}

	st, err = c2.SetWeb(false)
	if err != nil || st.Enabled || st.Listening != "" || st.URLTailnet != "" {
		t.Fatalf("off: %+v %v", st, err)
	}
	if _, err := onTailnet.WebStatus(); err == nil {
		t.Fatal("the tailnet listener still answers after off")
	}
	if cfg, _ := setup.Load(dir); cfg.Web.Enabled {
		t.Fatalf("config after off: %+v", cfg.Web)
	}
}

// Without Tailscale, turning it on fails and says why; nothing changes.
func TestWebOnWithoutTailscale(t *testing.T) {
	dir := setUpNode(t)
	_, c := webServer(t, dir, func() (daemon.Tailnet, error) {
		return daemon.Tailnet{}, errors.New("no Tailscale address on this machine")
	})
	st, err := c.SetWeb(true)
	if err == nil || !strings.Contains(err.Error(), "no Tailscale") {
		t.Fatalf("err %v", err)
	}
	if st.Enabled || st.Listening != "" || st.URLLocal == "" {
		t.Fatalf("status: %+v", st)
	}
	if cfg, _ := setup.Load(dir); cfg.Web.Enabled {
		t.Fatal("a failed on was saved")
	}
}
