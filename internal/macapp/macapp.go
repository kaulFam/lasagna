// Package macapp installs the Mac app, Lasagna.app, from a release. The app
// is optional: callers warn when it fails and carry on.
package macapp

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/vaibhavkaul/lasagna/internal/release"
)

// Asset is the app's file in a release.
const Asset = "Lasagna.app.zip"

// Name is the app's folder, and Staged where an update waits beside a
// running app until it next starts (the app swaps it in itself).
const (
	Name   = "Lasagna.app"
	Staged = ".Lasagna-next.app"
)

// Dir is where the app goes: ~/Applications.
func Dir() string {
	home, _ := os.UserHomeDir()
	return filepath.Join(home, "Applications")
}

// Skipped reports whether the app is left alone: not on a Mac, or
// LASAGNA_NO_APP set.
func Skipped() bool { return runtime.GOOS != "darwin" || os.Getenv("LASAGNA_NO_APP") != "" }

// Missing reports whether the app should be here and isn't.
func Missing() bool {
	if Skipped() {
		return false
	}
	_, err := os.Stat(filepath.Join(Dir(), Name))
	return err != nil
}

// Running reports whether the app at path is running. Tests replace it.
var Running = func(path string) bool {
	return exec.Command("pgrep", "-f", filepath.Join(path, "Contents", "MacOS", "Lasagna")).Run() == nil
}

// Result is what Install did.
type Result int

const (
	Installed Result = iota // the app is in place
	Waiting                 // the app runs: the new one waits beside it
)

// Install downloads tag's app, checks it, and puts it in dir: replacing the
// app there, or, while that app runs, beside it as .Lasagna-next.app. A
// release without the app is release.ErrNoAsset.
func Install(tag, dir string) (Result, error) {
	data, err := release.Fetch(tag, Asset)
	if err != nil {
		return 0, err
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return 0, err
	}
	tmp, err := os.MkdirTemp(dir, ".lasagna-app-")
	if err != nil {
		return 0, err
	}
	defer os.RemoveAll(tmp)
	zip := filepath.Join(tmp, Asset)
	if err := os.WriteFile(zip, data, 0o644); err != nil {
		return 0, err
	}
	if err := unzip(zip, tmp); err != nil {
		return 0, err
	}
	got := filepath.Join(tmp, Name)
	if _, err := os.Stat(filepath.Join(got, "Contents", "Info.plist")); err != nil {
		return 0, fmt.Errorf("%s holds no %s", Asset, Name)
	}
	return Place(got, dir)
}

// Place moves a checked app (in a folder on dir's volume) into dir:
// replacing the app there in two renames, putting the old one back if the
// second fails, or, while that app runs, beside it as .Lasagna-next.app.
func Place(got, dir string) (Result, error) {
	app := filepath.Join(dir, Name)
	if Running(app) {
		next := filepath.Join(dir, Staged)
		_ = os.RemoveAll(next)
		return Waiting, os.Rename(got, next)
	}
	old, err := os.MkdirTemp(dir, ".lasagna-old-")
	if err != nil {
		return 0, err
	}
	defer os.RemoveAll(old)
	if err := os.Rename(app, filepath.Join(old, Name)); err != nil && !errors.Is(err, os.ErrNotExist) {
		return 0, err
	}
	if err := os.Rename(got, app); err != nil {
		_ = os.Rename(filepath.Join(old, Name), app)
		return 0, err
	}
	_ = os.RemoveAll(filepath.Join(dir, Staged))
	return Installed, nil
}

// Copy copies an app bundle, keeping its links, modes and signature: with
// ditto on a Mac, cp -R elsewhere.
func Copy(src, dst string) error {
	cmd := exec.Command("cp", "-R", src, dst)
	if p, err := exec.LookPath("ditto"); err == nil {
		cmd = exec.Command(p, src, dst)
	}
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("copying %s: %v: %s", filepath.Base(src), err, strings.TrimSpace(string(out)))
	}
	return nil
}

// Unzip unpacks Lasagna.app.zip into dir.
func Unzip(zip, dir string) error { return unzip(zip, dir) }

// unzip unpacks a zip made by ditto: with ditto on a Mac, unzip elsewhere.
func unzip(zip, dir string) error {
	cmd := exec.Command("unzip", "-q", zip, "-d", dir)
	if p, err := exec.LookPath("ditto"); err == nil {
		cmd = exec.Command(p, "-x", "-k", zip, dir)
	}
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("unpacking %s: %v: %s", filepath.Base(zip), err, strings.TrimSpace(string(out)))
	}
	return nil
}

// Update installs tag's app as `lasagna update` does, and says what
// happened. Any failure is a warning: the CLI update stands.
func Update(tag string) string {
	if Skipped() {
		return ""
	}
	switch r, err := Install(tag, Dir()); {
	case errors.Is(err, release.ErrNoAsset):
		return ""
	case err != nil:
		return "lasagna: warning: the Mac app wasn't updated: " + err.Error()
	case r == Waiting:
		return "Lasagna.app " + tag + " is ready: quit Lasagna.app to finish updating."
	default:
		return "Installed Lasagna.app " + tag + " to " + filepath.Join(Dir(), Name) + "."
	}
}

// Open opens the app, swapping in an update that waits beside it first.
func Open() error {
	if runtime.GOOS != "darwin" {
		return errors.New("the Mac app runs on macOS only")
	}
	app := filepath.Join(Dir(), Name)
	next := filepath.Join(Dir(), Staged)
	if _, err := os.Stat(filepath.Join(next, "Contents", "Info.plist")); err == nil && !Running(app) {
		old := app + ".old"
		_ = os.RemoveAll(old)
		if err := os.Rename(app, old); err == nil || errors.Is(err, os.ErrNotExist) {
			if os.Rename(next, app) == nil {
				_ = os.RemoveAll(old)
			} else {
				_ = os.Rename(old, app)
			}
		}
	}
	if _, err := os.Stat(app); err != nil {
		return fmt.Errorf("%s isn't installed: run `lasagna update`", app)
	}
	return exec.Command("open", "-a", app).Run()
}
