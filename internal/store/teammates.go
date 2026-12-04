package store

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/vaibhavkaul/lasagna/internal/api"
)

// teammatesSchema keeps what teammates leave on works: pre-reviews, and the
// reviewers the user added to or took off a work.
const teammatesSchema = `
CREATE TABLE IF NOT EXISTS prereviews (
	id         INTEGER PRIMARY KEY AUTOINCREMENT,
	work_id    TEXT NOT NULL,
	login      TEXT NOT NULL,
	name       TEXT NOT NULL DEFAULT '',
	helper     TEXT NOT NULL DEFAULT '',
	stage      TEXT NOT NULL DEFAULT 'changes',
	pr         INTEGER NOT NULL DEFAULT 0,
	pr_url     TEXT NOT NULL DEFAULT '',
	excerpt    TEXT NOT NULL DEFAULT '',
	explains   TEXT NOT NULL DEFAULT '[]',
	state      TEXT NOT NULL,
	findings   TEXT NOT NULL DEFAULT '[]',
	fixed      TEXT NOT NULL DEFAULT '[]',
	error      TEXT NOT NULL DEFAULT '',
	created_at INTEGER NOT NULL,
	updated_at INTEGER NOT NULL DEFAULT 0
);
CREATE INDEX IF NOT EXISTS prereviews_work ON prereviews (work_id);
CREATE TABLE IF NOT EXISTS work_reviewers (
	work_id TEXT NOT NULL,
	login   TEXT NOT NULL,
	how     TEXT NOT NULL,
	PRIMARY KEY (work_id, login)
);`

func (s *Store) openTeammates() error {
	if _, err := s.db.Exec(teammatesSchema); err != nil {
		return err
	}
	// A pre-review that was running when the daemon stopped never finishes.
	_, err := s.db.Exec(`UPDATE prereviews SET state = ?, error = ? WHERE state = ?`,
		api.PreReviewFailed, "Lasagna stopped while it ran. Run it again.", api.PreReviewRunning)
	return err
}

// ErrNoPreReview means no pre-review has that id.
var ErrNoPreReview = errors.New("no such pre-review")

const preCols = `id, work_id, login, name, helper, stage, pr, pr_url, excerpt, explains, state, findings, fixed, error, created_at, updated_at`

func scanPre(row interface{ Scan(...any) error }) (api.PreReview, error) {
	var p api.PreReview
	var id int64
	var findings, fixed, explains string
	if err := row.Scan(&id, &p.Work, &p.Login, &p.Name, &p.Helper, &p.Stage, &p.PR, &p.PRURL, &p.Excerpt, &explains,
		&p.State, &findings, &fixed, &p.Error, &p.Created, &p.Updated); err != nil {
		return p, err
	}
	p.ID = fmt.Sprintf("pr-%d", id)
	_ = json.Unmarshal([]byte(findings), &p.Findings)
	_ = json.Unmarshal([]byte(fixed), &p.Fixed)
	_ = json.Unmarshal([]byte(explains), &p.Explains)
	if p.Findings == nil {
		p.Findings = []api.PreReviewFinding{}
	}
	return p, nil
}

func preNumber(id string) (int64, error) {
	var n int64
	if _, err := fmt.Sscanf(id, "pr-%d", &n); err != nil {
		return 0, ErrNoPreReview
	}
	return n, nil
}

func jsonOf(v any) string {
	b, _ := json.Marshal(v)
	return string(b)
}

// AddPreReview records a pre-review and returns it with its id.
func (s *Store) AddPreReview(p api.PreReview) (api.PreReview, error) {
	if p.Findings == nil {
		p.Findings = []api.PreReviewFinding{}
	}
	res, err := s.db.Exec(`INSERT INTO prereviews (work_id, login, name, helper, stage, pr, pr_url, excerpt, explains, state, findings, fixed, error, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`, p.Work, p.Login, p.Name, p.Helper, p.Stage, p.PR, p.PRURL, p.Excerpt, jsonOf(nz(p.Explains)), p.State,
		jsonOf(p.Findings), jsonList(p.Fixed), p.Error, p.Created, p.Updated)
	if err != nil {
		return p, err
	}
	n, _ := res.LastInsertId()
	p.ID = fmt.Sprintf("pr-%d", n)
	return p, nil
}

// UpdatePreReview sets a pre-review's state, findings, what was fixed and
// its error.
func (s *Store) UpdatePreReview(p api.PreReview) error {
	n, err := preNumber(p.ID)
	if err != nil {
		return err
	}
	if p.Findings == nil {
		p.Findings = []api.PreReviewFinding{}
	}
	_, err = s.db.Exec(`UPDATE prereviews SET stage = ?, pr = ?, pr_url = ?, excerpt = ?, explains = ?, state = ?, findings = ?, fixed = ?, error = ?, updated_at = ? WHERE id = ?`,
		p.Stage, p.PR, p.PRURL, p.Excerpt, jsonOf(nz(p.Explains)), p.State, jsonOf(p.Findings), jsonList(p.Fixed), p.Error, p.Updated, n)
	return err
}

// PreReview returns one pre-review.
func (s *Store) PreReview(id string) (api.PreReview, error) {
	n, err := preNumber(id)
	if err != nil {
		return api.PreReview{}, err
	}
	p, err := scanPre(s.db.QueryRow(`SELECT `+preCols+` FROM prereviews WHERE id = ?`, n))
	if errors.Is(err, sql.ErrNoRows) {
		return p, ErrNoPreReview
	}
	return p, err
}

// PreReviews lists a work's pre-reviews, oldest first.
func (s *Store) PreReviews(work string) ([]api.PreReview, error) {
	rows, err := s.db.Query(`SELECT `+preCols+` FROM prereviews WHERE work_id = ? ORDER BY id`, work)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []api.PreReview
	for rows.Next() {
		p, err := scanPre(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// SetReviewer records that the user added a teammate to a work ("added")
// or took one off ("removed"); an empty how forgets either.
func (s *Store) SetReviewer(work, login, how string) error {
	login = strings.ToLower(login)
	if how == "" {
		_, err := s.db.Exec(`DELETE FROM work_reviewers WHERE work_id = ? AND login = ?`, work, login)
		return err
	}
	_, err := s.db.Exec(`INSERT INTO work_reviewers (work_id, login, how) VALUES (?, ?, ?)
		ON CONFLICT (work_id, login) DO UPDATE SET how = excluded.how`, work, login, how)
	return err
}

// WorkReviewers is what the user said about a work's reviewers, by login
// (lower case): "added" or "removed".
func (s *Store) WorkReviewers(work string) (map[string]string, error) {
	rows, err := s.db.Query(`SELECT login, how FROM work_reviewers WHERE work_id = ?`, work)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]string{}
	for rows.Next() {
		var l, h string
		if err := rows.Scan(&l, &h); err != nil {
			return nil, err
		}
		out[l] = h
	}
	return out, rows.Err()
}

// ForgetTeammate drops a removed teammate from every work's reviewers.
func (s *Store) ForgetTeammate(login string) error {
	_, err := s.db.Exec(`DELETE FROM work_reviewers WHERE login = ?`, strings.ToLower(login))
	return err
}

func nz(e []api.TakeExplain) []api.TakeExplain {
	if e == nil {
		return []api.TakeExplain{}
	}
	return e
}
