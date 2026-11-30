package browser

import (
	"errors"
	"reflect"
	"testing"
)

func stub(t *testing.T, os string, hasChrome bool) *[][]string {
	t.Helper()
	var ran [][]string
	oldOS, oldStart, oldPipe, oldChrome, oldLook := goos, start, pipe, chrome, lookPath
	t.Cleanup(func() { goos, start, pipe, chrome, lookPath = oldOS, oldStart, oldPipe, oldChrome, oldLook })
	goos = os
	chrome = func() bool { return hasChrome }
	start = func(name string, args ...string) error {
		ran = append(ran, append([]string{name}, args...))
		return nil
	}
	pipe = func(text, name string, args ...string) error {
		ran = append(ran, append([]string{text, name}, args...))
		return nil
	}
	lookPath = func(name string) (string, error) {
		if name == "xclip" {
			return "/usr/bin/xclip", nil
		}
		return "", errors.New("not found")
	}
	return &ran
}

func TestOpenPrefersChromeOnAMac(t *testing.T) {
	ran := stub(t, "darwin", true)
	if err := Open("http://mac:7433/?token=t"); err != nil {
		t.Fatal(err)
	}
	if want := [][]string{{"open", "-a", "Google Chrome", "http://mac:7433/?token=t"}}; !reflect.DeepEqual(*ran, want) {
		t.Fatalf("ran %q, want %q", *ran, want)
	}
	stub(t, "darwin", false)
	if got := OpenCommand("u"); !reflect.DeepEqual(got, []string{"open", "u"}) {
		t.Fatalf("without Chrome: %q", got)
	}
	stub(t, "linux", false)
	if got := OpenCommand("u"); !reflect.DeepEqual(got, []string{"xdg-open", "u"}) {
		t.Fatalf("on Linux: %q", got)
	}
}

func TestCopy(t *testing.T) {
	ran := stub(t, "darwin", false)
	_ = Copy("link")
	stubLinux := stub(t, "linux", false)
	_ = Copy("link")
	if want := [][]string{{"link", "pbcopy"}}; !reflect.DeepEqual(*ran, want) {
		t.Fatalf("mac copy ran %q", *ran)
	}
	if want := [][]string{{"link", "xclip", "-selection", "clipboard"}}; !reflect.DeepEqual(*stubLinux, want) {
		t.Fatalf("linux copy ran %q", *stubLinux)
	}
}
