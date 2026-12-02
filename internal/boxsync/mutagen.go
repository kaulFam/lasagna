package boxsync

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

// Ignores are never synced: what builds make (they stay on the box, which
// is what makes it fast) and secrets (.env files never leave the Mac).
var Ignores = []string{
	"node_modules", "build", "dist", "target", ".gradle", ".next", ".turbo",
	".venv", "__pycache__", ".pytest_cache", ".mypy_cache", ".parcel-cache",
	".env", ".env.*", "*.env",
}

// Labels mark Lasagna's sessions, so it lists and changes only its own.
const (
	LabelOwner = "lasagna"
	LabelWork  = "lasagna-work"
	LabelBox   = "lasagna-box"
)

// Mutagen runs the mutagen CLI against Lasagna's own daemon: every call
// sets MUTAGEN_DATA_DIRECTORY to DataDir, so the person's other Mutagen
// sessions (their own, Otto's) are never listed, paused or touched, and
// MUTAGEN_SSH_PATH to SSHPath, so its ssh and scp are Lasagna's wrappers.
type Mutagen struct {
	// Bin is the mutagen program; empty finds it on PATH.
	Bin     string
	DataDir string
	SSHPath string
	// Run runs it; tests replace it. env is the complete environment.
	Run func(ctx context.Context, env []string, bin string, args ...string) ([]byte, error)
}

// Env is the environment every mutagen call gets: the caller's, with
// Lasagna's data directory and ssh path forced over anything already set.
func (m Mutagen) Env() []string {
	var env []string
	for _, kv := range os.Environ() {
		if strings.HasPrefix(kv, "MUTAGEN_DATA_DIRECTORY=") || strings.HasPrefix(kv, "MUTAGEN_SSH_PATH=") {
			continue
		}
		env = append(env, kv)
	}
	env = append(env, "MUTAGEN_DATA_DIRECTORY="+m.DataDir)
	if m.SSHPath != "" {
		env = append(env, "MUTAGEN_SSH_PATH="+m.SSHPath)
	}
	return env
}

func (m Mutagen) call(ctx context.Context, args ...string) ([]byte, error) {
	if m.DataDir == "" {
		return nil, fmt.Errorf("mutagen: no data directory set; Lasagna never uses the default one")
	}
	if err := os.MkdirAll(m.DataDir, 0o700); err != nil {
		return nil, err
	}
	bin := m.Bin
	if bin == "" {
		bin = "mutagen"
	}
	run := m.Run
	if run == nil {
		run = func(ctx context.Context, env []string, bin string, args ...string) ([]byte, error) {
			c := exec.CommandContext(ctx, bin, args...)
			c.Env = env
			var out bytes.Buffer
			c.Stdout, c.Stderr = &out, &out
			err := c.Run()
			if err != nil {
				return out.Bytes(), fmt.Errorf("mutagen %s: %w: %s", strings.Join(args, " "), err, strings.TrimSpace(out.String()))
			}
			return out.Bytes(), nil
		}
	}
	return run(ctx, m.Env(), bin, args...)
}

// SessionName is a work's sync session for one repo: lasagna-<work>-<repo>,
// in the letters, digits and hyphens Mutagen allows.
func SessionName(workID, repo string) string {
	return "lasagna-" + clean(workID) + "-" + clean(repo)
}

// ForwardName is a box's forwarding session for one remote port.
func ForwardName(boxID string, port int) string {
	return fmt.Sprintf("lasagna-fwd-%s-%d", clean(boxID), port)
}

var notName = regexp.MustCompile(`[^a-z0-9-]+`)

func clean(s string) string {
	s = notName.ReplaceAllString(strings.ToLower(s), "-")
	return strings.Trim(s, "-")
}

// Sync is one repo worktree of a work and where it lives on the box.
type Sync struct {
	Work, Repo, BoxID string
	// Local is the worktree on this Mac; Host is the box's ssh alias and
	// Remote the path there.
	Local, Host, Remote string
}

// CreateArgs are the flags for a work's sync session: two-way with this
// Mac winning conflicts (alpha is the Mac), the ignores, no VCS metadata
// (git stays on the Mac), and Lasagna's labels.
func CreateArgs(s Sync) []string {
	args := []string{"sync", "create",
		"--name", SessionName(s.Work, s.Repo),
		"--mode", "two-way-resolved",
		"--ignore-vcs",
		"--label", LabelOwner + "=1",
		"--label", LabelWork + "=" + clean(s.Work),
		"--label", LabelBox + "=" + clean(s.BoxID),
	}
	for _, ig := range Ignores {
		args = append(args, "--ignore", ig)
	}
	return append(args, s.Local, s.Host+":"+s.Remote)
}

// Ensure makes the session if Lasagna's daemon doesn't have it yet, and
// resumes it if it was paused.
func (m Mutagen) Ensure(ctx context.Context, s Sync) error {
	name := SessionName(s.Work, s.Repo)
	if _, err := m.call(ctx, "sync", "list", name); err != nil {
		_, err := m.call(ctx, CreateArgs(s)...)
		return err
	}
	_, err := m.call(ctx, "sync", "resume", name)
	return err
}

// Flush waits for a work's sessions to settle: every change made on either
// side is across.
func (m Mutagen) Flush(ctx context.Context, work string) error {
	_, err := m.call(ctx, "sync", "flush", "--label-selector", LabelWork+"="+clean(work))
	return err
}

// Pause pauses a work's sessions (the work stopped using the box, or the
// box stopped).
func (m Mutagen) Pause(ctx context.Context, work string) error {
	_, err := m.call(ctx, "sync", "pause", "--label-selector", LabelWork+"="+clean(work))
	return err
}

// Terminate ends a work's sessions (the work was completed, or the box
// deleted).
func (m Mutagen) Terminate(ctx context.Context, selector string) error {
	_, err := m.call(ctx, "sync", "terminate", "--label-selector", selector)
	return err
}

// BoxSelector selects a box's sessions.
func BoxSelector(boxID string) string { return LabelBox + "=" + clean(boxID) }

// Health is a sync session's state as Mutagen reports it.
type Health struct {
	Name      string `json:"name"`
	Status    string `json:"status"`
	Conflicts int    `json:"conflicts"`
	Error     string `json:"error,omitempty"`
	Paused    bool   `json:"paused"`
}

// List reports Lasagna's sessions for a box.
func (m Mutagen) List(ctx context.Context, boxID string) ([]Health, error) {
	out, err := m.call(ctx, "sync", "list", "--label-selector", BoxSelector(boxID), "--template", "{{json .}}")
	if err != nil {
		return nil, err
	}
	return parseList(out)
}

func parseList(out []byte) ([]Health, error) {
	var raw []struct {
		Name      string            `json:"name"`
		Status    string            `json:"status"`
		Paused    bool              `json:"paused"`
		LastError string            `json:"lastError"`
		Conflicts []json.RawMessage `json:"conflicts"`
	}
	if len(bytes.TrimSpace(out)) == 0 {
		return nil, nil
	}
	if err := json.Unmarshal(out, &raw); err != nil {
		return nil, err
	}
	hs := make([]Health, 0, len(raw))
	for _, r := range raw {
		hs = append(hs, Health{Name: r.Name, Status: r.Status, Paused: r.Paused, Error: r.LastError, Conflicts: len(r.Conflicts)})
	}
	return hs, nil
}

// Forward forwards local to remote (both tcp:host:port) in a forwarding
// session labelled for the box.
func (m Mutagen) Forward(ctx context.Context, boxID, host string, remotePort, localPort int) error {
	_, err := m.call(ctx, "forward", "create",
		"--name", ForwardName(boxID, remotePort),
		"--label", LabelOwner+"=1", "--label", LabelBox+"="+clean(boxID),
		fmt.Sprintf("tcp:localhost:%d", localPort),
		fmt.Sprintf("%s:tcp:localhost:%d", host, remotePort))
	return err
}

// Unforward ends one port's forwarding session.
func (m Mutagen) Unforward(ctx context.Context, boxID string, remotePort int) error {
	_, err := m.call(ctx, "forward", "terminate", ForwardName(boxID, remotePort))
	return err
}

// Installed reports whether the mutagen program is on PATH.
func Installed() bool {
	_, err := exec.LookPath("mutagen")
	return err == nil
}

// DataDir is Lasagna's Mutagen data directory under its state dir.
func DataDir(stateDir string) string { return filepath.Join(stateDir, "mutagen") }

// callTimeout bounds one mutagen call; a flush can take a while on a big
// first sync.
const callTimeout = 10 * time.Minute

// Context gives a mutagen call its timeout.
func Context() (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.Background(), callTimeout)
}
