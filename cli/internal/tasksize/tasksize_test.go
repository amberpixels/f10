package tasksize

import (
	"testing"
	"time"

	"github.com/amberpixels/f10/cli/internal/ledger"
)

var read = time.Date(2027, 1, 2, 12, 0, 0, 0, time.UTC)

func row(size, by, held string, after time.Duration) Row {
	return Row{Task: "FT-1", Size: size, By: by, Held: held, At: read.Add(after)}
}

func TestSettle(t *testing.T) {
	const before, later = -time.Hour, time.Minute

	for _, c := range []struct {
		name, tracker string
		row           Row
		want          string
	}{
		{"nothing known", "", Row{}, ""},
		{"the tracker alone", "small", Row{}, "small"},
		{"a row newer than the read", "small", row("large", ByPlan, "large", later), "large"},
		{"both agree", "large", row("large", ByPlan, "large", before), "large"},
		{"changed on the tracker since", "small", row("large", ByPlan, "large", before), "small"},
		{"a tracker that never took it", "", row("large", ByCapture, "", before), "large"},
		{"a change the tracker dropped", "small", row("large", ByPlan, "small", before), "large"},
		{"dropped, then changed there", "medium", row("large", ByPlan, "small", before), "medium"},
		{"a list that leaves the size out", "", row("large", ByPlan, "large", before), "large"},
	} {
		if got := Settle(c.tracker, read, c.row); got != c.want {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
	}
}

func TestStanding(t *testing.T) {
	for _, c := range []struct {
		name, tracker string
		row           Row
		want          string
	}{
		{"nothing known", "", Row{}, ""},
		{"a skill's own", "large", row("large", ByCapture, "large", 0), ""},
		{"a skill's the tracker dropped", "small", row("large", ByPlan, "small", 0), ""},
		{"a person's", "large", row("large", ByPerson, "large", 0), ByPerson},
		{"a person's the tracker dropped", "small", row("large", ByPerson, "small", 0), ByPerson},
		{"a person's no tracker holds", "", row("large", ByPerson, "", 0), ByPerson},
		{"one seen on the tracker", "small", row("small", ByTracker, "small", 0), ByTracker},
		{"a skill's, changed there", "small", row("large", ByPlan, "large", 0), ByTracker},
		{"one with no row here", "small", Row{}, ByTracker},
	} {
		if got := Standing(c.tracker, c.row); got != c.want {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
	}
}

// The newest row of a task holds, and one no reader knows is skipped.
func TestFold(t *testing.T) {
	event := func(r Row) ledger.Event {
		e, err := Event(r)
		if err != nil {
			t.Fatal(err)
		}

		e.At = r.At

		return e
	}

	got := Fold([]ledger.Event{
		event(row("small", ByCapture, "small", 0)),
		event(Row{Task: "ft-1", Size: "very large", Was: "small", By: ByPlan, Why: "three trackers", At: read}),
		event(row("huge", ByPlan, "", time.Hour)),
		{Kind: ledger.TaskSized, Task: "FT-1"},
	})

	want := Row{Task: "ft-1", Size: "very large", Was: "small", By: ByPlan, Why: "three trackers", At: read}
	if len(got) != 1 || got["FT-1"] != want {
		t.Errorf("fold = %+v, want %+v", got, want)
	}
}
