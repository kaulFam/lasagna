package teammates

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os/exec"
	"path"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/vaibhavkaul/lasagna/internal/api"
)

// Caps on what one build reads.
const (
	// MaxComments is the most review comments and review bodies kept.
	MaxComments = 400
	// MaxPRs is the most of their own PRs read.
	MaxPRs = 60
	// MaxReviewedPRs is the most PRs they reviewed that are read for
	// comments.
	MaxReviewedPRs = 150
	// perPage is GitHub's page size.
	perPage = 100
	// workers read PRs side by side.
	workers = 4
)

// GH runs gh with args and returns what it printed. Tests replace it; the
// real one is never run by them.
var GH = func(ctx context.Context, args ...string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, "gh", args...)
	var out, errOut bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errOut
	if err := cmd.Run(); err != nil {
		if errors.Is(err, exec.ErrNotFound) {
			return nil, errors.New("gh is not installed")
		}
		msg := strings.TrimSpace(errOut.String())
		if msg == "" {
			msg = strings.TrimSpace(out.String())
		}
		if i := strings.IndexByte(msg, '\n'); i > 0 {
			msg = msg[:i]
		}
		return nil, fmt.Errorf("gh: %s", msg)
	}
	return out.Bytes(), nil
}

// get is one GET of GitHub's REST API through gh, with query fields.
func get(ctx context.Context, endpoint string, fields ...string) ([]byte, error) {
	args := []string{"api", "-X", "GET", endpoint}
	for _, f := range fields {
		args = append(args, "-f", f)
	}
	return GH(ctx, args...)
}

// User is who a login is on GitHub.
type User struct {
	Login     string `json:"login"`
	Name      string `json:"name"`
	AvatarURL string `json:"avatar_url"`
}

// LookUp asks GitHub who a login is.
func LookUp(ctx context.Context, login string) (User, error) {
	if !ValidLogin(login) {
		return User{}, fmt.Errorf("%q isn't a GitHub username", login)
	}
	b, err := get(ctx, "users/"+login)
	if err != nil {
		if strings.Contains(err.Error(), "Not Found") || strings.Contains(err.Error(), "404") {
			return User{}, fmt.Errorf("there is no GitHub user %s", login)
		}
		return User{}, err
	}
	var u User
	if err := json.Unmarshal(b, &u); err != nil {
		return User{}, fmt.Errorf("reading gh's answer: %w", err)
	}
	if u.Login == "" {
		u.Login = login
	}
	return u, nil
}

// searchItem is one PR in GitHub's issue search.
type searchItem struct {
	Number        int    `json:"number"`
	HTMLURL       string `json:"html_url"`
	RepositoryURL string `json:"repository_url"`
	Title         string `json:"title"`
	CreatedAt     string `json:"created_at"`
	UpdatedAt     string `json:"updated_at"`
}

func (it searchItem) repo() string {
	i := strings.Index(it.RepositoryURL, "/repos/")
	if i < 0 {
		return ""
	}
	return it.RepositoryURL[i+len("/repos/"):]
}

type searchPage struct {
	TotalCount int          `json:"total_count"`
	Items      []searchItem `json:"items"`
}

// search pages through a PR search until it has max items or runs out.
func search(ctx context.Context, q, sortBy string, max int) ([]searchItem, int, error) {
	var out []searchItem
	total := 0
	for page := 1; len(out) < max; page++ {
		b, err := get(ctx, "search/issues", "q="+q, "sort="+sortBy, "order=desc",
			"per_page="+strconv.Itoa(perPage), "page="+strconv.Itoa(page))
		if err != nil {
			return nil, 0, err
		}
		var p searchPage
		if err := json.Unmarshal(b, &p); err != nil {
			return nil, 0, fmt.Errorf("reading gh's search: %w", err)
		}
		total = p.TotalCount
		out = append(out, p.Items...)
		if len(p.Items) < perPage {
			break
		}
	}
	if len(out) > max {
		out = out[:max]
	}
	return out, total, nil
}

// count asks a search how many PRs match.
func count(ctx context.Context, q string) (int, error) {
	b, err := get(ctx, "search/issues", "q="+q, "per_page=1")
	if err != nil {
		return 0, err
	}
	var p searchPage
	if err := json.Unmarshal(b, &p); err != nil {
		return 0, fmt.Errorf("reading gh's search: %w", err)
	}
	return p.TotalCount, nil
}

func repoQualifiers(repos []string) string {
	q := make([]string, 0, len(repos))
	for _, r := range repos {
		q = append(q, "repo:"+r)
	}
	return strings.Join(q, " ")
}

func reviewedQuery(login string, repos []string, since time.Time) string {
	return fmt.Sprintf("%s is:pr reviewed-by:%s -author:%s updated:>=%s", repoQualifiers(repos), login, login, since.Format("2006-01-02"))
}

func authoredQuery(login string, repos []string, since time.Time) string {
	return fmt.Sprintf("%s is:pr author:%s created:>=%s", repoQualifiers(repos), login, since.Format("2006-01-02"))
}

// RepoCounts is how active someone was in one repo lately: PRs they
// reviewed (not theirs) and PRs they opened.
func RepoCounts(ctx context.Context, login, repo string, since time.Time) (reviewed, authored int, err error) {
	if reviewed, err = count(ctx, reviewedQuery(login, []string{repo}, since)); err != nil {
		return 0, 0, err
	}
	authored, err = count(ctx, authoredQuery(login, []string{repo}, since))
	return reviewed, authored, err
}

// Comment is one thing they wrote reviewing someone else's PR: a comment
// on a line, or a review's body. Kind is comment, review or
// changes_requested.
type Comment struct {
	Repo string `json:"repo"`
	PR   int    `json:"pr"`
	URL  string `json:"url"`
	File string `json:"file,omitempty"`
	Line int    `json:"line,omitempty"`
	Kind string `json:"kind"`
	Body string `json:"body"`
	At   string `json:"at"`
}

// Kinds of comment.
const (
	KindComment          = "comment"
	KindReview           = "review"
	KindChangesRequested = "changes_requested"
)

// OwnPR is one of their own PRs: its words, size and files, and whether
// it touched tests.
type OwnPR struct {
	Repo         string   `json:"repo"`
	Number       int      `json:"number"`
	URL          string   `json:"url"`
	Title        string   `json:"title"`
	Body         string   `json:"body"`
	Additions    int      `json:"additions"`
	Deletions    int      `json:"deletions"`
	ChangedFiles int      `json:"changed_files"`
	Files        []string `json:"files"`
	Tests        bool     `json:"tests"`
	At           string   `json:"at"`
}

// Collected is everything one build read.
type Collected struct {
	Comments []Comment
	PRs      []OwnPR
	// CappedComments and CappedPRs say more was there than was kept.
	CappedComments bool
	CappedPRs      bool
}

// URLs is every link the collection holds: what evidence may point at.
func (c Collected) URLs() map[string]bool {
	out := map[string]bool{}
	for _, x := range c.Comments {
		out[normURL(x.URL)] = true
	}
	for _, p := range c.PRs {
		out[normURL(p.URL)] = true
	}
	return out
}

func normURL(u string) string { return strings.TrimRight(strings.TrimSpace(u), "/") }

// Options say what one build reads.
type Options struct {
	Login    string
	Repos    []string // owner/name
	Since    time.Time
	Comments bool
	PRs      bool
	// Progress hears how far it got; nil is fine.
	Progress func(api.TeammateBuild)
}

func (o Options) progress(b api.TeammateBuild) {
	if o.Progress != nil {
		o.Progress(b)
	}
}

// Collect reads, within the repos and the time, the review comments and
// review bodies they wrote on other people's PRs and their own PRs, newest
// first, up to the caps.
func Collect(ctx context.Context, o Options) (Collected, error) {
	var c Collected
	if len(o.Repos) == 0 {
		return c, errors.New("choose at least one repo to learn from")
	}
	if !o.Comments && !o.PRs {
		return c, errors.New("learn from their review comments, their own PRs, or both")
	}
	if o.Comments {
		o.progress(api.TeammateBuild{Stage: api.BuildLooking, Message: "finding the PRs they reviewed"})
		items, total, err := search(ctx, reviewedQuery(o.Login, o.Repos, o.Since), "updated", MaxReviewedPRs)
		if err != nil {
			return c, err
		}
		if total > len(items) {
			c.CappedComments = true
		}
		if err := readComments(ctx, o, items, &c); err != nil {
			return c, err
		}
	}
	if o.PRs {
		o.progress(api.TeammateBuild{Stage: api.BuildLooking, Message: "finding their PRs"})
		items, total, err := search(ctx, authoredQuery(o.Login, o.Repos, o.Since), "created", MaxPRs)
		if err != nil {
			return c, err
		}
		c.CappedPRs = total > len(items)
		if err := readPRs(ctx, o, items, &c); err != nil {
			return c, err
		}
	}
	return c, nil
}

// pages reads every page of a list endpoint.
func pages(ctx context.Context, endpoint string, each func([]byte) (int, error)) error {
	for page := 1; ; page++ {
		b, err := get(ctx, endpoint, "per_page="+strconv.Itoa(perPage), "page="+strconv.Itoa(page))
		if err != nil {
			return err
		}
		n, err := each(b)
		if err != nil {
			return err
		}
		if n < perPage {
			return nil
		}
	}
}

type ghUser struct {
	Login string `json:"login"`
}

// prComments reads what login wrote on one PR, since a time: comments on
// lines and review bodies (a request for changes always counts, even with
// no words).
func prComments(ctx context.Context, login, repo string, number int, since time.Time) ([]Comment, error) {
	var out []Comment
	base := fmt.Sprintf("repos/%s/pulls/%d", repo, number)
	err := pages(ctx, base+"/comments", func(b []byte) (int, error) {
		var list []struct {
			User         ghUser `json:"user"`
			HTMLURL      string `json:"html_url"`
			Path         string `json:"path"`
			Line         int    `json:"line"`
			OriginalLine int    `json:"original_line"`
			Body         string `json:"body"`
			CreatedAt    string `json:"created_at"`
		}
		if err := json.Unmarshal(b, &list); err != nil {
			return 0, fmt.Errorf("reading %s comments: %w", base, err)
		}
		for _, x := range list {
			if !strings.EqualFold(x.User.Login, login) || before(x.CreatedAt, since) || strings.TrimSpace(x.Body) == "" {
				continue
			}
			line := x.Line
			if line == 0 {
				line = x.OriginalLine
			}
			out = append(out, Comment{Repo: repo, PR: number, URL: x.HTMLURL, File: x.Path, Line: line,
				Kind: KindComment, Body: x.Body, At: x.CreatedAt})
		}
		return len(list), nil
	})
	if err != nil {
		return nil, err
	}
	err = pages(ctx, base+"/reviews", func(b []byte) (int, error) {
		var list []struct {
			User        ghUser `json:"user"`
			HTMLURL     string `json:"html_url"`
			State       string `json:"state"`
			Body        string `json:"body"`
			SubmittedAt string `json:"submitted_at"`
		}
		if err := json.Unmarshal(b, &list); err != nil {
			return 0, fmt.Errorf("reading %s reviews: %w", base, err)
		}
		for _, x := range list {
			if !strings.EqualFold(x.User.Login, login) || before(x.SubmittedAt, since) {
				continue
			}
			kind := KindReview
			if x.State == "CHANGES_REQUESTED" {
				kind = KindChangesRequested
			} else if strings.TrimSpace(x.Body) == "" {
				continue
			}
			out = append(out, Comment{Repo: repo, PR: number, URL: x.HTMLURL, Kind: kind, Body: x.Body, At: x.SubmittedAt})
		}
		return len(list), nil
	})
	return out, err
}

func before(at string, since time.Time) bool {
	t, err := time.Parse(time.RFC3339, at)
	return err == nil && t.Before(since)
}

// parallel runs fn over items in order, a few at a time, and stops early
// when stop says so after a batch.
func parallel[T any](ctx context.Context, items []searchItem, fn func(searchItem) (T, error), done func(int, T) bool) error {
	for start := 0; start < len(items); start += workers {
		if err := ctx.Err(); err != nil {
			return err
		}
		end := min(start+workers, len(items))
		res := make([]T, end-start)
		errs := make([]error, end-start)
		var wg sync.WaitGroup
		for i := start; i < end; i++ {
			wg.Add(1)
			go func(i int) {
				defer wg.Done()
				res[i-start], errs[i-start] = fn(items[i])
			}(i)
		}
		wg.Wait()
		for i := range res {
			if errs[i] != nil {
				return errs[i]
			}
			if done(start+i, res[i]) {
				return nil
			}
		}
	}
	return nil
}

func readComments(ctx context.Context, o Options, items []searchItem, c *Collected) error {
	total := len(items)
	report := func(n int) {
		o.progress(api.TeammateBuild{Stage: api.BuildComments, Done: n, Total: total,
			Message: fmt.Sprintf("read %d review comments in %d of %d PRs", len(c.Comments), n, total)})
	}
	report(0)
	return parallel(ctx, items, func(it searchItem) ([]Comment, error) {
		return prComments(ctx, o.Login, it.repo(), it.Number, o.Since)
	}, func(i int, got []Comment) bool {
		c.Comments = append(c.Comments, got...)
		report(i + 1)
		if len(c.Comments) >= MaxComments {
			if len(c.Comments) > MaxComments || i+1 < len(items) {
				c.CappedComments = true
			}
			c.Comments = c.Comments[:MaxComments]
			return true
		}
		return false
	})
}

// testFile reports whether a path looks like a test.
func testFile(p string) bool {
	l := strings.ToLower(p)
	base := path.Base(l)
	return strings.Contains(l, "/test/") || strings.Contains(l, "/tests/") || strings.Contains(l, "__tests__/") ||
		strings.HasPrefix(l, "test/") || strings.HasPrefix(l, "tests/") || strings.Contains(l, "/spec/") ||
		strings.HasSuffix(base, "_test.go") || strings.Contains(base, ".test.") || strings.Contains(base, ".spec.") ||
		strings.HasPrefix(base, "test_") || strings.HasSuffix(strings.TrimSuffix(base, path.Ext(base)), "test") ||
		strings.HasSuffix(strings.TrimSuffix(base, path.Ext(base)), "tests")
}

func readPRs(ctx context.Context, o Options, items []searchItem, c *Collected) error {
	total := len(items)
	report := func(n int) {
		o.progress(api.TeammateBuild{Stage: api.BuildPRs, Done: n, Total: total,
			Message: fmt.Sprintf("read %d of %d of their PRs", n, total)})
	}
	report(0)
	return parallel(ctx, items, func(it searchItem) (OwnPR, error) {
		repo := it.repo()
		base := fmt.Sprintf("repos/%s/pulls/%d", repo, it.Number)
		b, err := get(ctx, base)
		if err != nil {
			return OwnPR{}, err
		}
		var pr struct {
			HTMLURL      string `json:"html_url"`
			Title        string `json:"title"`
			Body         string `json:"body"`
			Additions    int    `json:"additions"`
			Deletions    int    `json:"deletions"`
			ChangedFiles int    `json:"changed_files"`
			CreatedAt    string `json:"created_at"`
		}
		if err := json.Unmarshal(b, &pr); err != nil {
			return OwnPR{}, fmt.Errorf("reading %s: %w", base, err)
		}
		p := OwnPR{Repo: repo, Number: it.Number, URL: pr.HTMLURL, Title: pr.Title, Body: pr.Body,
			Additions: pr.Additions, Deletions: pr.Deletions, ChangedFiles: pr.ChangedFiles, At: pr.CreatedAt}
		if p.URL == "" {
			p.URL = it.HTMLURL
		}
		// One page of files is plenty to tell where they work and whether
		// tests changed.
		fb, err := get(ctx, base+"/files", "per_page="+strconv.Itoa(perPage), "page=1")
		if err != nil {
			return OwnPR{}, err
		}
		var files []struct {
			Filename string `json:"filename"`
		}
		if err := json.Unmarshal(fb, &files); err != nil {
			return OwnPR{}, fmt.Errorf("reading %s files: %w", base, err)
		}
		for _, f := range files {
			p.Files = append(p.Files, f.Filename)
			if testFile(f.Filename) {
				p.Tests = true
			}
		}
		return p, nil
	}, func(i int, p OwnPR) bool {
		c.PRs = append(c.PRs, p)
		report(i + 1)
		return false
	})
}

// Areas are the directories, two levels deep, their comments and PR files
// fall in most, per repo: computed here, not by the model.
func Areas(c Collected, max int) []api.ProfileArea {
	type key struct{ repo, dir string }
	n := map[key]int{}
	add := func(repo, file string) {
		if d := areaDir(file); d != "" {
			n[key{repo, d}]++
		}
	}
	for _, x := range c.Comments {
		if x.File != "" {
			add(x.Repo, x.File)
		}
	}
	for _, p := range c.PRs {
		for _, f := range p.Files {
			add(p.Repo, f)
		}
	}
	out := make([]api.ProfileArea, 0, len(n))
	for k, v := range n {
		out = append(out, api.ProfileArea{Repo: k.repo, Path: k.dir, Count: v})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Count != out[j].Count {
			return out[i].Count > out[j].Count
		}
		return out[i].Repo+out[i].Path < out[j].Repo+out[j].Path
	})
	if len(out) > max {
		out = out[:max]
	}
	return out
}

// areaDir is a file's directory, at most two levels deep, with a slash:
// "billing/webhooks/" for billing/webhooks/retry/send.go. A file at the
// top has none.
func areaDir(file string) string {
	dir := path.Dir(strings.TrimPrefix(file, "/"))
	if dir == "." || dir == "/" || dir == "" {
		return ""
	}
	parts := strings.Split(dir, "/")
	if len(parts) > 2 {
		parts = parts[:2]
	}
	return strings.Join(parts, "/") + "/"
}

// CappedText says what was capped, for the profile: "the 400 most recent
// review comments and 60 most recent PRs".
func CappedText(c Collected) string {
	var parts []string
	if c.CappedComments {
		parts = append(parts, fmt.Sprintf("the %d most recent review comments", len(c.Comments)))
	}
	if c.CappedPRs {
		parts = append(parts, fmt.Sprintf("the %d most recent PRs", len(c.PRs)))
	}
	return strings.Join(parts, " and ")
}

// maxAvatar is the most an avatar image may take.
const maxAvatar = 2 << 20

// FetchAvatar downloads someone's GitHub avatar. Tests replace it.
var FetchAvatar = func(ctx context.Context, url string) ([]byte, error) {
	if !strings.HasPrefix(url, "https://") {
		return nil, fmt.Errorf("not an https avatar: %q", url)
	}
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("avatar: %s", resp.Status)
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, maxAvatar+1))
	if err != nil {
		return nil, err
	}
	if len(b) > maxAvatar {
		return nil, errors.New("avatar is too big")
	}
	return b, nil
}
