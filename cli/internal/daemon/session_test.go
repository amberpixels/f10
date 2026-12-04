//go:build unix

package daemon

import (
	"slices"
	"testing"
)

// Only a session from inside the agent host is kept: the daemon's host
// calls run under it, and an environment from outside cannot reach the host.
func TestRememberKeepsOnlyAnInsideSession(t *testing.T) {
	s := &Server{Dir: t.TempDir()}

	s.Remember([]string{"HERDR_ENV=", "HERDR_SOCKET=outside"})

	if got := s.SessionEnv(); got != nil {
		t.Errorf("SessionEnv after an outside env = %v, want nil", got)
	}

	inside := []string{"HERDR_ENV=1", "HERDR_SOCKET=inside"}
	s.Remember(inside)

	if got := s.SessionEnv(); !slices.Equal(got, inside) {
		t.Errorf("SessionEnv = %v, want %v", got, inside)
	}
}
