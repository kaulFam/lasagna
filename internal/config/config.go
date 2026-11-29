// Package config says where the spike keeps its state and which tmux
// socket it uses. Everything can be moved with environment variables, which
// is how tests and the bench keep away from a real install.
package config

import (
	"crypto/rand"
	"encoding/hex"
	"os"
	"path/filepath"
	"strings"
)

// DefaultAddr is where the daemon listens unless told otherwise.
const DefaultAddr = "127.0.0.1:7433"

// Home is the spike's state directory: $LASAGNA_SPIKE_HOME, else ~/.lasagna-spike.
func Home() string {
	if h := os.Getenv("LASAGNA_SPIKE_HOME"); h != "" {
		return h
	}
	d, _ := os.UserHomeDir()
	return filepath.Join(d, ".lasagna-spike")
}

// Socket is the tmux socket name (-L) the spaces live on.
func Socket() string {
	if s := os.Getenv("LASAGNA_SPIKE_SOCKET"); s != "" {
		return s
	}
	return "lasagna-spike"
}

// HookSocket is the daemon's unix socket in home. Only this user can reach
// it, so it needs no token: Claude's hooks and local commands use it.
func HookSocket(home string) string { return filepath.Join(home, "daemon.sock") }

// DBPath is the node's database file.
func DBPath(home string) string { return filepath.Join(home, "lasagna.db") }

// EnsureToken returns the daemon's bearer token, creating it on first use.
func EnsureToken(home string) (string, error) {
	if t, err := ReadToken(home); err == nil {
		return t, nil
	}
	if err := os.MkdirAll(home, 0o700); err != nil {
		return "", err
	}
	buf := make([]byte, 24)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	t := hex.EncodeToString(buf)
	return t, os.WriteFile(filepath.Join(home, "token"), []byte(t+"\n"), 0o600)
}

// ReadToken reads the token a daemon wrote.
func ReadToken(home string) (string, error) {
	b, err := os.ReadFile(filepath.Join(home, "token"))
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(string(b)), nil
}

// WriteAddr records where the running daemon listens, for local clients.
func WriteAddr(home, addr string) error {
	if err := os.MkdirAll(home, 0o700); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(home, "addr"), []byte(addr+"\n"), 0o600)
}

// ReadAddr reads the address a daemon recorded.
func ReadAddr(home string) (string, error) {
	b, err := os.ReadFile(filepath.Join(home, "addr"))
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(string(b)), nil
}
