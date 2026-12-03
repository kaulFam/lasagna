package daemon

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/vaibhavkaul/lasagna/internal/api"
	"github.com/vaibhavkaul/lasagna/internal/doclinks"
	"github.com/vaibhavkaul/lasagna/internal/work"
	"github.com/vaibhavkaul/lasagna/internal/worktree"
)

// Moving a work to another machine: this Mac to a joined one, or a joined
// one to this Mac. The machine the work is on pushes its branches and
// says what moves with it (MoveOut); the machine it goes to makes the work
// again from that, with worktrees on the same branches, and starts a fresh
// agent told that it carries on (MoveIn); then the first machine completes
// its copy, keeping its folder and worktrees (MoveDone). The main runs the
// three steps, on itself or over a node's connection. Nothing changes on
// the first machine until the work exists on the second.

// moveTimeout bounds one step on a joined machine: pushing or fetching
// branches can take a while.
var moveTimeout = 5 * time.Minute

// MoveUnsavedError is a work with uncommitted changes, which can't move.
type MoveUnsavedError struct{ Unsaved []api.Unsaved }

func (e *MoveUnsavedError) Error() string {
	var parts []string
	for _, u := range e.Unsaved {
		parts = append(parts, fmt.Sprintf("%s (branch %s)", u.Repo, u.Branch))
	}
	return "it has uncommitted changes in " + strings.Join(parts, ", ") + ": commit them, or ask its agent to, then move it"
}

// MoveOut gets a work on this machine ready to move: it must be idle,
// ended or queued with nothing waiting on the person, and every change
// committed; its branches are pushed, and what moves is returned. from is
// how the main names this machine.
func (s *Server) MoveOut(id, from string) (api.MoveBundle, error) {
	w, err := s.Store.Get(id)
	if err != nil {
		return api.MoveBundle{}, err
	}
	switch w.Status {
	case api.StatusIdle, api.StatusEnded, api.StatusQueued:
	case api.StatusCompleted:
		return api.MoveBundle{}, errors.New("it's completed")
	default:
		return api.MoveBundle{}, fmt.Errorf("its agent is %s; move it once it's idle or ended", strings.ReplaceAll(w.Status, "_", " "))
	}
	if len(s.pendingFor(id)) > 0 {
		return api.MoveBundle{}, errors.New("it has approvals waiting; answer them first")
	}
	// The Complete flow's check: here only uncommitted changes stop the
	// move, since commits are about to be pushed.
	var dirty []api.Unsaved
	for _, u := range unsavedIn(w) {
		if u.Reason == "uncommitted changes" {
			dirty = append(dirty, u)
		}
	}
	if len(dirty) > 0 {
		return api.MoveBundle{}, &MoveUnsavedError{Unsaved: dirty}
	}
	for _, r := range w.Repos {
		dir := r.Worktree
		if _, err := os.Stat(dir); dir == "" || err != nil {
			dir = r.Path
		}
		if out, err := exec.Command("git", "-C", dir, "push", "--quiet", "-u", "origin", "refs/heads/"+r.Branch+":refs/heads/"+r.Branch).CombinedOutput(); err != nil {
			return api.MoveBundle{}, fmt.Errorf("pushing %s of %s: %s", r.Branch, r.Name, strings.TrimSpace(string(out)))
		}
	}
	if left := unsavedIn(w); len(left) > 0 {
		return api.MoveBundle{}, fmt.Errorf("%s still holds %s after pushing", left[0].Repo, left[0].Reason)
	}
	b := api.MoveBundle{ID: w.ID, From: from, Summary: w.Summary, Tickets: w.Tickets, Links: w.Links,
		LinkedPRs: w.LinkedPRs, Pinned: w.Pinned, BuildBox: w.BuildBox, Folder: w.Folder, Queued: w.Status == api.StatusQueued}
	for _, r := range w.Repos {
		b.Repos = append(b.Repos, api.MoveRepo{Name: r.Name, Branch: r.Branch, Worktree: r.Worktree})
	}
	if md, err := os.ReadFile(filepath.Join(w.Folder, "CLAUDE.md")); err == nil {
		b.ClaudeMD = string(md)
	}
	return b, nil
}

// MoveIn makes a work moved from another machine: the same summary,
// tickets, docs, linked PRs and pin; a worktree of each repo on the branch
// it was on there; the same build box when this machine has that provider;
// and a fresh agent, told the work moved and where it was (a work that was
// still queued stays queued). Any failure undoes all of it.
func (s *Server) MoveIn(b api.MoveBundle) (api.Work, error) {
	cfg := s.config()
	repos := map[string]worktree.Repo{}
	for _, r := range b.Repos {
		ref, ok := cfg.Repo(r.Name)
		if !ok {
			return api.Work{}, fmt.Errorf("this machine has no repo %s; clone it into the work dir and run `lasagna setup` there", r.Name)
		}
		repo, err := worktree.Open(ref.Path)
		if err != nil {
			return api.Work{}, err
		}
		if err := repo.Check(); err != nil {
			return api.Work{}, err
		}
		repos[r.Name] = repo
	}
	tickets := b.Tickets
	if tickets == nil {
		tickets = []api.Ticket{}
	}
	w, err := s.create(api.CreateWork{Summary: b.Summary, Queue: true, Command: "claude"}, tickets)
	if err != nil {
		return api.Work{}, err
	}
	var made []string
	undo := func(err error) (api.Work, error) {
		for _, r := range b.Repos {
			for _, p := range made {
				if p == filepath.Join(w.Folder, r.Name) {
					_ = repos[r.Name].Remove(p)
				}
			}
		}
		s.abandon(w)
		return api.Work{}, err
	}
	for _, r := range b.Repos {
		repo := repos[r.Name]
		if err := s.reclaimBranch(r); err != nil {
			return undo(err)
		}
		if err := repo.FetchBranch(r.Branch); err != nil {
			return undo(err)
		}
		path := filepath.Join(w.Folder, r.Name)
		if _, err := repo.Create(r.Branch, path); err != nil {
			return undo(err)
		}
		made = append(made, path)
		if err := s.Store.AddRepo(w.ID, api.WorkRepo{Name: r.Name, Path: repo.Root, Worktree: path, Branch: r.Branch}); err != nil {
			return undo(err)
		}
	}
	for _, l := range b.Links {
		if _, err := s.Store.UpsertLink(w.ID, doclinks.Normalize(l.URL), l); err != nil {
			return undo(err)
		}
	}
	for _, p := range b.LinkedPRs {
		if _, err := s.Store.LinkPR(w.ID, p); err != nil {
			return undo(err)
		}
	}
	if b.Pinned {
		_ = s.Store.SetPinned(w.ID, true)
	}
	boxNote := ""
	if b.BuildBox != nil && b.BuildBox.ID != "" {
		box := *b.BuildBox
		if s.provider(box.Provider) == nil {
			boxNote = fmt.Sprintf("It built on box %s there; this machine has no %s key, so builds run here.", firstNonEmpty(box.Name, box.ID), box.Provider)
		} else if _, err := s.SetBuildBox(w.ID, &box); err != nil {
			boxNote = fmt.Sprintf("It built on box %s there, which this machine can't use (%v), so builds run here.", firstNonEmpty(box.Name, box.ID), err)
		}
	}
	if w, err = s.Store.Get(w.ID); err != nil {
		return undo(err)
	}
	if err := os.WriteFile(filepath.Join(w.Folder, work.MovedNote), []byte(movedNote(b, w, boxNote)), 0o644); err != nil {
		return undo(err)
	}
	if err := work.WriteClaudeMD(w); err != nil {
		return undo(err)
	}
	if b.Queued {
		// Never started there: it waits here as it did, its note in
		// CLAUDE.md for when it starts.
		s.publish("updated", w)
		return w, nil
	}
	status := api.StatusRunning
	if s.HookSocket != "" {
		status = api.StatusStarting
	}
	if err := s.setStatus(w.ID, status, ""); err != nil {
		return undo(err)
	}
	prompt := s.firstPrompt(w) + fmt.Sprintf("\n\nThis work moved here from %s, where it was %s. Read the note about it at the end of your CLAUDE.md, then carry on where it left off.", b.From, b.ID)
	if err := s.start(w, "claude", prompt); err != nil {
		return undo(err)
	}
	if w, err = s.Store.Get(w.ID); err != nil {
		return api.Work{}, err
	}
	s.publish("updated", w)
	return w, nil
}

// reclaimBranch frees a branch held by the worktree of a work that moved
// away from here earlier (a work moving back): that copy was pushed when
// it left, so a clean worktree is removed. One with changes made since is
// left, and the move refused.
func (s *Server) reclaimBranch(r api.MoveRepo) error {
	done, err := s.Store.Completed()
	if err != nil {
		return err
	}
	for _, w := range done {
		if !strings.HasPrefix(w.StatusDetail, "moved to ") {
			continue
		}
		for _, wr := range w.Repos {
			if wr.Name != r.Name || wr.Branch != r.Branch || wr.Worktree == "" {
				continue
			}
			if _, err := os.Stat(wr.Worktree); err != nil {
				continue
			}
			if out, _ := exec.Command("git", "-C", wr.Worktree, "status", "--porcelain").Output(); strings.TrimSpace(string(out)) != "" {
				return fmt.Errorf("%s, the copy of work %s left here when it moved away, has changes on %s; commit or remove them first", wr.Worktree, w.ID, r.Branch)
			}
			if out, err := exec.Command("git", "-C", wr.Path, "worktree", "remove", wr.Worktree).CombinedOutput(); err != nil {
				return fmt.Errorf("removing %s, the old copy of this work: %s", wr.Worktree, strings.TrimSpace(string(out)))
			}
		}
	}
	return nil
}

// movedNote is what a moved work's agent is told, built from the old
// CLAUDE.md: where the work was, where its worktrees were and are now, and
// the old CLAUDE.md's lines that the new one doesn't have.
func movedNote(b api.MoveBundle, w api.Work, boxNote string) string {
	var n strings.Builder
	fmt.Fprintf(&n, "## Moved from %s\n\n", b.From)
	fmt.Fprintf(&n, "This work was %s on %s and moved here; you carry it on. Every change there was committed and pushed, and each repo here is on the same branch at the same commit. Its conversation stayed there, so ask the user if you need something it decided that the branches and links don't show.\n", b.ID, b.From)
	if len(b.Repos) > 0 {
		n.WriteString("\nPaths there and here (older notes and commands may name the old ones):\n")
		if b.Folder != "" {
			fmt.Fprintf(&n, "- work folder: %s -> %s\n", b.Folder, w.Folder)
		}
		for _, r := range b.Repos {
			if r.Worktree != "" {
				fmt.Fprintf(&n, "- %s (branch %s): %s -> %s\n", r.Name, r.Branch, r.Worktree, filepath.Join(w.Folder, r.Name))
			}
		}
	}
	if boxNote != "" {
		n.WriteString("\n" + boxNote + "\n")
	}
	have := map[string]bool{}
	for _, l := range strings.Split(work.ClaudeMD(w), "\n") {
		have[strings.TrimSpace(l)] = true
	}
	var extra []string
	for _, l := range strings.Split(b.ClaudeMD, "\n") {
		t := strings.TrimSpace(l)
		if t == "" || have[t] || strings.HasPrefix(t, "#") {
			continue
		}
		for _, r := range b.Repos {
			if r.Worktree != "" {
				l = strings.ReplaceAll(l, r.Worktree, "<"+r.Name+" worktree>")
			}
		}
		if b.Folder != "" {
			l = strings.ReplaceAll(l, b.Folder, "<work folder>")
		}
		extra = append(extra, "> "+l)
	}
	if len(extra) > 0 {
		n.WriteString("\nFrom its CLAUDE.md there:\n\n" + strings.Join(extra, "\n") + "\n")
	}
	return n.String()
}

// MoveDone completes a work that moved away, once it exists where it went:
// its agent stops and it's marked completed, moved to "to"; its folder,
// worktrees and branches stay.
func (s *Server) MoveDone(id, to string) (api.Work, error) {
	s.changing.Lock()
	defer s.changing.Unlock()
	w, err := s.Store.Get(id)
	if err != nil {
		return api.Work{}, err
	}
	_, _ = s.Tmux.Run("kill-session", "-t", "="+w.Session)
	if err := s.Store.MarkMoved(id, time.Now().Unix(), "moved to "+to); err != nil {
		return api.Work{}, err
	}
	s.mu.Lock()
	delete(s.held, id)
	delete(s.queued, id)
	s.broadcast(api.Event{Type: "removed", ID: id})
	s.mu.Unlock()
	s.forgetChat(id)
	return s.Store.Get(id)
}

// moveSide is one end of a move: this machine, or a joined one.
type moveSide struct {
	node *api.Node // nil: this machine
	name string
}

func (s *Server) moveSideFor(name string) (moveSide, error) {
	if name == "" || name == MachineName() {
		return moveSide{name: MachineName()}, nil
	}
	n, on, err := s.nodeNamed(name)
	if err != nil {
		return moveSide{}, err
	}
	if !on {
		return moveSide{}, fmt.Errorf("%s is offline", name)
	}
	n = s.withLive(n)
	if !n.HasFeature(api.FeatureMove) {
		return moveSide{}, fmt.Errorf("%s runs an older Lasagna that can't move works; update it first", name)
	}
	return moveSide{node: &n, name: n.Name}, nil
}

// moveCall runs a move step on a joined machine.
func (s *Server) moveCall(side moveSide, method string, body, out any) error {
	ctx, cancel := context.WithTimeout(context.Background(), moveTimeout)
	defer cancel()
	raw, err := s.Call(ctx, side.node.ID, method, body)
	if err != nil {
		if strings.Contains(err.Error(), "unknown method") {
			return fmt.Errorf("%s runs an older Lasagna that can't move works; update it first", side.name)
		}
		return err
	}
	return json.Unmarshal(raw, out)
}

// Move moves a work (by the id the main knows it by) to the machine
// named to, and returns it there.
func (s *Server) Move(id, to string) (api.Work, error) {
	nodeName, local := "", id
	if isRemote(id) {
		nodeName, local = splitRemote(id)
	}
	from, err := s.moveSideFor(nodeName)
	if err != nil {
		return api.Work{}, err
	}
	target, err := s.moveSideFor(to)
	if err != nil {
		return api.Work{}, err
	}
	if from.name == target.name {
		return api.Work{}, fmt.Errorf("it's already on %s", to)
	}

	var b api.MoveBundle
	if from.node == nil {
		b, err = s.MoveOut(local, from.name)
	} else {
		err = s.moveCall(from, "work.move.out", map[string]string{"id": local}, &b)
		b.From = from.name
	}
	if err != nil {
		return api.Work{}, err
	}

	var moved api.Work
	if target.node == nil {
		moved, err = s.MoveIn(b)
	} else {
		err = s.moveCall(target, "work.move.in", b, &moved)
		if err == nil {
			moved = asRemote(target.name, moved)
			s.keepNodeWork(*target.node, moved)
		}
	}
	if err != nil {
		return api.Work{}, fmt.Errorf("making it on %s: %w", target.name, err)
	}

	where := target.name + " as " + moved.ID
	var done api.Work
	if from.node == nil {
		_, err = s.MoveDone(local, where)
	} else {
		err = s.moveCall(from, "work.move.done", api.MoveDone{ID: local, To: where}, &done)
	}
	if err != nil {
		return moved, fmt.Errorf("it's on %s now, but completing it on %s failed: %w", target.name, from.name, err)
	}
	return moved, nil
}

func (s *Server) moveHandler(w http.ResponseWriter, r *http.Request) {
	var req api.MoveWork
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	moved, err := s.Move(r.PathValue("id"), req.Machine)
	var unsaved *MoveUnsavedError
	switch {
	case errors.As(err, &unsaved):
		http.Error(w, err.Error(), http.StatusConflict)
	case err != nil && moved.ID != "":
		// It moved; only the old copy is left over.
		http.Error(w, err.Error(), http.StatusInternalServerError)
	default:
		reply(w, http.StatusOK, moved, err)
	}
}
