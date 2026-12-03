package daemon_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/vaibhavkaul/lasagna/internal/api"
	"github.com/vaibhavkaul/lasagna/internal/daemon"
)

// A joined machine behind the main is updated from it: the node runs its
// own update, one at a time; a failure comes back with what it said, and
// one that restarts the node's daemon ends when the node is back on the
// new version.
func TestUpdateNodeFromMain(t *testing.T) {
	release := make(chan error)
	var node *daemon.Server
	restart := false
	defer daemon.UseSelfUpdate(func(string) (func() error, error) {
		return func() error {
			err := <-release
			if restart {
				// What `lasagna update` does to the daemon: it stops, and
				// a new one on the new version connects.
				node.StopRemote()
				node.Version = "v1.1.0"
				node.RestoreRemote()
				select {}
			}
			return err
		}, nil
	})()
	main := nodeDaemon(t, t.TempDir(), "", nil)
	main.Version = "v1.1.0"
	node = nodeDaemon(t, t.TempDir(), "", nil)
	n := join(t, main, node)
	c := clientOf(main)
	nodes, _ := c.Nodes()
	if !nodes[0].Behind || !nodes[0].HasFeature(api.FeatureUpdate) {
		t.Fatalf("node: %+v", nodes[0])
	}

	if _, err := c.UpdateNode("mini"); err != nil {
		t.Fatal(err)
	}
	if _, err := c.UpdateNode(n.ID); err == nil || !strings.Contains(err.Error(), "already updating") {
		t.Fatalf("a second update: %v", err)
	}
	release <- errors.New("exit status 1")
	update := func(state string) func() bool {
		return func() bool {
			ns, _ := c.Nodes()
			return ns[0].Update != nil && ns[0].Update.State == state
		}
	}
	eventually(t, "the failed update", update(api.NodeUpdateFail))

	restart = true
	if started, err := c.UpdateNodes(); err != nil || len(started) != 1 {
		t.Fatalf("update all: %+v %v", started, err)
	}
	release <- nil
	eventually(t, "the node back on the new version", update(api.NodeUpdated))
	ns, _ := c.Nodes()
	if u := ns[0].Update; u.From != "v1.0.0" || u.To != "v1.1.0" || ns[0].Behind {
		t.Fatalf("after: %+v behind %v", u, ns[0].Behind)
	}
}
