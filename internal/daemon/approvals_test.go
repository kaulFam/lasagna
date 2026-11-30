package daemon_test

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/vaibhavkaul/lasagna/internal/api"
	"github.com/vaibhavkaul/lasagna/internal/client"
	"github.com/vaibhavkaul/lasagna/internal/setup"
)

// waitApproval waits until the work has an approval waiting and returns it.
func waitApproval(t *testing.T, c *client.Client, id string) api.Work {
	t.Helper()
	for i := 0; i < 100; i++ {
		w, err := c.Get(id)
		if err != nil {
			t.Fatal(err)
		}
		if len(w.Approvals) > 0 {
			return w
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal("no approval appeared")
	return api.Work{}
}

// An agent's ticket waits for the user: yes creates it, no creates nothing,
// and no answer in time creates nothing either.
func TestTicketCreateWaitsForTheUser(t *testing.T) {
	c, _, srv := startServer(t)
	w, err := c.Create(api.CreateWork{Summary: "Tidy the logs", Command: "sh"})
	if err != nil {
		t.Fatal(err)
	}
	ask := func() chan error {
		done := make(chan error, 1)
		go func() {
			_, err := c.CreateTicket(w.ID, api.NewTicket{Space: "B2B", Summary: "Tidy the logs"})
			done <- err
		}()
		return done
	}

	done := ask()
	got := waitApproval(t, c, w.ID)
	if got.Status != api.StatusNeedsInput || got.Approvals[0].Kind != api.ApprovalTicket ||
		!strings.Contains(got.Approvals[0].Summary, `in B2B: "Tidy the logs"`) {
		t.Fatalf("waiting work = %+v", got)
	}
	if got.StatusDetail != "needs your OK: create ticket in B2B" {
		t.Fatalf("status detail = %q", got.StatusDetail)
	}
	if strings.Contains(calls(t, c), "workitem create") {
		t.Fatal("ticket created before the user said yes")
	}
	if err := c.Decide(got.Approvals[0].ID, true); err != nil {
		t.Fatal(err)
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(calls(t, c), "workitem create") {
		t.Fatal("approved, but no ticket was created")
	}
	if got, _ := c.Get(w.ID); got.Status != api.StatusWorking || got.StatusDetail != "" {
		t.Fatalf("after the answer: status %q, detail %q; want working with no detail", got.Status, got.StatusDetail)
	}

	before := strings.Count(calls(t, c), "workitem create")
	done = ask()
	got = waitApproval(t, c, w.ID)
	if err := c.Decide(got.Approvals[0].ID, false); err != nil {
		t.Fatal(err)
	}
	if err := <-done; err == nil || !strings.Contains(err.Error(), "the user declined") {
		t.Fatalf("declined: err = %v", err)
	}

	srv.ApprovalTimeout = 100 * time.Millisecond
	if err := <-ask(); err == nil || !strings.Contains(err.Error(), "didn't answer in time") {
		t.Fatalf("no answer: err = %v", err)
	}
	if n := strings.Count(calls(t, c), "workitem create"); n != before {
		t.Fatalf("a declined or unanswered ticket was created (%d creates, want %d)", n, before)
	}
	if got, _ := c.Get(w.ID); len(got.Approvals) != 0 {
		t.Fatalf("approvals left waiting: %+v", got.Approvals)
	}
}

// A PR waits for the user too: yes pushes the branch and runs gh pr create
// in the worktree; no runs nothing. gh pr create typed by the agent is
// refused with the way to ask instead.
func TestPRCreateWaitsForTheUserAndGhIsBlocked(t *testing.T) {
	c, _ := start(t)
	dir := stateDir[c.Base]
	repo := gitRepo(t, t.TempDir(), "tb")
	if err := setup.Save(dir, setup.Config{Workdir: filepath.Dir(repo), Repos: []setup.Repo{{Name: "tb", Path: repo}}}); err != nil {
		t.Fatal(err)
	}
	w, err := c.Create(api.CreateWork{Summary: "B2B-1 Speed up login", Command: "sh"})
	if err != nil {
		t.Fatal(err)
	}
	if w, err = c.AddRepo(w.ID, "tb"); err != nil {
		t.Fatal(err)
	}
	open := func() chan error {
		done := make(chan error, 1)
		go func() {
			_, err := c.OpenPR(w.ID, api.NewPR{Repo: "tb", Title: "B2B-1 Speed up login"})
			done <- err
		}()
		return done
	}

	done := open()
	got := waitApproval(t, c, w.ID)
	if err := c.Decide(got.Approvals[0].ID, false); err != nil {
		t.Fatal(err)
	}
	if err := <-done; err == nil || !strings.Contains(err.Error(), "declined") {
		t.Fatalf("declined: err = %v", err)
	}
	if strings.Contains(calls(t, c), "pr create") {
		t.Fatal("gh pr create ran though the user said no")
	}

	done = open()
	got = waitApproval(t, c, w.ID)
	if !strings.Contains(got.Approvals[0].Summary, `PR in tb from B2B-1-speed-up-login: "B2B-1 Speed up login"`) {
		t.Fatalf("summary = %q", got.Approvals[0].Summary)
	}
	if err := c.Decide(got.Approvals[0].ID, true); err != nil {
		t.Fatal(err)
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(calls(t, c), "gh pr create --head B2B-1-speed-up-login --title B2B-1 Speed up login") {
		t.Fatalf("calls:\n%s", calls(t, c))
	}
	// The branch reached the remote.
	if _, err := os.Stat(filepath.Join(filepath.Dir(repo), "tb-origin", ".git", "refs", "heads", "B2B-1-speed-up-login")); err != nil {
		t.Fatalf("branch not pushed: %v", err)
	}

	d, err := c.Guard(api.Guard{Work: w.ID, Tool: "Bash", Cwd: w.Folder, Input: map[string]any{"command": `cd tb && gh pr create --title x --body y`}})
	if err != nil {
		t.Fatal(err)
	}
	if d.Decision != "deny" || !strings.Contains(d.Reason, "pr_create") {
		t.Fatalf("gh pr create: %+v, want it refused in favour of pr_create", d)
	}
}

// While approvals come and go, a reader never sees one on a work whose
// status doesn't say it's waiting, nor a waiting work with none.
func TestApprovalAndStatusAreReadTogether(t *testing.T) {
	c, _, srv := startServer(t)
	w, err := c.Create(api.CreateWork{Summary: "Tidy the logs", Command: "sh"})
	if err != nil {
		t.Fatal(err)
	}
	stop := make(chan struct{})
	bad := make(chan string, 1)
	var readers sync.WaitGroup
	for range 4 {
		readers.Add(1)
		go func() {
			defer readers.Done()
			for {
				select {
				case <-stop:
					return
				default:
				}
				got, err := srv.Get(w.ID)
				if err != nil {
					continue
				}
				waiting := got.Status == api.StatusNeedsInput
				if (len(got.Approvals) > 0) != waiting {
					select {
					case bad <- fmt.Sprintf("status %q with %d approvals", got.Status, len(got.Approvals)):
					default:
					}
				}
			}
		}()
	}
	for range 200 {
		done := make(chan error, 1)
		go func() { done <- srv.Ask(w.ID, api.ApprovalTicket, "Create a ticket", "needs your OK") }()
		for {
			if got, err := srv.Get(w.ID); err == nil && len(got.Approvals) > 0 {
				_ = srv.Decide(got.Approvals[0].ID, false)
				break
			}
		}
		<-done
	}
	close(stop)
	readers.Wait()
	select {
	case msg := <-bad:
		t.Fatal(msg)
	default:
	}
}
