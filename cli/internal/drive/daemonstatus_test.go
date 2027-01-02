package drive

import (
	"bytes"
	"strings"
	"testing"
	"time"

	"github.com/amberpixels/f10/cli/internal/daemon"
	"github.com/amberpixels/f10/cli/internal/render"
)

// The status of a stopping daemon names each call it waits for, and one
// that runs on says nothing of a stop.
func TestDaemonStatusNamesWhatADrainWaitsFor(t *testing.T) {
	since := time.Date(2027, 1, 2, 18, 30, 4, 0, time.Local)

	show := func(d *daemon.Drain) string {
		var out bytes.Buffer
		WriteDaemonStatus(t.Context(), &out, render.LinksFor(&out, false), daemon.Status{Drain: d})

		return out.String()
	}

	got := show(&daemon.Drain{
		// as the wire gives them
		Since: since.UTC(), Until: since.Add(10 * time.Minute).UTC(),
		Calls: []daemon.PendingCall{{Name: "RunService/Finish", Since: since.Add(-time.Minute).UTC()}},
	})

	for _, want := range []string{
		"stopping since 2027-01-02 18:30:04, until 2027-01-02 18:40:04 at the latest\n",
		"  waits for RunService/Finish, since 2027-01-02 18:29:04 (",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("status lacks %q:\n%s", want, got)
		}
	}

	if got := show(nil); strings.Contains(got, "stopping") {
		t.Errorf("a daemon that runs on:\n%s", got)
	}
}
