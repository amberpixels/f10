package start

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/amberpixels/f10/cli/internal/daemon"
	"github.com/amberpixels/f10/cli/internal/drivectl"
	"github.com/amberpixels/f10/cli/internal/ref"
	"github.com/amberpixels/f10/cli/internal/stack"
	"github.com/amberpixels/f10/cli/internal/tasksource"
)

// A typo changes one digit and keeps the length: FT-570 for FT-530.
func TestOneDigitOff(t *testing.T) {
	for _, c := range []struct {
		a, b string
		want bool
	}{
		{"FT-530", "FT-570", true},
		{"FT-530", "ft-531", true},
		{"FT-530", "FT-530", false},
		{"FT-530", "FT-571", false},
		{"FT-530", "FT-5300", false},
		{"FT-530", "GH-570", false},
		{"FT-530", "FT-57x", false},
	} {
		if got := oneDigitOff(c.a, c.b); got != c.want {
			t.Errorf("oneDigitOff(%s, %s) = %v, want %v", c.a, c.b, got, c.want)
		}
	}
}

// A start becomes a discussion when every task is closed with no live
// branch, or when it lists a bundle with a closed member. A failed read counts
// as open, and so does a driver that states no state, unless a commit on the
// default branch names the task.
func TestClosedStart(t *testing.T) {
	state := map[string]tasksource.TaskInfo{
		"GH-1": {Closed: true, Stated: true},
		"GH-2": {Stated: true},
		"GH-3": {Closed: true},
		"GH-4": {Closed: true, Stated: true},
		"GH-6": {},
	}

	c := closedCheck{
		tr: stack.Tracker{
			Resolve: func(_ context.Context, id string) (ref.Ref, error) {
				if id == "GH-9" {
					return ref.Ref{}, errors.New("unknown")
				}

				if id == "GH-5" {
					return ref.Ref{ID: "GH-5", Bundle: []string{"GH-5", "GH-1"}}, nil
				}

				return ref.Ref{ID: id}, nil
			},
			Info: func(_ context.Context, r ref.Ref) (tasksource.TaskInfo, error) {
				return state[r.ID], nil
			},
		},
		branched: func(_ context.Context, id string) bool { return id == "GH-4" },
		landed:   func(_ context.Context, id string) bool { return id == "GH-6" || id == "GH-2" },
	}

	for _, tc := range []struct {
		ids  []string
		want []string
	}{
		{[]string{"GH-1"}, []string{"GH-1"}},
		{[]string{"GH-5"}, []string{"GH-5+GH-1"}},
		{[]string{"GH-1", "GH-2"}, nil},
		{[]string{"GH-5", "GH-2"}, []string{"GH-5+GH-1"}},
		{[]string{"GH-3"}, nil},
		{[]string{"GH-6"}, []string{"GH-6"}},
		{[]string{"GH-4"}, nil},
		{[]string{"GH-9"}, nil},
		{nil, nil},
	} {
		if got := c.all(t.Context(), tc.ids); !slices.Equal(got, tc.want) {
			t.Errorf("all(%v) = %v, want %v", tc.ids, got, tc.want)
		}
	}
}

func TestSwitchNote(t *testing.T) {
	if got := SwitchNote([]string{"GH-1"}, []string{"--plan"}, ""); got !=
		"GH-1 is closed: opening a discussion instead of running the flow (--plan dropped)" {
		t.Errorf("one = %q", got)
	}

	if got := SwitchNote([]string{"GH-1", "GH-2"}, nil, ""); !strings.HasPrefix(got, "GH-1, GH-2 are closed:") {
		t.Errorf("two = %q", got)
	}

	if got := SwitchNote([]string{"GH-1"}, nil, "opus"); got !=
		"GH-1 is closed: opening a discussion instead of running the flow, on the opus profile" {
		t.Errorf("profile = %q", got)
	}
}

// A closed flow start keeps its base and the first task's :profile as the
// discussion's agent, and names the flags and other profiles it drops.
func TestSwitchKeepsBaseAndProfile(t *testing.T) {
	a, err := drivectl.ParseDriveArgs([]string{"GH-1:opus", "GH-2:sonnet", "--plan", "--pace", "fast"})
	if err != nil {
		t.Fatal(err)
	}

	if got := switchProfile(a); got != "opus" {
		t.Errorf("profile = %q, want opus", got)
	}

	if got := switchDropped(a); !slices.Equal(got, []string{"--plan", "--pace fast", "GH-2:sonnet"}) {
		t.Errorf("dropped = %q", got)
	}

	a, err = drivectl.ParseDriveArgs([]string{"GH-1:opus", "--agent", "haiku", "--after", "GH-7"})
	if err != nil {
		t.Fatal(err)
	}

	if got := switchProfile(a); got != "" {
		t.Errorf("profile = %q, want none beside the run-wide haiku", got)
	}

	// the daemon's drive process never switches: its caller already checked
	t.Setenv(daemon.ResumeEnv, "1")

	if sw := ClosedSwitch(t.Context(), nil, a); sw != nil {
		t.Errorf("switched in the drive process: %+v", sw)
	}
}
