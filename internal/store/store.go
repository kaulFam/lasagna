// Package store keeps a node's works in one SQLite file.
package store

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	_ "modernc.org/sqlite" // pure Go, so the binary stays static

	"github.com/vaibhavkaul/lasagna/internal/api"
)

// ErrNotFound means no work has that id.
var ErrNotFound = errors.New("no such work")

// Store is the node's database.
type Store struct{ db *sql.DB }

// The first builds' spaces table is dropped: works replace spaces, and those
// builds kept no data worth moving.
const schema = `
DROP TABLE IF EXISTS spaces;
CREATE TABLE IF NOT EXISTS works (
	id         TEXT PRIMARY KEY,
	summary    TEXT NOT NULL,
	folder     TEXT NOT NULL,
	session    TEXT NOT NULL,
	status     TEXT NOT NULL DEFAULT 'starting',
	status_detail TEXT NOT NULL DEFAULT '',
	completed_at INTEGER NOT NULL DEFAULT 0,
	error      TEXT NOT NULL DEFAULT '',
	created_at INTEGER NOT NULL
);
CREATE TABLE IF NOT EXISTS work_tickets (
	work_id TEXT NOT NULL REFERENCES works(id) ON DELETE CASCADE,
	key     TEXT NOT NULL,
	how     TEXT NOT NULL,
	title   TEXT NOT NULL DEFAULT '',
	status  TEXT NOT NULL DEFAULT '',
	url     TEXT NOT NULL DEFAULT '',
	seq     INTEGER NOT NULL,
	PRIMARY KEY (work_id, key)
);
CREATE TABLE IF NOT EXISTS work_repos (
	work_id  TEXT NOT NULL REFERENCES works(id) ON DELETE CASCADE,
	name     TEXT NOT NULL,
	path     TEXT NOT NULL,
	worktree TEXT NOT NULL,
	branch   TEXT NOT NULL,
	prs      TEXT NOT NULL DEFAULT '[]',
	seq      INTEGER NOT NULL,
	PRIMARY KEY (work_id, name)
);
CREATE TABLE IF NOT EXISTS work_attachments (
	work_id TEXT NOT NULL REFERENCES works(id) ON DELETE CASCADE,
	n       INTEGER NOT NULL,
	name    TEXT NOT NULL,
	path    TEXT NOT NULL,
	size    INTEGER NOT NULL,
	PRIMARY KEY (work_id, n)
);
CREATE TABLE IF NOT EXISTS work_links (
	work_id    TEXT NOT NULL REFERENCES works(id) ON DELETE CASCADE,
	n          INTEGER NOT NULL,
	url        TEXT NOT NULL,
	norm       TEXT NOT NULL,
	title      TEXT NOT NULL DEFAULT '',
	kind       TEXT NOT NULL,
	source     TEXT NOT NULL,
	created_at INTEGER NOT NULL,
	updated_at INTEGER NOT NULL,
	PRIMARY KEY (work_id, n),
	UNIQUE (work_id, norm)
);`

// Open opens (and if needed creates) the database at path.
func Open(path string) (*Store, error) {
	db, err := sql.Open("sqlite", "file:"+path+"?_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)&_pragma=foreign_keys(1)")
	if err != nil {
		return nil, err
	}
	// One writer at a time is plenty for a node, and avoids SQLITE_BUSY.
	db.SetMaxOpenConns(1)
	if _, err := db.Exec(schema); err != nil {
		db.Close()
		return nil, fmt.Errorf("creating schema: %w", err)
	}
	for _, c := range []struct{ name, decl string }{
		{"status_detail", "TEXT NOT NULL DEFAULT ''"},
		{"completed_at", "INTEGER NOT NULL DEFAULT 0"},
	} {
		if err := addColumn(db, "works", c.name, c.decl); err != nil {
			db.Close()
			return nil, fmt.Errorf("adding works.%s: %w", c.name, err)
		}
	}
	return &Store{db: db}, nil
}

// addColumn adds a column a database made by an earlier build lacks.
func addColumn(db *sql.DB, table, column, decl string) error {
	rows, err := db.Query(`SELECT name FROM pragma_table_info(?)`, table)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return err
		}
		if name == column {
			return nil
		}
	}
	if err := rows.Err(); err != nil {
		return err
	}
	_, err = db.Exec(`ALTER TABLE ` + table + ` ADD COLUMN ` + column + ` ` + decl)
	return err
}

// Close closes the database.
func (s *Store) Close() error { return s.db.Close() }

// Insert records a new work (without tickets or repos).
func (s *Store) Insert(w api.Work) (api.Work, error) {
	if w.Created == 0 {
		w.Created = time.Now().Unix()
	}
	if w.Status == "" {
		w.Status = api.StatusStarting
	}
	_, err := s.db.Exec(`INSERT INTO works (id, summary, folder, session, status, created_at) VALUES (?, ?, ?, ?, ?, ?)`,
		w.ID, w.Summary, w.Folder, w.Session, w.Status, w.Created)
	if err != nil {
		return api.Work{}, err
	}
	return s.Get(w.ID)
}

// Get returns one work with its tickets and repos.
func (s *Store) Get(id string) (api.Work, error) {
	var w api.Work
	err := s.db.QueryRow(`SELECT id, summary, folder, session, status, status_detail, error, created_at, completed_at FROM works WHERE id = ?`, id).
		Scan(&w.ID, &w.Summary, &w.Folder, &w.Session, &w.Status, &w.StatusDetail, &w.Error, &w.Created, &w.Completed)
	if errors.Is(err, sql.ErrNoRows) {
		return api.Work{}, ErrNotFound
	}
	if err != nil {
		return api.Work{}, err
	}
	return w, s.fill(&w)
}

func (s *Store) fill(w *api.Work) error {
	w.Tickets, w.Repos, w.Attachments, w.Links = []api.Ticket{}, []api.WorkRepo{}, []api.Attachment{}, []api.Link{}
	rows, err := s.db.Query(`SELECT key, how, title, status, url FROM work_tickets WHERE work_id = ? ORDER BY seq`, w.ID)
	if err != nil {
		return err
	}
	for rows.Next() {
		var t api.Ticket
		if err := rows.Scan(&t.Key, &t.How, &t.Title, &t.Status, &t.URL); err != nil {
			rows.Close()
			return err
		}
		w.Tickets = append(w.Tickets, t)
	}
	rows.Close()
	rows, err = s.db.Query(`SELECT name, path, worktree, branch, prs FROM work_repos WHERE work_id = ? ORDER BY seq`, w.ID)
	if err != nil {
		return err
	}
	for rows.Next() {
		var r api.WorkRepo
		var prs string
		if err := rows.Scan(&r.Name, &r.Path, &r.Worktree, &r.Branch, &prs); err != nil {
			rows.Close()
			return err
		}
		_ = json.Unmarshal([]byte(prs), &r.PRs)
		w.Repos = append(w.Repos, r)
	}
	rows.Close()
	rows, err = s.db.Query(`SELECT n, name, path, size FROM work_attachments WHERE work_id = ? ORDER BY n`, w.ID)
	if err != nil {
		return err
	}
	for rows.Next() {
		var a api.Attachment
		if err := rows.Scan(&a.N, &a.Name, &a.Path, &a.Size); err != nil {
			rows.Close()
			return err
		}
		w.Attachments = append(w.Attachments, a)
	}
	rows.Close()
	rows, err = s.db.Query(`SELECT n, url, title, kind, source, created_at, updated_at FROM work_links WHERE work_id = ? ORDER BY n`, w.ID)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var l api.Link
		if err := rows.Scan(&l.N, &l.URL, &l.Title, &l.Kind, &l.Source, &l.Created, &l.Updated); err != nil {
			return err
		}
		w.Links = append(w.Links, l)
	}
	return rows.Err()
}

// UpsertLink records a doc of the work. norm is the URL's normalized form:
// the same doc again (republished, or added by hand after it was seen)
// updates its title, and not its source, rather than adding a second row.
// It reports whether anything changed.
func (s *Store) UpsertLink(id, norm string, l api.Link) (bool, error) {
	now := time.Now().Unix()
	var title string
	err := s.db.QueryRow(`SELECT title FROM work_links WHERE work_id = ? AND norm = ?`, id, norm).Scan(&title)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		_, err = s.db.Exec(`INSERT INTO work_links (work_id, n, url, norm, title, kind, source, created_at, updated_at)
			VALUES (?, (SELECT COALESCE(MAX(n), 0) + 1 FROM work_links WHERE work_id = ?), ?, ?, ?, ?, ?, ?, ?)`,
			id, id, l.URL, norm, l.Title, l.Kind, l.Source, now, now)
		return err == nil, err
	case err != nil:
		return false, err
	}
	if l.Title == "" || l.Title == title {
		return false, nil
	}
	_, err = s.db.Exec(`UPDATE work_links SET title = ?, updated_at = ? WHERE work_id = ? AND norm = ?`, l.Title, now, id, norm)
	return err == nil, err
}

// DeleteLink forgets link n of the work.
func (s *Store) DeleteLink(id string, n int) error {
	return s.exec(`DELETE FROM work_links WHERE work_id = ? AND n = ?`, id, n)
}

// NextAttachment is the number the work's next attachment gets.
func (s *Store) NextAttachment(id string) (int, error) {
	var n int
	err := s.db.QueryRow(`SELECT COALESCE(MAX(n), 0) + 1 FROM work_attachments WHERE work_id = ?`, id).Scan(&n)
	return n, err
}

// AddAttachment records an image saved in the work's folder.
func (s *Store) AddAttachment(id string, a api.Attachment) error {
	_, err := s.db.Exec(`INSERT INTO work_attachments (work_id, n, name, path, size) VALUES (?, ?, ?, ?, ?)`,
		id, a.N, a.Name, a.Path, a.Size)
	return err
}

// List returns every work, oldest first.
func (s *Store) List() ([]api.Work, error) {
	return s.query(`SELECT id FROM works WHERE status != ? ORDER BY created_at, id`, api.StatusCompleted)
}

// Completed returns the record of every completed work, most recent first.
func (s *Store) Completed() ([]api.Work, error) {
	return s.query(`SELECT id FROM works WHERE status = ? ORDER BY completed_at DESC, id`, api.StatusCompleted)
}

// MarkCompleted turns a work into its record: completed at at, with no
// folder, worktrees or attachments left. Its summary, tickets, repos'
// branches and PRs, and docs stay.
func (s *Store) MarkCompleted(id string, at int64) error {
	if _, err := s.db.Exec(`UPDATE work_repos SET worktree = '' WHERE work_id = ?`, id); err != nil {
		return err
	}
	if _, err := s.db.Exec(`DELETE FROM work_attachments WHERE work_id = ?`, id); err != nil {
		return err
	}
	return s.exec(`UPDATE works SET status = ?, status_detail = '', completed_at = ?, folder = '' WHERE id = ?`,
		api.StatusCompleted, at, id)
}

// query returns the works whose ids q selects, in its order.
func (s *Store) query(q string, args ...any) ([]api.Work, error) {
	rows, err := s.db.Query(q, args...)
	if err != nil {
		return nil, err
	}
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return nil, err
		}
		ids = append(ids, id)
	}
	rows.Close()
	works := []api.Work{}
	for _, id := range ids {
		w, err := s.Get(id)
		if err != nil {
			return nil, err
		}
		works = append(works, w)
	}
	return works, nil
}

func (s *Store) exec(q string, args ...any) error {
	res, err := s.db.Exec(q, args...)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// SetStatus changes a work's status and what it is waiting on, and reports
// whether either changed.
func (s *Store) SetStatus(id, status, detail string) (bool, error) {
	res, err := s.db.Exec(`UPDATE works SET status = ?, status_detail = ? WHERE id = ? AND (status != ? OR status_detail != ?)`,
		status, detail, id, status, detail)
	if err != nil {
		return false, err
	}
	n, _ := res.RowsAffected()
	return n > 0, nil
}

// SetSummary changes a work's summary.
func (s *Store) SetSummary(id, summary string) error {
	return s.exec(`UPDATE works SET summary = ? WHERE id = ?`, summary, id)
}

// SetError records the last refresh problem ("" clears it) and reports
// whether it changed.
func (s *Store) SetError(id, msg string) (bool, error) {
	res, err := s.db.Exec(`UPDATE works SET error = ? WHERE id = ? AND error != ?`, msg, id, msg)
	if err != nil {
		return false, err
	}
	n, _ := res.RowsAffected()
	return n > 0, nil
}

// AddTicket links a ticket; linking one twice is a no-op.
func (s *Store) AddTicket(id string, t api.Ticket) error {
	_, err := s.db.Exec(`INSERT OR IGNORE INTO work_tickets (work_id, key, how, title, status, url, seq)
		VALUES (?, ?, ?, ?, ?, ?, (SELECT COALESCE(MAX(seq), 0) + 1 FROM work_tickets WHERE work_id = ?))`,
		id, t.Key, t.How, t.Title, t.Status, t.URL, id)
	return err
}

// UpdateTicket sets a ticket's title, status and URL in every work that has
// it, and returns the ids of the works that changed.
func (s *Store) UpdateTicket(t api.Ticket) ([]string, error) {
	rows, err := s.db.Query(`SELECT work_id FROM work_tickets WHERE key = ? AND (title != ? OR status != ? OR url != ?)`,
		t.Key, t.Title, t.Status, t.URL)
	if err != nil {
		return nil, err
	}
	var ids []string
	for rows.Next() {
		var id string
		_ = rows.Scan(&id)
		ids = append(ids, id)
	}
	rows.Close()
	if len(ids) == 0 {
		return nil, nil
	}
	_, err = s.db.Exec(`UPDATE work_tickets SET title = ?, status = ?, url = ? WHERE key = ?`, t.Title, t.Status, t.URL, t.Key)
	return ids, err
}

// AddRepo records a repo the work touches.
func (s *Store) AddRepo(id string, r api.WorkRepo) error {
	_, err := s.db.Exec(`INSERT INTO work_repos (work_id, name, path, worktree, branch, seq)
		VALUES (?, ?, ?, ?, ?, (SELECT COALESCE(MAX(seq), 0) + 1 FROM work_repos WHERE work_id = ?))`,
		id, r.Name, r.Path, r.Worktree, r.Branch, id)
	return err
}

// SetPRs records a repo's PRs and reports whether they changed.
func (s *Store) SetPRs(id, repo string, prs []api.PR) (bool, error) {
	if prs == nil {
		prs = []api.PR{}
	}
	b, _ := json.Marshal(prs)
	res, err := s.db.Exec(`UPDATE work_repos SET prs = ? WHERE work_id = ? AND name = ? AND prs != ?`, string(b), id, repo, string(b))
	if err != nil {
		return false, err
	}
	n, _ := res.RowsAffected()
	return n > 0, nil
}

// Delete forgets a work, its tickets and its repos.
func (s *Store) Delete(id string) error {
	if _, err := s.db.Exec(`DELETE FROM work_tickets WHERE work_id = ?`, id); err != nil {
		return err
	}
	if _, err := s.db.Exec(`DELETE FROM work_repos WHERE work_id = ?`, id); err != nil {
		return err
	}
	if _, err := s.db.Exec(`DELETE FROM work_attachments WHERE work_id = ?`, id); err != nil {
		return err
	}
	if _, err := s.db.Exec(`DELETE FROM work_links WHERE work_id = ?`, id); err != nil {
		return err
	}
	return s.exec(`DELETE FROM works WHERE id = ?`, id)
}

// RewritePrefix changes every stored path that starts with from to start
// with to instead: work folders and repo worktrees, after the state
// directory moves.
func (s *Store) RewritePrefix(from, to string) error {
	n := len(from) + 1
	for _, q := range []string{
		`UPDATE works SET folder = ? || substr(folder, ?) WHERE substr(folder, 1, ?) = ?`,
		`UPDATE work_repos SET worktree = ? || substr(worktree, ?) WHERE substr(worktree, 1, ?) = ?`,
	} {
		if _, err := s.db.Exec(q, to, n, len(from), from); err != nil {
			return err
		}
	}
	return nil
}
