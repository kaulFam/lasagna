package chat

import (
	"encoding/json"
	"regexp"
	"strings"
	"time"

	"github.com/vaibhavkaul/lasagna/internal/api"
)

// A brigade run in the transcript: the agent hands a task to a helper
// (another model in its own CLI) with brigade's MCP tools, `run` then
// `wait`, or with `brigade run` and `brigade wait` in Bash. The call that
// started it carries the run as its Helper, which the wait's result ends.

// MaxHelperReply is the most of a helper's reply a chat item carries.
const MaxHelperReply = 4000

// The MCP tools, as Claude Code names a server's tools: mcp__brigade__run.
const (
	brigadeRun  = "mcp__brigade__run"
	brigadeWait = "mcp__brigade__wait"
)

var (
	bashBrigadeRun  = regexp.MustCompile(`(?m)^\s*brigade\s+run\s+([A-Za-z0-9_.:-]+)`)
	bashBrigadeWait = regexp.MustCompile(`(?m)^\s*brigade\s+wait\s+([A-Za-z0-9_.:-]+)`)
	provenance      = regexp.MustCompile(`(?m)^\[brigade\].*$\n?`)
)

// helperStart is the run a call starts, if it starts one.
func helperStart(tool string, input json.RawMessage) *api.ChatHelper {
	switch tool {
	case brigadeRun:
		var in struct {
			Agent string `json:"agent"`
			Task  string `json:"task"`
		}
		if json.Unmarshal(input, &in) != nil || in.Agent == "" {
			return nil
		}
		return &api.ChatHelper{Name: in.Agent, Task: cut(strings.TrimSpace(in.Task), 300), Running: true}
	case "Bash":
		cmd := bashCommand(input)
		m := bashBrigadeRun.FindStringSubmatch(cmd)
		if m == nil {
			return nil
		}
		return &api.ChatHelper{Name: m[1], Task: cut(heredoc(cmd), 300), Running: true}
	}
	return nil
}

// helperWait is the run a call waits on, if it waits on one.
func helperWait(tool string, input json.RawMessage) string {
	switch tool {
	case brigadeWait:
		var in struct {
			Run string `json:"run"`
		}
		_ = json.Unmarshal(input, &in)
		return in.Run
	case "Bash":
		if m := bashBrigadeWait.FindStringSubmatch(bashCommand(input)); m != nil {
			return m[1]
		}
	}
	return ""
}

func bashCommand(input json.RawMessage) string {
	var in struct {
		Command string `json:"command"`
	}
	_ = json.Unmarshal(input, &in)
	return in.Command
}

// heredoc is the task a `brigade run ... <<'X'` gives on stdin.
func heredoc(cmd string) string {
	i := strings.Index(cmd, "<<")
	if i < 0 {
		return ""
	}
	rest := cmd[i:]
	nl := strings.IndexByte(rest, '\n')
	if nl < 0 {
		return ""
	}
	marker := strings.Trim(strings.TrimSpace(strings.TrimPrefix(rest[:nl], "<<")), `'"-`)
	body := rest[nl+1:]
	if j := strings.LastIndex(body, "\n"+marker); j >= 0 {
		body = body[:j]
	}
	return strings.TrimSpace(body)
}

// runView is what brigade's run and wait tools return: the run, and its
// state when it ended (status done with a message, failed with an error).
type runView struct {
	Run struct {
		ID      string `json:"id"`
		Agent   string `json:"agent"`
		Harness string `json:"harness"`
		Model   string `json:"model"`
	} `json:"run"`
	Status  string `json:"status"`
	Message string `json:"message"`
	Error   string `json:"error"`
}

// helperResult reads the result of a call that started a run, or waited
// on one.
func (p *Parser) helperResult(ref callRef, b block, at time.Time) {
	c := &ref.e.item.Calls[ref.n]
	text := resultText(b.Content)
	var view runView
	isJSON := json.Unmarshal([]byte(text), &view) == nil && view.Run.ID != ""
	if h := c.Helper; h != nil {
		switch {
		case isJSON:
			h.Run, h.Harness, h.Model = view.Run.ID, view.Run.Harness, view.Run.Model
			p.helpers[h.Run] = ref
			p.endHelper(h, c.At, view, at)
		case b.IsError:
			h.Running, h.Status, h.Reply = false, "failed", cut(strings.TrimSpace(text), MaxHelperReply)
		default:
			// Bash: a detached run prints its id (the line's fourth word);
			// one that waited prints its reply and its [brigade] lines.
			lines := strings.Split(strings.TrimSpace(text), "\n")
			if f := strings.Fields(lines[0]); len(lines) == 1 && !strings.Contains(text, "[brigade]") && len(f) >= 4 {
				h.Run = f[3]
				p.helpers[h.Run] = ref
			} else {
				h.Running, h.Status = false, "done"
				h.Reply = cut(strings.TrimSpace(provenance.ReplaceAllString(text, "")), MaxHelperReply)
				h.TookMS = took(c.At, at)
			}
		}
	}
	run := p.waits[b.ToolUseID]
	if run == "" {
		return
	}
	started, ok := p.helpers[run]
	if !ok {
		return
	}
	sc := &started.e.item.Calls[started.n]
	if isJSON {
		p.endHelper(sc.Helper, sc.At, view, at)
	} else if !b.IsError && !strings.Contains(text, "still running") {
		h := sc.Helper
		h.Running, h.Status = false, "done"
		h.Reply = cut(strings.TrimSpace(provenance.ReplaceAllString(text, "")), MaxHelperReply)
		h.TookMS = took(sc.At, at)
	}
	p.changed[started.e] = true
}

// endHelper ends a run whose view says it ended.
func (p *Parser) endHelper(h *api.ChatHelper, began string, view runView, at time.Time) {
	switch view.Status {
	case "done", "failed", "limited", "cancelled":
	default:
		return
	}
	h.Running, h.Status = false, view.Status
	reply := view.Message
	if reply == "" {
		reply = view.Error
	}
	h.Reply = cut(strings.TrimSpace(reply), MaxHelperReply)
	h.TookMS = took(began, at)
}

func took(began string, at time.Time) int64 {
	t, err := time.Parse(time.RFC3339Nano, began)
	if err != nil || at.IsZero() || at.Before(t) {
		return 0
	}
	return at.Sub(t).Milliseconds()
}

// resultText is a tool result's text: the string, or its text blocks
// joined.
func resultText(content json.RawMessage) string {
	var s string
	if json.Unmarshal(content, &s) == nil {
		return s
	}
	var blocks []struct {
		Type string `json:"type"`
		Text string `json:"text"`
	}
	if json.Unmarshal(content, &blocks) != nil {
		return ""
	}
	var parts []string
	for _, b := range blocks {
		if b.Type == "text" {
			parts = append(parts, b.Text)
		}
	}
	return strings.Join(parts, "\n")
}
