package drivectl

import (
	"slices"
	"testing"
)

// A resume line written for the older refresh still parses: --after-refresh
// is accepted and handed on, and nothing acts on it.
func TestParseResumeTakesAfterRefresh(t *testing.T) {
	t.Parallel()

	r, err := ParseResume([]string{"FT-1", "--after-refresh", "--answer", "1=yes"})
	if err != nil || r.Token != "FT-1" || !slices.Contains(r.Flags, "--after-refresh") {
		t.Fatalf("ParseResume = %+v, %v", r, err)
	}

	a, err := ParseDriveArgs(append([]string{"--resume", "3"}, r.Flags...))
	if err != nil || !a.AfterRefresh || a.Resume != 3 {
		t.Errorf("ParseDriveArgs = %+v, %v; want the flag parsed", a, err)
	}
}
