//go:build unix

package daemon

import "testing"

// Work done for no call counts as a call in flight until it ends, so a
// drain waits for it.
func TestWorkingCountsAsACallInFlight(t *testing.T) {
	s := &Server{}

	done := s.Working()
	if s.calls != 1 || s.unary != 1 {
		t.Fatalf("calls %d, unary %d while working", s.calls, s.unary)
	}

	done()

	if s.calls != 0 || s.unary != 0 || s.last.IsZero() {
		t.Errorf("calls %d, unary %d after the work ended", s.calls, s.unary)
	}
}
