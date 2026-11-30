package dialog_test

import (
	"bytes"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"

	"github.com/vaibhavkaul/lasagna/internal/api"
	"github.com/vaibhavkaul/lasagna/internal/attach"
	"github.com/vaibhavkaul/lasagna/internal/dialog"
)

type fakeClip struct {
	image []byte
	text  string
}

func (f fakeClip) Image() ([]byte, error) {
	if f.image == nil {
		return nil, attach.ErrNoImage
	}
	return f.image, nil
}
func (f fakeClip) Text() (string, error) { return f.text, nil }

func pngBytes(t *testing.T) []byte {
	t.Helper()
	var b bytes.Buffer
	if err := png.Encode(&b, image.NewRGBA(image.Rect(0, 0, 2, 2))); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func typeText(f *dialog.Form, s string) {
	f.Key(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(s)})
}

// Ctrl+V attaches the clipboard's image; with no image it pastes the text.
// Backspace on an empty field takes the last image back off.
func TestPasteImageOrText(t *testing.T) {
	f := dialog.NewWorkForm("")
	f.Clip = fakeClip{image: pngBytes(t)}
	f.Key(tea.KeyMsg{Type: tea.KeyCtrlV})
	f.Key(tea.KeyMsg{Type: tea.KeyCtrlV})
	if len(f.Images) != 2 || f.Images[1].Name != "screenshot-2.png" {
		t.Fatalf("images = %d (%v), want 2 screenshots", len(f.Images), f.Images)
	}
	f.Key(tea.KeyMsg{Type: tea.KeyBackspace})
	if len(f.Images) != 1 {
		t.Fatalf("backspace on an empty field left %d images, want 1", len(f.Images))
	}

	f.Clip = fakeClip{text: "B2B-3720 login\n"}
	f.Key(tea.KeyMsg{Type: tea.KeyCtrlV})
	if f.Value(0) != "B2B-3720 login" || len(f.Images) != 1 {
		t.Fatalf("text paste gave %q and %d images", f.Value(0), len(f.Images))
	}
}

// A dropped file (a bracketed paste of its path) and a typed path both
// become images, not summary text.
func TestDroppedAndTypedPaths(t *testing.T) {
	dir := t.TempDir()
	shot := filepath.Join(dir, "My Shot.png")
	if err := os.WriteFile(shot, pngBytes(t), 0o644); err != nil {
		t.Fatal(err)
	}
	f := dialog.NewWorkForm("")
	typeText(&f, "Login is cut off ")
	f.Key(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(filepath.Join(dir, `My\ Shot.png`)), Paste: true})
	if len(f.Images) != 1 || f.Images[0].Name != "My Shot.png" || f.Value(0) != "Login is cut off" {
		t.Fatalf("drop gave %d images, summary %q", len(f.Images), f.Value(0))
	}

	g := dialog.AttachForm("x")
	typeText(&g, shot)
	if submit, _ := g.Key(tea.KeyMsg{Type: tea.KeyEnter}); !submit || len(g.Images) != 1 || g.Value(0) != "" {
		t.Fatalf("typed path: submit=%v images=%d field=%q", submit, len(g.Images), g.Value(0))
	}
}

type fakeCreator struct{ calls []string }

func (c *fakeCreator) Create(r api.CreateWork) (api.Work, error) {
	if r.Hold {
		c.calls = append(c.calls, "create held")
	} else {
		c.calls = append(c.calls, "create")
	}
	return api.Work{ID: "w-1"}, nil
}
func (c *fakeCreator) AttachImage(id, name string, _ []byte) (api.Attachment, error) {
	c.calls = append(c.calls, "attach "+name)
	return api.Attachment{}, nil
}
func (c *fakeCreator) Start(string) (api.Work, error) {
	c.calls = append(c.calls, "start")
	return api.Work{ID: "w-1"}, nil
}

// With images, the agent starts only after they're uploaded.
func TestCreateWithImagesOrder(t *testing.T) {
	c := &fakeCreator{}
	if _, err := dialog.CreateWithImages(c, api.CreateWork{Summary: "s"}, []dialog.Image{{Name: "a.png"}, {Name: "b.png"}}); err != nil {
		t.Fatal(err)
	}
	want := "create held,attach a.png,attach b.png,start"
	if got := join(c.calls); got != want {
		t.Fatalf("calls = %s, want %s", got, want)
	}
	c = &fakeCreator{}
	_, _ = dialog.CreateWithImages(c, api.CreateWork{Summary: "s"}, nil)
	if got := join(c.calls); got != "create" {
		t.Fatalf("without images calls = %s, want create", got)
	}
}

func join(s []string) string {
	out := ""
	for i, x := range s {
		if i > 0 {
			out += ","
		}
		out += x
	}
	return out
}

// A summary longer than the popup wraps inside the box: no line is wider
// than the popup, and every word is still there.
func TestLongSummaryWraps(t *testing.T) {
	f := dialog.NewWorkForm("")
	f.Width = 60
	summary := "what are the PRs i have open in terraform, lets see which ones are approved and which still need a review from the platform team"
	for _, r := range summary {
		f.Key(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{r}})
	}
	view := f.View()
	for _, line := range strings.Split(view, "\n") {
		if w := lipgloss.Width(line); w > 60 {
			t.Fatalf("line is %d cells wide, popup is 60:\n%s", w, line)
		}
	}
	plain := ansi.Strip(view)
	for _, word := range strings.Fields(summary) {
		if !strings.Contains(plain, word) {
			t.Fatalf("%q missing from the wrapped view:\n%s", word, plain)
		}
	}
}

// The new-work form asks which machine runs it only when others have
// joined; this one is picked unless changed, and an offline one is skipped.
func TestRunOnChoice(t *testing.T) {
	f := dialog.NewWorkForm("")
	if strings.Contains(ansi.Strip(f.WithRunOn(nil).View()), "run on") {
		t.Fatal("run on shown with no joined machines")
	}
	f = f.WithRunOn([]api.Node{{Name: "away"}, {Name: "mini", Connected: true, Logins: []string{api.ClaudeLoggedOut}}})
	if v := ansi.Strip(f.View()); !strings.Contains(v, "run on:") || !strings.Contains(v, "away (offline)") || f.RunOn() != "" {
		t.Fatalf("default: %q\n%s", f.RunOn(), v)
	}
	key := func(k tea.KeyMsg) { f.Key(k) }
	key(tea.KeyMsg{Type: tea.KeyTab})
	key(tea.KeyMsg{Type: tea.KeyTab})
	key(tea.KeyMsg{Type: tea.KeyRight})
	if f.RunOn() != "mini" {
		t.Fatalf("after right: %q", f.RunOn())
	}
	if v := ansi.Strip(f.View()); !strings.Contains(v, "Claude is logged out on mini: type /login in its agent pane") {
		t.Fatalf("no note that mini's Claude is logged out:\n%s", v)
	}
	key(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("x")})
	key(tea.KeyMsg{Type: tea.KeyLeft})
	if f.RunOn() != "" || f.Value(0) != "" {
		t.Fatalf("after left: %q, summary %q", f.RunOn(), f.Value(0))
	}
}

// Once a work is made, a failure opening it closes the popup with the
// message shown outside it: Enter again would make a second work.
func TestPopupClosesWhenMadeButNotOpened(t *testing.T) {
	made := 0
	var shown string
	f := dialog.NewWorkForm("")
	f.Key(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("a work")})
	m := dialog.Popup(f, func(dialog.Form) error {
		made++
		return dialog.DoneError{Msg: "Made mini:w-1, but couldn't open it here"}
	}, func(s string) { shown = s })
	_, cmd := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if cmd == nil {
		t.Fatal("the popup stayed open")
	}
	if _, quit := cmd().(tea.QuitMsg); !quit || made != 1 || !strings.Contains(shown, "mini:w-1") {
		t.Fatalf("quit %v, made %d, shown %q", quit, made, shown)
	}
}
