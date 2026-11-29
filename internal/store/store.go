// Package store keeps a node's spaces in one SQLite file.
package store

import (
	"database/sql"
	"errors"
	"fmt"
	"time"

	_ "modernc.org/sqlite" // pure Go, so the binary stays static

	"github.com/vaibhavkaul/lasagna/internal/api"
)

// ErrNotFound means no space has that name.
var ErrNotFound = errors.New("no such space")

// Store is the node's database.
type Store struct{ db *sql.DB }

const schema = `CREATE TABLE IF NOT EXISTS spaces (
	id         INTEGER PRIMARY KEY,
	name       TEXT NOT NULL UNIQUE,
	repo       TEXT NOT NULL DEFAULT '',
	worktree   TEXT NOT NULL DEFAULT '',
	branch     TEXT NOT NULL DEFAULT '',
	session    TEXT NOT NULL,
	dir        TEXT NOT NULL DEFAULT '',
	status     TEXT NOT NULL DEFAULT 'starting',
	created_at INTEGER NOT NULL
)`

// Open opens (and if needed creates) the database at path.
func Open(path string) (*Store, error) {
	db, err := sql.Open("sqlite", "file:"+path+"?_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)")
	if err != nil {
		return nil, err
	}
	// One writer at a time is plenty for a node, and avoids SQLITE_BUSY.
	db.SetMaxOpenConns(1)
	if _, err := db.Exec(schema); err != nil {
		db.Close()
		return nil, fmt.Errorf("creating schema: %w", err)
	}
	return &Store{db: db}, nil
}

// Close closes the database.
func (s *Store) Close() error { return s.db.Close() }

// Insert records a new space and returns it with its id.
func (s *Store) Insert(sp api.Space) (api.Space, error) {
	if sp.Created == 0 {
		sp.Created = time.Now().Unix()
	}
	if sp.Status == "" {
		sp.Status = api.StatusStarting
	}
	res, err := s.db.Exec(`INSERT INTO spaces (name, repo, worktree, branch, session, dir, status, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?)`, sp.Name, sp.Repo, sp.Worktree, sp.Branch, sp.Session, sp.Dir, sp.Status, sp.Created)
	if err != nil {
		return api.Space{}, err
	}
	sp.ID, _ = res.LastInsertId()
	return sp, nil
}

const columns = `id, name, repo, worktree, branch, session, dir, status, created_at`

func scan(row interface{ Scan(...any) error }) (api.Space, error) {
	var sp api.Space
	err := row.Scan(&sp.ID, &sp.Name, &sp.Repo, &sp.Worktree, &sp.Branch, &sp.Session, &sp.Dir, &sp.Status, &sp.Created)
	return sp, err
}

// Get returns the space called name.
func (s *Store) Get(name string) (api.Space, error) {
	sp, err := scan(s.db.QueryRow(`SELECT `+columns+` FROM spaces WHERE name = ?`, name))
	if errors.Is(err, sql.ErrNoRows) {
		return api.Space{}, ErrNotFound
	}
	return sp, err
}

// List returns every space, oldest first.
func (s *Store) List() ([]api.Space, error) {
	rows, err := s.db.Query(`SELECT ` + columns + ` FROM spaces ORDER BY id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	spaces := []api.Space{}
	for rows.Next() {
		sp, err := scan(rows)
		if err != nil {
			return nil, err
		}
		spaces = append(spaces, sp)
	}
	return spaces, rows.Err()
}

// SetStatus changes a space's status and reports whether it changed.
func (s *Store) SetStatus(name, status string) (bool, error) {
	res, err := s.db.Exec(`UPDATE spaces SET status = ? WHERE name = ? AND status != ?`, status, name, status)
	if err != nil {
		return false, err
	}
	n, _ := res.RowsAffected()
	return n > 0, nil
}

// Delete forgets a space.
func (s *Store) Delete(name string) error {
	res, err := s.db.Exec(`DELETE FROM spaces WHERE name = ?`, name)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}
