// Package browser opens links in a browser and copies text to the
// clipboard, for the commands and popups that hand the user a link.
package browser

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
)

// Swapped in tests, so no test starts a real browser.
var (
	goos = runtime.GOOS
	// start runs a command without waiting for it.
	start = func(name string, args ...string) error { return exec.Command(name, args...).Start() }
	// pipe runs a command with text on its stdin.
	pipe = func(text, name string, args ...string) error {
		cmd := exec.Command(name, args...)
		cmd.Stdin = strings.NewReader(text)
		return cmd.Run()
	}
	lookPath = exec.LookPath
	// chrome reports whether Google Chrome is installed (on a Mac).
	chrome = func() bool {
		home, _ := os.UserHomeDir()
		for _, dir := range []string{"/Applications", filepath.Join(home, "Applications")} {
			if _, err := os.Stat(filepath.Join(dir, "Google Chrome.app")); err == nil {
				return true
			}
		}
		return false
	}
)

// OpenCommand is the command that opens url: Google Chrome on a Mac that
// has it, else the default browser.
func OpenCommand(url string) []string {
	if goos == "darwin" {
		if chrome() {
			return []string{"open", "-a", "Google Chrome", url}
		}
		return []string{"open", url}
	}
	return []string{"xdg-open", url}
}

// Open opens url in a browser.
func Open(url string) error {
	argv := OpenCommand(url)
	return start(argv[0], argv[1:]...)
}

// CopyCommand is the command that puts its stdin on the clipboard, or nil
// when there is none.
func CopyCommand() []string {
	if goos == "darwin" {
		return []string{"pbcopy"}
	}
	for _, c := range [][]string{{"wl-copy"}, {"xclip", "-selection", "clipboard"}, {"xsel", "--clipboard", "--input"}} {
		if _, err := lookPath(c[0]); err == nil {
			return c
		}
	}
	return nil
}

// Copy puts text on the clipboard.
func Copy(text string) error {
	argv := CopyCommand()
	if argv == nil {
		return errNoClipboard
	}
	return pipe(text, argv[0], argv[1:]...)
}

type noClipboard struct{}

func (noClipboard) Error() string { return "no clipboard command (pbcopy, wl-copy, xclip or xsel)" }

var errNoClipboard error = noClipboard{}
