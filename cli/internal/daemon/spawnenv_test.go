//go:build unix

package daemon

import (
	"slices"
	"testing"
)

// A spawned daemon never takes its first client's edition.
func TestDaemonEnvDropsTheEdition(t *testing.T) {
	t.Parallel()

	got := daemonEnv([]string{"PATH=/bin", "F10_EDITION=acme", "F10_RUN_DIR=/r"})
	if want := []string{"PATH=/bin", "F10_RUN_DIR=/r"}; !slices.Equal(got, want) {
		t.Errorf("daemonEnv = %v, want %v", got, want)
	}
}
