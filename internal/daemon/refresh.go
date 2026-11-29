package daemon

import "regexp"

// validID is what a work id looks like.
var validID = regexp.MustCompile(`^w-[0-9a-f]{4,}$`)

// Refresh asks for the works' tickets and PRs to be fetched again soon.
func (s *Server) Refresh() {}
