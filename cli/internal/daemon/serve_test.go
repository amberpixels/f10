//go:build unix

package daemon

import "testing"

// Work done for no call counts as a call in flight until it ends, so a
// drain waits for it.
func TestWorkingCountsAsACallInFlight(t *testing.T) {
	s := &Server{}

	done := s.Working("a read")
	if s.calls != 1 || len(s.waits) != 1 {
		t.Fatalf("calls %d, waited for %d while working", s.calls, len(s.waits))
	}

	done()

	if s.calls != 0 || len(s.waits) != 0 || s.last.IsZero() {
		t.Errorf("calls %d, waited for %d after the work ended", s.calls, len(s.waits))
	}
}
