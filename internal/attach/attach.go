// Package attach is screenshots and other images added to a work: reading
// an image off the clipboard, spotting an image file's path in pasted text
// (a file dragged onto the terminal arrives as its path), and checking an
// upload really is an image.
package attach

import (
	"errors"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
)

// MaxSize is the largest image a work takes.
const MaxSize = 20 << 20

// ErrNoImage means the clipboard holds no image.
var ErrNoImage = errors.New("no image on the clipboard")

// Clipboard reads what the user copied.
type Clipboard interface {
	// Image returns the clipboard's image as PNG, or ErrNoImage.
	Image() ([]byte, error)
	// Text returns the clipboard's text.
	Text() (string, error)
}

// System is the clipboard of the machine the UI runs on.
func System() Clipboard {
	if runtime.GOOS == "darwin" {
		return macClipboard{}
	}
	return linuxClipboard{}
}

type macClipboard struct{}

// Image asks AppleScript for the clipboard as PNG and has it write the bytes
// to a temp file: osascript can't print binary data.
func (macClipboard) Image() ([]byte, error) {
	f, err := os.CreateTemp("", "lasagna-clip-*.png")
	if err != nil {
		return nil, err
	}
	path := f.Name()
	f.Close()
	defer os.Remove(path)
	script := `set f to open for access (POSIX file "` + path + `") with write permission
try
	write (the clipboard as «class PNGf») to f
	close access f
on error
	close access f
	error "no image"
end try`
	if err := exec.Command("osascript", "-e", script).Run(); err != nil {
		return nil, ErrNoImage
	}
	b, err := os.ReadFile(path)
	if err != nil || len(b) == 0 {
		return nil, ErrNoImage
	}
	return b, nil
}

func (macClipboard) Text() (string, error) {
	out, err := exec.Command("pbpaste").Output()
	return string(out), err
}

type linuxClipboard struct{}

func (linuxClipboard) Image() ([]byte, error) {
	for _, c := range [][]string{
		{"wl-paste", "--no-newline", "--type", "image/png"},
		{"xclip", "-selection", "clipboard", "-t", "image/png", "-o"},
	} {
		if _, err := exec.LookPath(c[0]); err != nil {
			continue
		}
		out, err := exec.Command(c[0], c[1:]...).Output()
		if err == nil && len(out) > 0 {
			if _, ok := Sniff(out); ok {
				return out, nil
			}
		}
		return nil, ErrNoImage
	}
	return nil, ErrNoImage
}

func (linuxClipboard) Text() (string, error) {
	for _, c := range [][]string{
		{"wl-paste", "--no-newline"},
		{"xclip", "-selection", "clipboard", "-o"},
	} {
		if _, err := exec.LookPath(c[0]); err == nil {
			out, err := exec.Command(c[0], c[1:]...).Output()
			return string(out), err
		}
	}
	return "", errors.New("no clipboard tool (wl-paste or xclip)")
}

// Sniff returns the file extension for an image's bytes, and false when they
// are not a PNG, JPEG, GIF or WebP.
func Sniff(data []byte) (string, bool) {
	switch http.DetectContentType(data) {
	case "image/png":
		return ".png", true
	case "image/jpeg":
		return ".jpg", true
	case "image/gif":
		return ".gif", true
	case "image/webp":
		return ".webp", true
	}
	return "", false
}

// Check returns an error when data can't be attached: too big, or not an
// image of a kind Lasagna takes.
func Check(data []byte) error {
	if len(data) == 0 {
		return errors.New("the image is empty")
	}
	if len(data) > MaxSize {
		return errors.New("the image is over 20 MB")
	}
	if _, ok := Sniff(data); !ok {
		return errors.New("only PNG, JPEG, GIF and WebP images can be attached")
	}
	return nil
}

var imageExt = map[string]bool{".png": true, ".jpg": true, ".jpeg": true, ".gif": true, ".webp": true}

// words splits text the way a shell would read a dragged path: spaces end a
// word unless escaped with a backslash or inside quotes.
func words(text string) []string {
	var out []string
	var cur strings.Builder
	var quote rune
	inWord := false
	runes := []rune(text)
	for i := 0; i < len(runes); i++ {
		r := runes[i]
		switch {
		case quote != 0:
			if r == quote {
				quote = 0
			} else {
				cur.WriteRune(r)
			}
		case r == '\\' && i+1 < len(runes):
			i++
			cur.WriteRune(runes[i])
			inWord = true
		case r == '\'' || r == '"':
			quote = r
			inWord = true
		case r == ' ' || r == '\t' || r == '\n' || r == '\r':
			if inWord {
				out = append(out, cur.String())
				cur.Reset()
				inWord = false
			}
		default:
			cur.WriteRune(r)
			inWord = true
		}
	}
	if inWord {
		out = append(out, cur.String())
	}
	return out
}

// imagePath returns the file a word names when it is an image that exists.
func imagePath(word string) (string, bool) {
	if strings.HasPrefix(word, "file://") {
		word = strings.TrimPrefix(word, "file://")
	}
	if strings.HasPrefix(word, "~/") {
		if home, err := os.UserHomeDir(); err == nil {
			word = filepath.Join(home, word[2:])
		}
	}
	if !filepath.IsAbs(word) || !imageExt[strings.ToLower(filepath.Ext(word))] {
		return "", false
	}
	if fi, err := os.Stat(word); err != nil || fi.IsDir() {
		return "", false
	}
	return word, true
}

// shellWord matches one shell word: quoted, or runs of escaped or plain
// characters.
var shellWord = regexp.MustCompile(`'[^']*'|"[^"]*"|(?:\\.|[^\s'"])+`)

// Paths takes the image files named in pasted text out of it. It returns
// the files and the text left once they're gone, so dragging a screenshot
// onto the prompt attaches it instead of typing its path.
func Paths(text string) (files []string, rest string) {
	// The whole text first: a path copied from Finder has spaces in it
	// that nothing escapes.
	if p, ok := imagePath(strings.TrimSpace(text)); ok {
		return []string{p}, ""
	}
	locs := shellWord.FindAllStringIndex(text, -1)
	var keep strings.Builder
	last := 0
	for _, loc := range locs {
		w := words(text[loc[0]:loc[1]])
		if len(w) == 1 {
			if p, ok := imagePath(w[0]); ok {
				files = append(files, p)
				keep.WriteString(text[last:loc[0]])
				last = loc[1]
				continue
			}
		}
	}
	keep.WriteString(text[last:])
	if len(files) == 0 {
		return nil, text
	}
	return files, strings.Join(strings.Fields(keep.String()), " ")
}

var unsafeName = regexp.MustCompile(`[^A-Za-z0-9._-]+`)

// FileName is a safe file name for an attachment: n, then the name the user
// gave it, with the extension its bytes call for.
func FileName(n int, name string, data []byte) string {
	ext, _ := Sniff(data)
	base := strings.TrimSuffix(filepath.Base(name), filepath.Ext(name))
	base = strings.Trim(unsafeName.ReplaceAllString(base, "-"), "-.")
	if base == "" {
		base = "screenshot"
	}
	if len(base) > 40 {
		base = base[:40]
	}
	return itoa(n) + "-" + base + ext
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var b []byte
	for n > 0 {
		b = append([]byte{byte('0' + n%10)}, b...)
		n /= 10
	}
	return string(b)
}
