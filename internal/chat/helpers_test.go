package chat_test

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/vaibhavkaul/lasagna/internal/api"
	"github.com/vaibhavkaul/lasagna/internal/chat"
)

// tl builds one made-up transcript line.
func tl(t *testing.T, typ, uuid, at string, content any) string {
	t.Helper()
	b, err := json.Marshal(map[string]any{"type": typ, "uuid": uuid, "timestamp": at,
		"message": map[string]any{"role": typ, "content": content}})
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func use(id, name string, input any) map[string]any {
	return map[string]any{"type": "tool_use", "id": id, "name": name, "input": input}
}

func result(id string, content any) map[string]any {
	return map[string]any{"type": "tool_result", "tool_use_id": id, "content": content}
}

func helperOf(t *testing.T, items []api.ChatItem) *api.ChatHelper {
	t.Helper()
	for _, it := range items {
		for _, c := range it.Calls {
			if c.Helper != nil {
				return c.Helper
			}
		}
	}
	t.Fatal("no helper run in the chat")
	return nil
}

// A helper run through brigade's MCP tools, and one through `brigade run`
// in Bash, each show on the call that started it: running until the reply
// comes, then done with the reply, minus brigade's provenance lines.
func TestHelperRuns(t *testing.T) {
	started := `{"run":{"id":"r-7f3a","agent":"sol","account":"codex","harness":"codex","model":"gpt-6.2-sol"},"status":"running","cursor":"12"}`
	done := `{"run":{"id":"r-7f3a","agent":"sol","account":"codex","harness":"codex","model":"gpt-6.2-sol"},"status":"done","message":"The retry loop never backs off; cap it at an hour."}`
	mcp := []string{
		tl(t, "assistant", "a1", "2026-12-01T10:00:00Z", []any{use("t1", "mcp__brigade__run",
			map[string]any{"agent": "sol", "task": "Review the invoice retry change"})}),
		tl(t, "user", "u1", "2026-12-01T10:00:01Z", []any{result("t1", []any{map[string]any{"type": "text", "text": started}})}),
		tl(t, "assistant", "a2", "2026-12-01T10:00:02Z", []any{use("t2", "mcp__brigade__wait", map[string]any{"run": "r-7f3a"})}),
	}
	p := chat.NewParser()
	for _, l := range mcp {
		p.Line([]byte(l))
	}
	h := helperOf(t, p.Items())
	if !h.Running || h.Name != "sol" || h.Harness != "codex" || h.Model != "gpt-6.2-sol" || h.Task != "Review the invoice retry change" {
		t.Fatalf("while it runs: %+v", h)
	}
	p.Line([]byte(tl(t, "user", "u2", "2026-12-01T10:02:10Z", []any{result("t2", done)})))
	h = helperOf(t, p.Items())
	if h.Running || h.Status != "done" || h.Reply != "The retry loop never backs off; cap it at an hour." || h.TookMS != 130000 {
		t.Fatalf("once done: %+v", h)
	}

	bash := []string{
		tl(t, "assistant", "b1", "2026-12-01T11:00:00Z", []any{use("s1", "Bash",
			map[string]any{"command": "brigade run neon <<'BRIGADE_TASK'\nFind how other billing services cap retries\nBRIGADE_TASK"})}),
		tl(t, "user", "v1", "2026-12-01T11:01:00Z", []any{result("s1",
			"Most cap at an hour with jitter.\n[brigade] neon ran in Antigravity (gemini-4-neon)\n[brigade] continue it with: --account agy --resume s-1 --cwd /tmp/x\n")}),
	}
	p = chat.NewParser()
	for _, l := range bash {
		p.Line([]byte(l))
	}
	h = helperOf(t, p.Items())
	if h.Running || h.Name != "neon" || h.Task != "Find how other billing services cap retries" ||
		h.Reply != "Most cap at an hour with jitter." || h.TookMS != 60000 || strings.Contains(h.Reply, "[brigade]") {
		t.Fatalf("a Bash run: %+v", h)
	}
}
