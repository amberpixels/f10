package drivectl

import (
	"testing"
	"time"

	"github.com/amberpixels/f10/cli/internal/drivestore"
	"github.com/amberpixels/f10/cli/internal/ui"
)

// A bare resume in a task's worktree leaves a task a running batch drives,
// or whose ask waits, as it is. It resumes the stopped batch holding the
// task when that batch runs the target flow and none was typed. On the
// same condition it rejoins the running batch that halted the task.
// A task halted on its base is sent to that base. Any other task starts a
// batch of its own.
func TestHandBackOf(t *testing.T) {
	root := t.TempDir()

	running := recordOf(t, root, "GH-1", "GH-2", "GH-3", "GH-7", "GH-8")
	running.Tasks[1].Outcome = &drivestore.Outcome{Row: "halted at ship", Code: ui.ExitHalted}
	running.Tasks[2].Outcome = &drivestore.Outcome{Row: "asked at ship", Code: ui.ExitAsk}
	running.Tasks[3].After = "GH-2"
	running.Tasks[3].Outcome = &drivestore.Outcome{Row: "halted: base GH-2 halted", Code: ui.ExitHalted, Base: "GH-2"}
	running.Tasks[4].Outcome = &drivestore.Outcome{Row: "halted at judge", Code: ui.ExitHalted}

	keep := func(r *drivestore.Record) { r.Tasks = running.Tasks }
	if _, err := drivestore.Update(root, running.Number, keep); err != nil {
		t.Fatal(err)
	}

	lease, err := drivestore.Acquire(root, drivestore.DriveKey(running.Number), running.Number)
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(lease.Release)

	stopped := recordOf(t, root, "GH-4")
	recordOf(t, root, "GH-5", "--local") // a --local batch, stopped

	cancelled := recordOf(t, root, "GH-6")
	cancel := func(r *drivestore.Record) { r.Cancelled = new(time.Now()) }
	if _, err := drivestore.Update(root, cancelled.Number, cancel); err != nil {
		t.Fatal(err)
	}

	cases := []struct {
		id, target string
		typed      bool
		want       HandBack
	}{
		{"GH-1", "default", false, HandBack{Kind: HandBackDriven, Number: running.Number}},
		{"GH-2", "default", false, HandBack{Kind: HandBackRejoin, Number: running.Number}},
		{"GH-2", "default", true, HandBack{Leaves: running.Number}},
		{"GH-2", "prose", true, HandBack{Leaves: running.Number}},
		{"GH-7", "default", false, HandBack{Kind: HandBackOnBase, Number: running.Number, Base: "GH-2"}},
		{"GH-7", "prose", true, HandBack{Kind: HandBackOnBase, Number: running.Number, Base: "GH-2"}},
		{"GH-8", "prose", true, HandBack{}},
		{"GH-3", "default", false, HandBack{Kind: HandBackAsking, Number: running.Number}},
		{"GH-4", "default", false, HandBack{Kind: HandBackResume, Number: stopped.Number}},
		{"GH-4", "default", true, HandBack{}},
		{"GH-4", "prose", true, HandBack{}},
		{"GH-5", "default", false, HandBack{}},
		{"GH-5", "local", true, HandBack{}},
		{"GH-6", "default", false, HandBack{}},
		{"GH-9", "default", false, HandBack{}},
	}

	for _, c := range cases {
		if got := HandBackOf(root, []string{c.id}, c.target, c.typed); got != c.want {
			t.Errorf("%s on %s (typed %v) = %+v, want %+v", c.id, c.target, c.typed, got, c.want)
		}
	}
}

// --flow names the flow a task's own worktree hands it back on.
func TestParseResumeFlow(t *testing.T) {
	for _, argv := range [][]string{{"--flow", "Prose"}, {"--flow=prose"}} {
		ra, err := ParseResume(argv)
		if err != nil || ra.Flow != "prose" || ra.Token != "" || len(ra.Flags) != 0 {
			t.Errorf("%q = %+v, %v; want flow prose alone", argv, ra, err)
		}
	}

	if _, err := ParseResume([]string{"--flow"}); err == nil {
		t.Error("--flow with no value was accepted")
	}
}
