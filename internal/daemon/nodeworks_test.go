package daemon_test

import (
	"testing"

	"github.com/vaibhavkaul/lasagna/internal/api"
	"github.com/vaibhavkaul/lasagna/internal/daemon"
)

func findWork(srv *daemon.Server, id string) (api.Work, bool) {
	works, err := srv.AllWorks()
	if err != nil {
		return api.Work{}, false
	}
	for _, w := range works {
		if w.ID == id {
			return w, true
		}
	}
	return api.Work{}, false
}

// A joined machine's works show on the main, under ids that can't collide
// with the main's own, and keep up with their status.
func TestNodeWorksOnMain(t *testing.T) {
	main := nodeDaemon(t, t.TempDir(), "", nil)
	node := nodeDaemon(t, t.TempDir(), "", nil)
	for _, db := range []*daemon.Server{main, node} {
		if _, err := db.Store.Insert(api.Work{ID: "w1", Summary: "same id on both"}); err != nil {
			t.Fatal(err)
		}
	}
	join(t, main, node)
	eventually(t, "the node's work on the main", func() bool {
		w, ok := findWork(main, "mini:w1")
		return ok && w.Node == "mini" && w.Status == api.StatusStarting
	})
	if w, ok := findWork(main, "w1"); !ok || w.Node != "" {
		t.Fatalf("the main's own work: %+v %v", w, ok)
	}

	if err := node.Hook(api.Hook{Work: "w1", Event: "UserPromptSubmit"}); err != nil {
		t.Fatal(err)
	}
	eventually(t, "the node's status on the main", func() bool {
		w, _ := findWork(main, "mini:w1")
		return w.Status == api.StatusWorking
	})
	if w, _ := findWork(node, "w1"); w.Node != "" {
		t.Fatalf("the node's own view of its work: %+v", w)
	}
}

// A node that goes away leaves its works listed, marked offline.
func TestNodeWorksOffline(t *testing.T) {
	main := nodeDaemon(t, t.TempDir(), "", nil)
	node := nodeDaemon(t, t.TempDir(), "", nil)
	if _, err := node.Store.Insert(api.Work{ID: "w1", Summary: "on the node"}); err != nil {
		t.Fatal(err)
	}
	join(t, main, node)
	eventually(t, "the node's work on the main", func() bool { _, ok := findWork(main, "mini:w1"); return ok })
	stop(node)
	eventually(t, "the work marked offline", func() bool {
		w, ok := findWork(main, "mini:w1")
		return ok && w.Offline
	})
}
