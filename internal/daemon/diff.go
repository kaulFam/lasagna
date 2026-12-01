package daemon

import (
	"net/http"

	"github.com/vaibhavkaul/lasagna/internal/api"
	"github.com/vaibhavkaul/lasagna/internal/gitdiff"
)

// diffHandler is GET /works/{id}/diff: what the work changed in each repo
// it has a worktree of, against the branch it started from. It only reads.
func (s *Server) diffHandler(w http.ResponseWriter, r *http.Request) {
	wk, err := s.Store.Get(r.PathValue("id"))
	if err != nil {
		reply(w, 0, nil, err)
		return
	}
	d := api.Diff{Repos: []api.RepoDiff{}}
	for _, repo := range wk.Repos {
		if repo.Worktree == "" {
			continue
		}
		d.Repos = append(d.Repos, gitdiff.Repo(repo.Name, repo.Worktree, repo.Branch))
	}
	writeJSON(w, http.StatusOK, d)
}
