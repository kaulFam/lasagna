package store

import (
	"errors"
	"path/filepath"
	"testing"

	"github.com/vaibhavkaul/lasagna/internal/api"
)

func TestRoundTrip(t *testing.T) {
	s, err := Open(filepath.Join(t.TempDir(), "l.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	in := api.Space{Name: "repo-K-1", Repo: "/r", Worktree: "/w", Branch: "K-1", Session: "repo-K-1", Dir: "/w"}
	got, err := s.Insert(in)
	if err != nil {
		t.Fatal(err)
	}
	if got.ID == 0 || got.Status != api.StatusStarting || got.Created == 0 {
		t.Fatalf("inserted = %+v, want an id, starting status and a time", got)
	}
	if changed, err := s.SetStatus("repo-K-1", api.StatusWorking); err != nil || !changed {
		t.Fatalf("SetStatus = %v, %v; want changed", changed, err)
	}
	if changed, _ := s.SetStatus("repo-K-1", api.StatusWorking); changed {
		t.Fatal("setting the same status again reported a change")
	}
	back, err := s.Get("repo-K-1")
	if err != nil {
		t.Fatal(err)
	}
	want := got
	want.Status = api.StatusWorking
	if back != want {
		t.Fatalf("read back %+v, want %+v", back, want)
	}
	if _, err := s.Insert(in); err == nil {
		t.Fatal("a second space with the same name was accepted")
	}
	if err := s.Delete("repo-K-1"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Get("repo-K-1"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("after delete: err = %v, want ErrNotFound", err)
	}
}
