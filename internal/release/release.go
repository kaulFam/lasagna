// Package release finds Lasagna's latest release and downloads its binary
// for this machine, checked against the release's checksums.
package release

import (
	"bufio"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"
)

// Release is one published version.
type Release struct {
	Tag  string `json:"tag_name"`
	Body string `json:"body"`
	URL  string `json:"html_url"`
}

// APIURL is where the latest release is described: $LASAGNA_RELEASE_API,
// else GitHub's API.
func APIURL() string {
	if u := os.Getenv("LASAGNA_RELEASE_API"); u != "" {
		return u
	}
	return "https://api.github.com/repos/vaibhavkaul/lasagna/releases/latest"
}

// DownloadsURL is where release files are: $LASAGNA_RELEASES_URL (as
// install.sh reads it), else GitHub's release pages.
func DownloadsURL() string {
	if u := os.Getenv("LASAGNA_RELEASES_URL"); u != "" {
		return strings.TrimRight(u, "/")
	}
	return "https://github.com/vaibhavkaul/lasagna/releases"
}

var client = &http.Client{Timeout: 60 * time.Second}

// Latest describes the latest release.
func Latest() (Release, error) {
	req, err := http.NewRequest("GET", APIURL(), nil)
	if err != nil {
		return Release{}, err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	resp, err := client.Do(req)
	if err != nil {
		return Release{}, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return Release{}, fmt.Errorf("looking up the latest release: %s", resp.Status)
	}
	var r Release
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&r); err != nil {
		return Release{}, fmt.Errorf("reading the latest release: %w", err)
	}
	if r.Tag == "" {
		return Release{}, errors.New("the latest release has no tag")
	}
	return r, nil
}

// Parse reads a version like v1.2.3 (the v is optional). ok is false for
// anything else, such as "dev".
func Parse(v string) (parts [3]int, ok bool) {
	v = strings.TrimPrefix(strings.TrimSpace(v), "v")
	fields := strings.Split(v, ".")
	if len(fields) != 3 {
		return parts, false
	}
	for i, f := range fields {
		n, err := strconv.Atoi(f)
		if err != nil || n < 0 {
			return parts, false
		}
		parts[i] = n
	}
	return parts, true
}

// Newer reports whether version a is newer than b. ok is false when either
// isn't a version.
func Newer(a, b string) (newer, ok bool) {
	pa, oka := Parse(a)
	pb, okb := Parse(b)
	if !oka || !okb {
		return false, false
	}
	for i := range pa {
		if pa[i] != pb[i] {
			return pa[i] > pb[i], true
		}
	}
	return false, true
}

// Asset is the binary's file name for this machine.
func Asset() string { return "lasagna-" + runtime.GOOS + "-" + runtime.GOARCH }

// Download fetches tag's binary for this machine into a new file in dir,
// checks it against the release's checksums.txt and makes it executable.
// It returns the file's path; the caller moves it into place.
func Download(tag, dir string) (string, error) {
	base := DownloadsURL() + "/download/" + tag + "/"
	sums, err := fetch(base + "checksums.txt")
	if err != nil {
		return "", err
	}
	want, err := sumFor(sums, Asset())
	if err != nil {
		return "", err
	}
	bin, err := fetch(base + Asset())
	if err != nil {
		return "", err
	}
	got := sha256.Sum256(bin)
	if hex.EncodeToString(got[:]) != want {
		return "", fmt.Errorf("%s doesn't match the release's checksum; not installing it", Asset())
	}
	f, err := os.CreateTemp(dir, ".lasagna-update-*")
	if err != nil {
		return "", err
	}
	if _, err := f.Write(bin); err != nil {
		f.Close()
		os.Remove(f.Name())
		return "", err
	}
	if err := f.Close(); err != nil {
		os.Remove(f.Name())
		return "", err
	}
	if err := os.Chmod(f.Name(), 0o755); err != nil {
		os.Remove(f.Name())
		return "", err
	}
	return f.Name(), nil
}

// ErrNoAsset means a release has no file of that name.
var ErrNoAsset = errors.New("the release has no such file")

// Fetch downloads one of tag's files, checked against the release's
// checksums.txt. A file the checksums don't list is ErrNoAsset.
func Fetch(tag, name string) ([]byte, error) {
	base := DownloadsURL() + "/download/" + tag + "/"
	sums, err := fetch(base + "checksums.txt")
	if err != nil {
		return nil, err
	}
	want, err := sumFor(sums, name)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", name, ErrNoAsset)
	}
	data, err := fetch(base + name)
	if err != nil {
		return nil, err
	}
	got := sha256.Sum256(data)
	if hex.EncodeToString(got[:]) != want {
		return nil, fmt.Errorf("%s doesn't match the release's checksum; not installing it", name)
	}
	return data, nil
}

func fetch(url string) ([]byte, error) {
	resp, err := client.Get(url)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("downloading %s: %s", url, resp.Status)
	}
	return io.ReadAll(io.LimitReader(resp.Body, 256<<20))
}

// sumFor finds name's SHA-256 in a checksums.txt (`<hex>  <name>` lines).
func sumFor(sums []byte, name string) (string, error) {
	sc := bufio.NewScanner(strings.NewReader(string(sums)))
	for sc.Scan() {
		f := strings.Fields(sc.Text())
		if len(f) == 2 && strings.TrimPrefix(f[1], "*") == name {
			return strings.ToLower(f[0]), nil
		}
	}
	return "", fmt.Errorf("the release's checksums.txt has no %s", name)
}

// Executable is the running binary's real path, links resolved, so a
// replacement lands on the file and not on a link to it.
func Executable() (string, error) {
	exe, err := os.Executable()
	if err != nil {
		return "", err
	}
	return filepath.EvalSymlinks(exe)
}
