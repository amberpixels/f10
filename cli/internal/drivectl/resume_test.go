package drivectl

import (
	"slices"
	"testing"
)

// The daemon's refusal during a refresh names --after-refresh, so a resume
// takes it and hands it on to the start it makes.
func TestParseResumeTakesAfterRefresh(t *testing.T) {
	t.Parallel()

	r, err := ParseResume([]string{"FT-1", "--after-refresh", "--answer", "1=yes"})
	if err != nil || r.Token != "FT-1" || !slices.Contains(r.Flags, "--after-refresh") {
		t.Fatalf("ParseResume = %+v, %v", r, err)
	}

	a, err := ParseDriveArgs(append([]string{"--resume", "3"}, r.Flags...))
	if err != nil || !a.AfterRefresh || a.Resume != 3 {
		t.Errorf("ParseDriveArgs = %+v, %v; want a resume that queues", a, err)
	}
}
