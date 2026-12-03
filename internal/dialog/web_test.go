package dialog

import (
	"errors"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/vaibhavkaul/lasagna/internal/api"
)

type fakeWeb struct {
	st  api.WebStatus
	err error
}

func (f *fakeWeb) WebStatus() (api.WebStatus, error) { return f.st, nil }

func (f *fakeWeb) SetWeb(on bool) (api.WebStatus, error) {
	if on && f.err != nil {
		return f.st, f.err
	}
	f.st.Enabled = on
	f.st.Listening, f.st.URLNetwork = "", ""
	if on {
		f.st.Listening, f.st.URLNetwork = "[::]:7433", "http://192.168.1.20:7433/?token=t"
	}
	return f.st, nil
}

func key(m tea.Model, k string) tea.Model {
	m, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(k)})
	return m
}

// The popup starts and stops the web UI for other devices, and opens and
// copies the link it shows.
func TestWebPopup(t *testing.T) {
	f := &fakeWeb{st: api.WebStatus{URLLocal: "http://127.0.0.1:7433/?token=t"}}
	var opened, copied []string
	var m tea.Model = NewWebModel(f,
		func(u string) error { opened = append(opened, u); return nil },
		func(u string) error { copied = append(copied, u); return nil })
	m, _ = m.Update(tea.WindowSizeMsg{Width: 84, Height: 20})
	if v := m.View(); !strings.Contains(v, "○ off") || !strings.Contains(v, "s start for other devices") {
		t.Fatalf("off:\n%s", v)
	}
	m = key(m, "s")
	v := m.View()
	if !strings.Contains(v, "● on at 192.168.1.20:7433") || !strings.Contains(v, "Make sure they can reach this machine") || !strings.Contains(v, "s stop") {
		t.Fatalf("on:\n%s", v)
	}
	m = key(key(m, "o"), "c")
	if len(opened) != 1 || opened[0] != "http://192.168.1.20:7433/?token=t" || len(copied) != 1 || copied[0] != opened[0] {
		t.Fatalf("opened %q, copied %q", opened, copied)
	}
	m = key(m, "s")
	if v := m.View(); !strings.Contains(v, "○ off") {
		t.Fatalf("stopped:\n%s", v)
	}
	m = key(m, "o")
	if opened[1] != "http://127.0.0.1:7433/?token=t" {
		t.Fatalf("off opens the local link, opened %q", opened)
	}

	f.err = errors.New("serving the web UI: address already in use")
	m = key(m, "s")
	if v := m.View(); !strings.Contains(v, "already in use") || !strings.Contains(v, "○ off") {
		t.Fatalf("failed start:\n%s", v)
	}
	if _, cmd := m.Update(tea.KeyMsg{Type: tea.KeyEsc}); cmd == nil {
		t.Fatal("esc should close")
	}
}
