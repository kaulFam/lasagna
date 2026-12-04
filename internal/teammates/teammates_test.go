package teammates

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/vaibhavkaul/lasagna/internal/api"
)

// fakeGH serves canned GitHub answers by endpoint and page, and records
// the searches it was asked.
type fakeGH struct {
	searches []string
	// reviewed and authored are how many PRs each search finds.
	reviewed, authored int
	// perPR is how many comments by the person each reviewed PR has.
	perPR int
}

func field(args []string, key string) string {
	for i, a := range args {
		if a == "-f" && i+1 < len(args) && strings.HasPrefix(args[i+1], key+"=") {
			return strings.TrimPrefix(args[i+1], key+"=")
		}
	}
	return ""
}

func (f *fakeGH) run(_ context.Context, args ...string) ([]byte, error) {
	endpoint := args[3]
	page := 1
	fmt.Sscanf(field(args, "page"), "%d", &page)
	switch {
	case endpoint == "users/dortiz":
		return []byte(`{"login":"dortiz","name":"Dana Ortiz","avatar_url":"https://avatars.example/u/1"}`), nil
	case endpoint == "search/issues":
		q := field(args, "q")
		f.searches = append(f.searches, q)
		n := f.reviewed
		if strings.Contains(q, "author:dortiz created") {
			n = f.authored
		}
		var items []map[string]any
		for i := (page - 1) * 100; i < min(page*100, n); i++ {
			items = append(items, map[string]any{"number": i + 1, "repository_url": "https://api.github.com/repos/acme/api",
				"html_url": fmt.Sprintf("https://github.com/acme/api/pull/%d", i+1)})
		}
		b, _ := json.Marshal(map[string]any{"total_count": n, "items": items})
		return b, nil
	case strings.HasSuffix(endpoint, "/comments"):
		var pr int
		fmt.Sscanf(endpoint, "repos/acme/api/pulls/%d/comments", &pr)
		var list []map[string]any
		if page == 1 {
			// A full page: 100 by someone else, so a second page is read.
			for i := 0; i < 100; i++ {
				list = append(list, map[string]any{"user": map[string]any{"login": "pshah"}, "body": "nit", "created_at": "2026-11-01T00:00:00Z"})
			}
		} else {
			for i := 0; i < f.perPR; i++ {
				list = append(list, map[string]any{"user": map[string]any{"login": "dortiz"}, "path": "billing/webhooks/send.go", "line": 10 + i,
					"body": "Log this error path.", "created_at": "2026-11-02T00:00:00Z",
					"html_url": fmt.Sprintf("https://github.com/acme/api/pull/%d#discussion_r%d", pr, i)})
			}
			// Too old for the range: left out.
			list = append(list, map[string]any{"user": map[string]any{"login": "dortiz"}, "body": "old", "created_at": "2020-01-01T00:00:00Z",
				"html_url": "https://github.com/acme/api/pull/1#old"})
		}
		b, _ := json.Marshal(list)
		return b, nil
	case strings.HasSuffix(endpoint, "/reviews"):
		var pr int
		fmt.Sscanf(endpoint, "repos/acme/api/pulls/%d/reviews", &pr)
		b, _ := json.Marshal([]map[string]any{{"user": map[string]any{"login": "dortiz"}, "state": "CHANGES_REQUESTED", "body": "",
			"submitted_at": "2026-11-02T00:00:00Z", "html_url": fmt.Sprintf("https://github.com/acme/api/pull/%d#pullrequestreview-1", pr)}})
		return b, nil
	case strings.HasSuffix(endpoint, "/files"):
		return []byte(`[{"filename":"billing/invoice.go"},{"filename":"billing/invoice_test.go"}]`), nil
	case strings.HasPrefix(endpoint, "repos/acme/api/pulls/"):
		return []byte(`{"title":"Retry webhooks","body":"What changed, how it was tested.","additions":120,"deletions":30,"changed_files":2,"created_at":"2026-11-03T00:00:00Z"}`), nil
	}
	return nil, fmt.Errorf("fake gh: no answer for %v", args)
}

func useGH(t *testing.T, f *fakeGH) {
	t.Helper()
	old := GH
	GH = f.run
	t.Cleanup(func() { GH = old })
}

func TestCollectPagesFiltersAndCaps(t *testing.T) {
	f := &fakeGH{reviewed: 150, authored: 2, perPR: 2}
	useGH(t, f)
	since := time.Date(2026, 6, 4, 0, 0, 0, 0, time.UTC)
	c, err := Collect(context.Background(), Options{Login: "dortiz", Repos: []string{"acme/api", "acme/billing-service"},
		Since: since, Comments: true, PRs: true})
	if err != nil {
		t.Fatal(err)
	}
	// Each reviewed PR: 2 comments from page 2 of its comments (page 1 is
	// someone else's) and its request for changes, never the old one.
	if len(c.Comments) != MaxComments || !c.CappedComments {
		t.Fatalf("comments = %d capped %v, want %d capped", len(c.Comments), c.CappedComments, MaxComments)
	}
	for _, x := range c.Comments {
		if x.Body == "old" {
			t.Fatal("a comment from before the range was kept")
		}
	}
	if len(c.PRs) != 2 || c.CappedPRs || !c.PRs[0].Tests || c.PRs[0].Additions != 120 {
		t.Fatalf("PRs = %+v", c.PRs)
	}
	want := "repo:acme/api repo:acme/billing-service is:pr reviewed-by:dortiz -author:dortiz updated:>=2026-06-04"
	if f.searches[0] != want {
		t.Fatalf("search = %q, want %q", f.searches[0], want)
	}
	if !strings.Contains(f.searches[len(f.searches)-1], "author:dortiz created:>=2026-06-04") {
		t.Fatalf("PR search = %q", f.searches[len(f.searches)-1])
	}
	if got := CappedText(c); got != "the 400 most recent review comments" {
		t.Fatalf("capped = %q", got)
	}
	areas := Areas(c, 8)
	if len(areas) == 0 || areas[0].Path != "billing/webhooks/" || areas[0].Repo != "acme/api" {
		t.Fatalf("areas = %+v", areas)
	}
}

// fakeClaude puts a claude on PATH that prints answer as Claude Code's
// JSON envelope, and returns where it keeps its stdin.
func fakeClaude(t *testing.T, answer any) string {
	t.Helper()
	dir := t.TempDir()
	b, _ := json.Marshal(answer)
	env, _ := json.Marshal(map[string]any{"result": "", "structured_output": json.RawMessage(b)})
	if err := os.WriteFile(filepath.Join(dir, "answer.json"), env, 0o600); err != nil {
		t.Fatal(err)
	}
	stdin := filepath.Join(dir, "stdin.txt")
	script := fmt.Sprintf("#!/bin/sh\ncat > %q\ncat %q\n", stdin, filepath.Join(dir, "answer.json"))
	if err := os.WriteFile(filepath.Join(dir, "claude"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	return stdin
}

func TestSummarizeDropsInventedEvidence(t *testing.T) {
	c := Collected{Comments: []Comment{
		{Repo: "acme/api", PR: 1, URL: "https://github.com/acme/api/pull/1#r1", Kind: KindComment, Body: "Log this."},
		{Repo: "acme/api", PR: 2, URL: "https://github.com/acme/api/pull/2#r2", Kind: KindChangesRequested, Body: "Cap the retries."},
	}}
	fakeClaude(t, map[string]any{
		"asks": []map[string]any{
			{"text": "Log every new error path", "count": 5, "evidence": []string{"https://github.com/acme/api/pull/1#r1", "https://github.com/acme/api/pull/9#made-up"}},
			{"text": "Invented ask", "count": 3, "evidence": []string{"https://github.com/acme/api/pull/7#nope"}},
		},
		"style":  []map[string]any{{"text": "Small, single-purpose PRs"}},
		"blocks": []map[string]any{{"text": "Retries without a cap", "count": 1, "evidence": []string{"https://github.com/acme/api/pull/2#r2"}}},
	})
	asks, style, blocks, err := Summarize(context.Background(), "Dana Ortiz", c)
	if err != nil {
		t.Fatal(err)
	}
	if len(asks) != 1 || asks[0].Text != "Log every new error path" || len(asks[0].Evidence) != 1 || asks[0].Count != 5 {
		t.Fatalf("asks = %+v", asks)
	}
	if len(style) != 1 || len(blocks) != 1 || blocks[0].Evidence[0] != "https://github.com/acme/api/pull/2#r2" {
		t.Fatalf("style = %+v blocks = %+v", style, blocks)
	}
}

func TestEditsSurviveRefresh(t *testing.T) {
	dir := t.TempDir()
	now := time.Now()
	built := func(lines ...string) api.Teammate {
		p := api.Teammate{Login: "dortiz", Name: "Dana Ortiz", Repos: []string{"acme/api"}, Since: Since6m, Updated: now.Unix()}
		for _, l := range lines {
			p.Asks = append(p.Asks, api.ProfileLine{ID: LineID(api.SectionAsks, l), Text: l, Count: 2})
		}
		return p
	}
	if err := Save(dir, File{Profile: built("Log every new error path", "Name things for what they do", "Tests for the unhappy path")}); err != nil {
		t.Fatal(err)
	}
	edit := func(e api.ProfileEdit) {
		t.Helper()
		if _, err := Update(dir, "dortiz", func(f *File) error { _, err := ApplyEdit(f, e, now); return err }); err != nil {
			t.Fatal(err)
		}
	}
	edit(api.ProfileEdit{Section: api.SectionAsks, ID: LineID(api.SectionAsks, "Log every new error path"), Text: "Log every new error path, with the invoice id"})
	edit(api.ProfileEdit{Section: api.SectionAsks, ID: LineID(api.SectionAsks, "Tests for the unhappy path"), Delete: true})
	edit(api.ProfileEdit{Section: api.SectionAsks, Text: "Say what support will notice"})

	// A refresh rewrites what was built: one line kept, one gone, one back.
	if _, err := Update(dir, "dortiz", func(f *File) error {
		f.Profile = built("Name things for what they do", "Tests for the unhappy path")
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	f, _ := Load(dir, "dortiz")
	var got []string
	for _, l := range Merged(f).Asks {
		got = append(got, fmt.Sprintf("%s|%v", l.Text, l.Mine))
	}
	want := []string{"Name things for what they do|false", "Log every new error path, with the invoice id|true", "Say what support will notice|true"}
	if strings.Join(got, ";") != strings.Join(want, ";") {
		t.Fatalf("asks = %v, want %v", got, want)
	}
	md, _ := os.ReadFile(filepath.Join(dir, "dortiz.md"))
	if !strings.HasPrefix(string(md), "---\nlogin: dortiz\n") || !strings.Contains(string(md), "Say what support will notice (your edit)") {
		t.Fatalf("markdown:\n%s", md)
	}
}

func dana() api.Teammate {
	return api.Teammate{Login: "dortiz", Name: "Dana Ortiz",
		Asks:   []api.ProfileLine{{ID: "a-1", Text: "Log every new error path"}, {ID: "a-2", Text: "Small, single-purpose PRs"}},
		Style:  []api.ProfileLine{{ID: "s-1", Text: "A test per branch"}},
		Blocks: []api.ProfileLine{{ID: "b-1", Text: "Retries without a cap or backoff"}},
		Areas:  []api.ProfileArea{{Repo: "acme/billing-service", Path: "billing/", Count: 12}}}
}

func TestTakeParsingAndFixMessage(t *testing.T) {
	in := TakeInput{Stage: api.TakePR, Files: map[string]bool{"billing/retry.go": true}, PR: 815,
		Theirs: []Comment{{URL: "https://github.com/acme/billing-service/pull/815#r9", File: "billing/retry.go", Body: "Cap this?"}}}
	raw := []byte(`{"findings":[
		{"file":"billing/retry.go","line":42,"say":"Log the failure before retrying.","from":"a-1"},
		{"file":"billing/other.go","line":3,"say":"Not in the diff.","from":"a-1"},
		{"file":"billing/retry.go","line":50,"say":"No such profile line.","from":"a-9"},
		{"file":"billing/retry.go","line":60,"say":"Cap the retries.","from":"[b-1]"}],
		"explains":[{"url":"https://github.com/acme/billing-service/pull/815#r9","means":"She wants a max attempts and backoff."},
		{"url":"https://github.com/acme/billing-service/pull/815#invented","means":"x"}]}`)
	got, explains, err := ParseTake(raw, dana(), in)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0].ID != "f1" || got[1].From != "b-1" || got[1].FromText != "Retries without a cap or backoff" {
		t.Fatalf("findings = %+v", got)
	}
	if len(explains) != 1 || explains[0].Comment != "Cap this?" {
		t.Fatalf("explains = %+v", explains)
	}
	msg := FixMessage(dana(), api.TakePR, Picked(got, []string{"f2"}))
	want := "Dana Ortiz (@dortiz) would likely say these about this work's changes. Fix the ones that hold up, then tell me briefly what you changed and what you left and why.\n" +
		"1. billing/retry.go:60: Cap the retries. (from their profile: \"Retries without a cap or backoff\")"
	if msg != want {
		t.Fatalf("message:\n%s\nwant:\n%s", msg, want)
	}
	// On a plan, findings have no place and the agent is asked to plan.
	plan, _, _ := ParseTake([]byte(`{"findings":[{"file":"x.go","line":3,"say":"What happens when the provider is down?","from":"b-1"}],"explains":[]}`), dana(), TakeInput{Stage: api.TakePlan})
	if len(plan) != 1 || plan[0].File != "" || plan[0].Line != 0 {
		t.Fatalf("plan findings = %+v", plan)
	}
	if m := FixMessage(dana(), api.TakePlan, plan); !strings.Contains(m, "about the plan") || !strings.Contains(m, "1. What happens when the provider is down?") {
		t.Fatalf("plan message: %s", m)
	}
}

func TestPickStageAndMessage(t *testing.T) {
	pr := &api.PR{Number: 815}
	cases := []struct {
		msg   string
		files int
		pr    *api.PR
		want  string
	}{
		{"", 0, nil, api.TakePlan},
		{"", 0, pr, api.TakePlan},
		{"", 3, nil, api.TakeChanges},
		{"", 3, pr, api.TakePR},
		{"Plan: 1. add a retry table", 3, pr, api.TakeMessage},
	}
	for _, c := range cases {
		if got := PickStage(c.msg, c.files, c.pr); got != c.want {
			t.Errorf("PickStage(%q, %d, %v) = %s, want %s", c.msg, c.files, c.pr != nil, got, c.want)
		}
	}
	// A message from the chat's menu is what the take reads, as the plan.
	in := TakeInput{Stage: api.TakeMessage, Plan: "Plan: 1. add a retry table"}
	if TakeText(in) != "The plan:\nPlan: 1. add a retry table" || !strings.Contains(TakePrompt(dana(), in), "concerns and questions") {
		t.Fatalf("message take: %q", TakeText(in))
	}
	items := []api.ChatItem{
		{Kind: api.ChatAssistant, Markdown: "Here's the plan:\n1. a\n2. b"},
		{Kind: api.ChatUser, Text: "ok"},
		{Kind: api.ChatAssistant, Markdown: "Done, tests pass."},
	}
	if PlanFrom(items) != "Here's the plan:\n1. a\n2. b" {
		t.Fatalf("plan = %q", PlanFrom(items))
	}
}

func TestSuggestAndClaudeSection(t *testing.T) {
	priya := api.Teammate{Login: "pshah", Name: "Priya Shah", Asks: []api.ProfileLine{{ID: "a-1", Text: "Names over comments"}},
		Areas: []api.ProfileArea{{Repo: "acme/api", Path: "export/", Count: 30}}}
	tms := []api.Teammate{dana(), priya}
	got := Suggest(tms, []Changed{{Repo: "acme/billing-service", Paths: []string{"billing/retry.go", "README.md"}}})
	if len(got) != 1 || got[0].Login != "dortiz" || got[0].Why != "owns billing/" {
		t.Fatalf("suggested = %+v", got)
	}
	r := Reviewers(tms, got, nil, map[string]string{"pshah": "added"})
	if len(r.Reviewers) != 2 || r.Reviewers[1].Why != "you added" {
		t.Fatalf("reviewers = %+v", r)
	}
	if off := Reviewers(tms, got, nil, map[string]string{"dortiz": "removed"}); len(off.Reviewers) != 0 {
		t.Fatalf("removed reviewer still shown: %+v", off)
	}
	md := ClaudeSection(tms, r)
	want := "## Who will review this\n\n" +
		"These teammates will likely review this work. Plan and write it the way they'd want. Don't name them in code, commits or PRs.\n\n" +
		"- Dana Ortiz (@dortiz)\n" +
		"  - Asks for: Log every new error path; Small, single-purpose PRs.\n" +
		"  - Writes: A test per branch.\n" +
		"  - Has blocked PRs for: Retries without a cap or backoff.\n" +
		"- Priya Shah (@pshah)\n" +
		"  - Asks for: Names over comments.\n"
	if md != want {
		t.Fatalf("section:\n%s\nwant:\n%s", md, want)
	}
}
