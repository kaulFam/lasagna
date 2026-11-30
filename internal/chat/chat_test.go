package chat_test

import (
	"bytes"
	"encoding/json"
	"flag"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/vaibhavkaul/lasagna/internal/api"
	"github.com/vaibhavkaul/lasagna/internal/chat"
)

var update = flag.Bool("update", false, "rewrite the golden files")

// Each testdata/*.jsonl is a real transcript, trimmed and anonymised, and
// its .golden.json the items it reads as.
func TestParseGolden(t *testing.T) {
	files, _ := filepath.Glob("testdata/*.jsonl")
	if len(files) == 0 {
		t.Fatal("no transcripts in testdata")
	}
	for _, f := range files {
		t.Run(filepath.Base(f), func(t *testing.T) {
			in, err := os.Open(f)
			if err != nil {
				t.Fatal(err)
			}
			defer in.Close()
			got, _ := json.MarshalIndent(chat.Parse(in), "", "  ")
			got = append(got, '\n')
			golden := strings.TrimSuffix(f, ".jsonl") + ".golden.json"
			if *update {
				if err := os.WriteFile(golden, got, 0o644); err != nil {
					t.Fatal(err)
				}
			}
			want, err := os.ReadFile(golden)
			if err != nil {
				t.Fatal(err)
			}
			if !bytes.Equal(got, want) {
				t.Fatalf("items differ from %s (go test ./internal/chat -update rewrites it):\n%s", golden, got)
			}
		})
	}
}

// Fed a line at a time, the parser reads what Parse does, and Changed
// gives each new or changed item once.
func TestParserIncremental(t *testing.T) {
	data, err := os.ReadFile("testdata/session.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	p := chat.NewParser()
	seen := map[string]api.ChatItem{}
	var order []string
	for _, l := range bytes.Split(data, []byte("\n")) {
		p.Line(l)
		for _, it := range p.Changed() {
			if _, ok := seen[it.ID]; !ok {
				order = append(order, it.ID)
			}
			seen[it.ID] = it
		}
	}
	if len(p.Changed()) != 0 {
		t.Fatal("Changed repeated items")
	}
	whole := chat.Parse(bytes.NewReader(data))
	if len(whole) != len(order) {
		t.Fatalf("%d items fed a line at a time, %d at once", len(order), len(whole))
	}
	for i, it := range whole {
		a, _ := json.Marshal(it)
		b, _ := json.Marshal(seen[order[i]])
		if order[i] != it.ID || !bytes.Equal(a, b) {
			t.Fatalf("item %d: %s, then %s", i, b, a)
		}
	}
}

func TestParserSkipsWhatIsntChat(t *testing.T) {
	lines := []string{
		`not json`,
		`{"type":"user","uuid":"u0","timestamp":"2026-12-01T10:00:00Z","isMeta":true,"message":{"role":"user","content":"<local-command-caveat>x</local-command-caveat>"}}`,
		`{"type":"user","uuid":"u1","timestamp":"2026-12-01T10:00:00Z","message":{"role":"user","content":"<local-command-stdout>ok</local-command-stdout>"}}`,
		`{"type":"user","uuid":"u2","timestamp":"2026-12-01T10:00:01Z","message":{"role":"user","content":"<command-name>/model</command-name>\n<command-message>model</command-message>\n<command-args>opus</command-args>"}}`,
		`{"type":"system","subtype":"turn_duration","uuid":"s1","timestamp":"2026-12-01T10:00:02Z"}`,
		`{"type":"something-new","uuid":"n1","timestamp":"2026-12-01T10:00:03Z"}`,
		`{"type":"user","uuid":"u3","timestamp":"2026-12-01T10:00:04Z","message":{"role":"user","content":[{"type":"text","text":"[Request interrupted by user]"}]}}`,
		`{"type":"assistant","uuid":"a1","timestamp":"2026-12-01T10:00:05Z","isSidechain":true,"message":{"role":"assistant","content":[{"type":"text","text":"a subagent's words"}]}}`,
	}
	p := chat.NewParser()
	for _, l := range lines {
		p.Line([]byte(l))
	}
	got, _ := json.Marshal(p.Items())
	want := `[{"id":"u2","kind":"user","at":"2026-12-01T10:00:01Z","text":"/model opus"},{"id":"u3","kind":"note","at":"2026-12-01T10:00:04Z","text":"Interrupted"}]`
	if string(got) != want {
		t.Fatalf("items:\n%s\nwant\n%s", got, want)
	}
}

func TestSummary(t *testing.T) {
	long := strings.Repeat("x", 200)
	for _, c := range []struct{ tool, input, want string }{
		{"Bash", `{"command":"gh pr view 21491\n  --json state","description":"Check"}`, "gh pr view 21491 --json state"},
		{"Edit", `{"file_path":"/w/a.go","old_string":"x","new_string":"y"}`, "/w/a.go"},
		{"Write", `{"file_path":"/w/b.go","content":"x"}`, "/w/b.go"},
		{"Read", `{"file_path":"/w/c.go"}`, "/w/c.go"},
		{"Grep", `{"pattern":"func Parse","path":"/w"}`, "func Parse"},
		{"Glob", `{"pattern":"**/*.go"}`, "**/*.go"},
		{"Agent", `{"description":"Read the log","prompt":"long"}`, "Read the log"},
		{"mcp__x__search", `{"query":"failures"}`, "failures"},
		{"Other", `{"b":"second","a":"first"}`, "first"},
		{"Bash", `{"command":"` + long + `"}`, strings.Repeat("x", 119) + "…"},
	} {
		if got := chat.Summary(c.tool, json.RawMessage(c.input)); got != c.want {
			t.Errorf("Summary(%s, %s) = %q, want %q", c.tool, c.input, got, c.want)
		}
	}
}

func TestCapped(t *testing.T) {
	it := chat.Capped(api.ChatItem{ID: "x", Kind: api.ChatAssistant, Markdown: strings.Repeat("é", api.MaxChatItem)})
	b, _ := json.Marshal(it)
	if !it.Truncated || len(b) > api.MaxChatItem || !json.Valid(b) {
		t.Fatalf("capped to %d bytes, truncated %v", len(b), it.Truncated)
	}
	calls := make([]api.ChatCall, 2000)
	for i := range calls {
		calls[i] = api.ChatCall{Tool: "Bash", Summary: strings.Repeat("y", 100)}
	}
	it = chat.Capped(api.ChatItem{ID: "g", Kind: api.ChatTools, Calls: calls})
	b, _ = json.Marshal(it)
	if !it.Truncated || len(b) > api.MaxChatItem || len(it.Calls) == 0 {
		t.Fatalf("group capped to %d bytes, %d calls", len(b), len(it.Calls))
	}
	small := api.ChatItem{ID: "s", Kind: api.ChatUser, Text: "hi"}
	if chat.Capped(small).Truncated {
		t.Fatal("a small item was cut")
	}
}

func TestPage(t *testing.T) {
	var items []api.ChatItem
	for _, id := range []string{"a", "b", "c", "d", "e"} {
		items = append(items, api.ChatItem{ID: id, Kind: api.ChatNote})
	}
	ids := func(p api.ChatPage) string {
		var s []string
		for _, it := range p.Items {
			s = append(s, it.ID)
		}
		return strings.Join(s, "") + "|" + p.Cursor
	}
	for _, c := range []struct {
		after string
		limit int
		want  string
	}{
		{"", 2, "de|d"},
		{"d", 2, "bc|b"},
		{"b", 2, "a|"},
		{"", 200, "abcde|"},
		{"a", 2, "|"},
	} {
		if got := ids(chat.Page(items, c.after, c.limit)); got != c.want {
			t.Errorf("Page(after %q, %d) = %s, want %s", c.after, c.limit, got, c.want)
		}
	}
}
