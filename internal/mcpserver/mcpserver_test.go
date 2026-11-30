package mcpserver

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/vaibhavkaul/lasagna/internal/api"
	"github.com/vaibhavkaul/lasagna/internal/work"
)

type fake struct {
	w       api.Work
	created []api.NewTicket
	prs     []api.NewPR
}

func (f *fake) OpenPR(_ string, req api.NewPR) (api.OpenedPR, error) {
	f.prs = append(f.prs, req)
	return api.OpenedPR{Repo: req.Repo, URL: "https://g/pr/1"}, nil
}

func (f *fake) Get(string) (api.Work, error) { return f.w, nil }
func (f *fake) Repos() ([]work.RepoRef, error) {
	return []work.RepoRef{{Name: "tb", Path: "/code/tb"}}, nil
}
func (f *fake) SetSummary(_, s string) (api.Work, error) { f.w.Summary = s; return f.w, nil }
func (f *fake) LinkTicket(_, key string) (api.Work, error) {
	f.w.Tickets = append(f.w.Tickets, api.Ticket{Key: key, How: api.TicketLinked})
	return f.w, nil
}
func (f *fake) CreateTicket(_ string, req api.NewTicket) (api.Work, error) {
	f.created = append(f.created, req)
	f.w.Tickets = append(f.w.Tickets, api.Ticket{Key: "NEW-9", How: api.TicketCreated, Title: req.Summary})
	return f.w, nil
}

func (f *fake) AddLink(_ string, req api.AddLink) (api.Work, error) {
	f.w.Links = append(f.w.Links, api.Link{N: len(f.w.Links) + 1, URL: req.URL, Title: req.Title, Kind: req.Kind, Source: req.Source})
	return f.w, nil
}

func (f *fake) LinkPR(_ string, u string) (api.Work, error) {
	f.w.LinkedPRs = append(f.w.LinkedPRs, api.PR{URL: u})
	return f.w, nil
}

func call(t *testing.T, cs *mcp.ClientSession, name string, args map[string]any) string {
	t.Helper()
	res, err := cs.CallTool(context.Background(), &mcp.CallToolParams{Name: name, Arguments: args})
	if err != nil {
		t.Fatal(err)
	}
	if res.IsError {
		t.Fatalf("%s failed: %+v", name, res.Content)
	}
	return res.Content[0].(*mcp.TextContent).Text
}

func TestTools(t *testing.T) {
	f := &fake{w: api.Work{ID: "w-1", Summary: "Fix login", Folder: "/state/work/w-1",
		Tickets:     []api.Ticket{{Key: "B2B-1", Status: "To Do"}},
		Repos:       []api.WorkRepo{{Name: "tb", Worktree: "/state/work/w-1/tb", Branch: "B2B-1-fix-login"}},
		Attachments: []api.Attachment{{N: 1, Name: "shot.png", Path: "attachments/1-shot.png"}}}}
	ctx := context.Background()
	st, ct := mcp.NewInMemoryTransports()
	if _, err := New(f, "w-1").Connect(ctx, st, nil); err != nil {
		t.Fatal(err)
	}
	cs, err := mcp.NewClient(&mcp.Implementation{Name: "test"}, nil).Connect(ctx, ct, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer cs.Close()

	tools, err := cs.ListTools(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, tl := range tools.Tools {
		names = append(names, tl.Name)
	}
	if got := strings.Join(names, ","); !strings.Contains(got, "work_get") || !strings.Contains(got, "ticket_create") || !strings.Contains(got, "pr_create") || !strings.Contains(got, "pr_link") || len(names) != 8 {
		t.Fatalf("tools = %s", got)
	}

	var v View
	if err := json.Unmarshal([]byte(call(t, cs, "work_get", nil)), &v); err != nil {
		t.Fatal(err)
	}
	if v.Summary != "Fix login" || v.Tickets[0].Key != "B2B-1" || v.Repos[0].Worktree != "/state/work/w-1/tb" ||
		v.Attachments[0].Path != "/state/work/w-1/attachments/1-shot.png" || v.WorkdirRepos[0].Name != "tb" {
		t.Fatalf("work_get = %+v", v)
	}
	if out := call(t, cs, "attachments_list", nil); !strings.Contains(out, "/state/work/w-1/attachments/1-shot.png") {
		t.Fatalf("attachments_list = %s", out)
	}
	call(t, cs, "work_set_summary", map[string]any{"summary": "Fix login on Safari"})
	if f.w.Summary != "Fix login on Safari" {
		t.Fatalf("summary = %q", f.w.Summary)
	}
	if out := call(t, cs, "ticket_link", map[string]any{"key": "B2B-2"}); !strings.Contains(out, "B2B-2") {
		t.Fatalf("ticket_link = %s", out)
	}
	out := call(t, cs, "ticket_create", map[string]any{"space": "B2B", "summary": "Safari login", "description": "It hangs"})
	if !strings.Contains(out, `"key": "NEW-9"`) || len(f.created) != 1 || f.created[0].Description != "It hangs" {
		t.Fatalf("ticket_create = %s, created = %+v", out, f.created)
	}
	call(t, cs, "link_add", map[string]any{"url": "https://example.com/runbook", "title": "Runbook"})
	if len(f.w.Links) != 1 || f.w.Links[0].Source != api.SourceAgent || f.w.Links[0].Title != "Runbook" {
		t.Fatalf("links after link_add = %+v", f.w.Links)
	}
	if out := call(t, cs, "work_get", nil); !strings.Contains(out, "https://example.com/runbook") {
		t.Fatalf("work_get lacks the link: %s", out)
	}
	out = call(t, cs, "pr_create", map[string]any{"repo": "tb", "title": "B2B-1 Fix login", "draft": true})
	if !strings.Contains(out, "https://g/pr/1") || len(f.prs) != 1 || f.prs[0].Repo != "tb" || !f.prs[0].Draft {
		t.Fatalf("pr_create = %s, prs = %+v", out, f.prs)
	}
}
