package hook

import (
	"bytes"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/vaibhavkaul/lasagna/internal/api"
)

type asker struct {
	got api.Guard
	d   api.GuardDecision
	err error
}

func (a *asker) Guard(g api.Guard) (api.GuardDecision, error) { a.got = g; return a.d, a.err }

func TestGuard(t *testing.T) {
	in := `{"tool_name":"Write","tool_input":{"file_path":"/code/tb/a.txt"},"cwd":"/state/work/w-1"}`

	a := &asker{d: api.GuardDecision{Decision: "deny", Reason: "edit /state/work/w-1/tb/a.txt instead"}}
	var out bytes.Buffer
	Guard(a, "w-1", strings.NewReader(in), &out)
	if a.got.Work != "w-1" || a.got.Tool != "Write" || a.got.Cwd != "/state/work/w-1" || a.got.Input["file_path"] != "/code/tb/a.txt" {
		t.Fatalf("asked %+v", a.got)
	}
	var reply struct {
		Out map[string]string `json:"hookSpecificOutput"`
	}
	if err := json.Unmarshal(out.Bytes(), &reply); err != nil {
		t.Fatalf("%s: %v", out.String(), err)
	}
	if reply.Out["hookEventName"] != "PreToolUse" || reply.Out["permissionDecision"] != "deny" || reply.Out["permissionDecisionReason"] != a.d.Reason {
		t.Fatalf("reply = %+v", reply.Out)
	}

	// Nothing to say, or the daemon down: no output, so Claude decides.
	for _, a := range []*asker{{}, {err: errors.New("no daemon")}} {
		out.Reset()
		Guard(a, "w-1", strings.NewReader(in), &out)
		if out.Len() != 0 {
			t.Fatalf("output %q for %+v", out.String(), a)
		}
	}
}
