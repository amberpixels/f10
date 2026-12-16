package finish

import (
	"testing"
	"time"

	"github.com/amberpixels/f10/cli/internal/ledger"
)

// A finish row goes through the real ledger, and the once-check reads it
// back by task, case aside, from the time given on.
func TestFinishedSinceReadsTheRecordedFinish(t *testing.T) {
	t.Setenv(ledger.PathEnv, t.TempDir()+"/f10.db")

	dir, at := t.TempDir(), time.Now().Add(-time.Minute)
	recordFinished(t.Context(), dir, FinishedEvent("GH-1", "finish", at))

	for _, tc := range []struct {
		id    string
		since time.Time
		want  bool
	}{
		{"GH-1", at.Add(-time.Hour), true},
		{"gh-1", at, true},
		{"GH-1", at.Add(time.Second), false},
		{"GH-2", at.Add(-time.Hour), false},
	} {
		if got := finishedSince(t.Context(), dir, tc.id, tc.since); got != tc.want {
			t.Errorf("finishedSince(%s, %s) = %v, want %v", tc.id, tc.since.Format(time.TimeOnly), got, tc.want)
		}
	}
}
