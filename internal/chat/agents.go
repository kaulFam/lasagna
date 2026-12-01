package chat

import (
	"bufio"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/vaibhavkaul/lasagna/internal/api"
)

// Agents reads the subagents of one transcript as they run. Claude Code
// keeps each subagent's own transcript next to its session's, in
// <session>/subagents/agent-<id>.jsonl, with an agent-<id>.meta.json that
// names the Task or Agent call that started it.
type Agents struct {
	files map[string]*agentFile
}

type agentFile struct {
	off     int64
	rest    []byte
	p       *Parser
	size    int64
	metaMod time.Time
	meta    agentMeta
}

type agentMeta struct {
	AgentType   string `json:"agentType"`
	Description string `json:"description"`
	ToolUseID   string `json:"toolUseId"`
	Finished    *bool  `json:"finished"`
}

// NewAgents returns a reader with nothing read yet.
func NewAgents() *Agents { return &Agents{files: map[string]*agentFile{}} }

// Read reads what the subagents of the transcript at path wrote since the
// last Read, and returns the runs that changed, by the tool_use id of the
// call that started each.
func (a *Agents) Read(path string) map[string]api.ChatAgent {
	dir := filepath.Join(strings.TrimSuffix(path, ".jsonl"), "subagents")
	metas, _ := filepath.Glob(filepath.Join(dir, "agent-*.meta.json"))
	out := map[string]api.ChatAgent{}
	for _, m := range metas {
		log := strings.TrimSuffix(m, ".meta.json") + ".jsonl"
		mi, err := os.Stat(m)
		if err != nil {
			continue
		}
		li, err := os.Stat(log)
		if err != nil {
			continue
		}
		f := a.files[log]
		if f == nil {
			f = &agentFile{p: NewAgentParser()}
			a.files[log] = f
		}
		if f.size == li.Size() && f.metaMod.Equal(mi.ModTime()) {
			continue
		}
		if !f.metaMod.Equal(mi.ModTime()) {
			b, err := os.ReadFile(m)
			if err != nil || json.Unmarshal(b, &f.meta) != nil {
				continue
			}
			f.metaMod = mi.ModTime()
		}
		if li.Size() < f.off {
			// Rewritten: from the top.
			f.off, f.rest, f.p = 0, nil, NewAgentParser()
		}
		if err := f.read(log); err != nil {
			continue
		}
		f.size = li.Size()
		if f.meta.ToolUseID == "" {
			continue
		}
		run := f.p.Agent()
		run.Type, run.Description = f.meta.AgentType, f.meta.Description
		if f.meta.Finished != nil {
			run.Running = !*f.meta.Finished
		}
		out[f.meta.ToolUseID] = run
	}
	return out
}

// read feeds the parser the lines added since the last read.
func (f *agentFile) read(path string) error {
	file, err := os.Open(path)
	if err != nil {
		return err
	}
	defer file.Close()
	if _, err := file.Seek(f.off, io.SeekStart); err != nil {
		return err
	}
	r := bufio.NewReaderSize(file, 64<<10)
	for {
		line, err := r.ReadBytes('\n')
		f.off += int64(len(line))
		if err != nil {
			f.rest = append(f.rest, line...)
			if errors.Is(err, io.EOF) {
				return nil
			}
			return err
		}
		if len(f.rest) > 0 {
			line = append(f.rest, line...)
			f.rest = nil
		}
		f.p.Line(line)
	}
}
