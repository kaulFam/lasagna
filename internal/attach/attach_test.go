package attach_test

import (
	"bytes"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"testing"

	"github.com/vaibhavkaul/lasagna/internal/attach"
)

func pngBytes(t *testing.T) []byte {
	t.Helper()
	var b bytes.Buffer
	if err := png.Encode(&b, image.NewRGBA(image.Rect(0, 0, 2, 2))); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

// A file dragged onto the terminal arrives as its path, escaped or quoted.
func TestPaths(t *testing.T) {
	dir := t.TempDir()
	spaced := filepath.Join(dir, "My Shot.png")
	plain := filepath.Join(dir, "plain.JPG")
	for _, p := range []string{spaced, plain} {
		if err := os.WriteFile(p, pngBytes(t), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	notImage := filepath.Join(dir, "notes.txt")
	_ = os.WriteFile(notImage, []byte("x"), 0o644)

	escaped := filepath.Join(dir, `My\ Shot.png`)
	cases := []struct {
		text  string
		files []string
		rest  string
	}{
		{escaped, []string{spaced}, ""},
		{spaced + "\n", []string{spaced}, ""},
		{"'" + spaced + "'", []string{spaced}, ""},
		{`"` + spaced + `"`, []string{spaced}, ""},
		{"file://" + plain, []string{plain}, ""},
		{"fix this " + plain + " please", []string{plain}, "fix this please"},
		{notImage, nil, notImage},
		{"/no/such/file.png", nil, "/no/such/file.png"},
		{"just a summary", nil, "just a summary"},
	}
	for _, c := range cases {
		files, rest := attach.Paths(c.text)
		if len(files) != len(c.files) || rest != c.rest {
			t.Errorf("Paths(%q) = %q, %q; want %q, %q", c.text, files, rest, c.files, c.rest)
			continue
		}
		for i := range files {
			if files[i] != c.files[i] {
				t.Errorf("Paths(%q) file %d = %q, want %q", c.text, i, files[i], c.files[i])
			}
		}
	}
}

func TestCheckAndFileName(t *testing.T) {
	img := pngBytes(t)
	if err := attach.Check(img); err != nil {
		t.Fatalf("a PNG was refused: %v", err)
	}
	if attach.Check([]byte("hello")) == nil {
		t.Fatal("text was accepted as an image")
	}
	if attach.Check(append(img, make([]byte, attach.MaxSize)...)) == nil {
		t.Fatal("an image over the size limit was accepted")
	}
	if got := attach.FileName(3, "My Shot!.jpeg", img); got != "3-My-Shot.png" {
		t.Fatalf("FileName = %q, want the bytes' extension and a safe name", got)
	}
	if got := attach.FileName(1, "", img); got != "1-screenshot.png" {
		t.Fatalf("FileName with no name = %q", got)
	}
}
