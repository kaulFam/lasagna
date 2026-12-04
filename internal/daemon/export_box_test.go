package daemon

import "context"

// CheckGoneBoxes is checkGoneBoxes, the background check's look for boxes
// the provider no longer has, for tests.
func (s *Server) CheckGoneBoxes(ctx context.Context) { s.checkGoneBoxes(ctx) }
