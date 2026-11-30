package rail

import (
	"testing"

	"github.com/vaibhavkaul/lasagna/internal/api"
)

func TestApply(t *testing.T) {
	works := Apply(nil, api.Event{Type: "snapshot", Works: []api.Work{{ID: "w-1", Summary: "a"}}})
	works = Apply(works, api.Event{Type: "created", Work: &api.Work{ID: "w-1", Summary: "a"}}) // already there
	works = Apply(works, api.Event{Type: "created", Work: &api.Work{ID: "w-2", Summary: "b"}})
	works = Apply(works, api.Event{Type: "updated", Work: &api.Work{ID: "w-1", Summary: "a2"}})
	works = Apply(works, api.Event{Type: "status", ID: "w-2", Status: api.StatusWorking})
	if len(works) != 2 || works[0].Summary != "a2" || works[1].Status != api.StatusWorking {
		t.Fatalf("works = %+v", works)
	}
	if works = Apply(works, api.Event{Type: "removed", ID: "w-1"}); len(works) != 1 || works[0].ID != "w-2" {
		t.Fatalf("after remove: %+v", works)
	}
	if got := Truncate("Speed up the login page", 10); got != "Speed up …" {
		t.Fatalf("Truncate = %q", got)
	}
}
