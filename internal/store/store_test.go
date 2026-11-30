package store

import (
	"database/sql"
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
	if _, err := s.Insert(api.Work{ID: "w-1", Summary: "Fix login", Folder: "/f", Session: "w-1"}); err != nil {
		t.Fatal(err)
	}
	if err := s.AddTicket("w-1", api.Ticket{Key: "B2B-1", How: api.TicketLinked}); err != nil {
		t.Fatal(err)
	}
	_ = s.AddTicket("w-1", api.Ticket{Key: "B2B-1", How: api.TicketLinked}) // twice is fine
	if err := s.AddRepo("w-1", api.WorkRepo{Name: "tb", Path: "/tb", Worktree: "/f/tb", Branch: "B2B-1-fix"}); err != nil {
		t.Fatal(err)
	}
	if ids, _ := s.UpdateTicket(api.Ticket{Key: "B2B-1", Title: "Login", Status: "To Do"}); len(ids) != 1 {
		t.Fatalf("UpdateTicket changed %v", ids)
	}
	if changed, _ := s.SetPRs("w-1", "tb", []api.PR{{Number: 7, State: "OPEN", CI: "passing"}}); !changed {
		t.Fatal("SetPRs reported no change")
	}
	if changed, _ := s.SetPRs("w-1", "tb", []api.PR{{Number: 7, State: "OPEN", CI: "passing"}}); changed {
		t.Fatal("SetPRs with the same PRs reported a change")
	}
	_ = s.SetSummary("w-1", "Fix the login")
	w, err := s.Get("w-1")
	if err != nil {
		t.Fatal(err)
	}
	if w.Summary != "Fix the login" || len(w.Tickets) != 1 || w.Tickets[0].Status != "To Do" ||
		len(w.Repos) != 1 || len(w.Repos[0].PRs) != 1 || w.Repos[0].PRs[0].Number != 7 {
		t.Fatalf("work = %+v", w)
	}
	if err := s.Delete("w-1"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Get("w-1"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("after delete: %v", err)
	}
}

// A database made by v0.1.0 has no status_detail column: opening it adds
// one, and the works in it keep their data.
func TestOpenAddsStatusDetailToOldDatabase(t *testing.T) {
	path := filepath.Join(t.TempDir(), "old.db")
	db, err := sql.Open("sqlite", "file:"+path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`CREATE TABLE works (id TEXT PRIMARY KEY, summary TEXT NOT NULL, folder TEXT NOT NULL,
		session TEXT NOT NULL, status TEXT NOT NULL DEFAULT 'starting', error TEXT NOT NULL DEFAULT '',
		created_at INTEGER NOT NULL);
		INSERT INTO works VALUES ('w-1', 'Fix login', '/f', 'w-1', 'idle', '', 1)`); err != nil {
		t.Fatal(err)
	}
	db.Close()
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if _, err := s.SetStatus("w-1", api.StatusNeedsInput, "has a question for you"); err != nil {
		t.Fatal(err)
	}
	w, err := s.Get("w-1")
	if err != nil {
		t.Fatal(err)
	}
	if w.Summary != "Fix login" || w.StatusDetail != "has a question for you" {
		t.Fatalf("work after the upgrade = %+v", w)
	}
}
