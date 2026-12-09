//go:build unix

package daemon

import (
	"slices"
	"testing"
)

// A spawned daemon never takes its first client's edition, plugin root or
// cuts, since it serves every edition on the machine.
func TestDaemonEnvDropsTheEdition(t *testing.T) {
	t.Parallel()

	got := daemonEnv([]string{
		"PATH=/bin", "F10_EDITION=acme", "F10_PLUGIN_ROOT=/p", "F10_EDITION_CUT_SKILLS=review", "F10_RUN_DIR=/r",
	})
	if want := []string{"PATH=/bin", "F10_RUN_DIR=/r"}; !slices.Equal(got, want) {
		t.Errorf("daemonEnv = %v, want %v", got, want)
	}
}
