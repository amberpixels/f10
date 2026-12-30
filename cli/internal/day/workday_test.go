package day

import (
	"strings"
	"testing"
	"time"

	"google.golang.org/protobuf/types/known/timestamppb"

	f10v1 "github.com/amberpixels/f10/cli/gen/f10/v1"
	"github.com/amberpixels/f10/cli/internal/calendar"
	"github.com/amberpixels/f10/cli/internal/ledger"
)

var week = calendar.Week{Days: calendar.DefaultWorkdays(), Starts: calendar.DefaultDayStart}

// dec is a time in December 2026. The 18th and the 25th are Fridays.
func dec(d, h int) time.Time { return time.Date(2026, 12, d, h, 0, 0, 0, time.UTC) }

func on(at time.Time, e ledger.Event) ledger.Event {
	e.At = at

	return e
}

func span(start, end time.Time) *f10v1.DayWindow {
	w := &f10v1.DayWindow{Zone: "UTC"}
	if !start.IsZero() {
		w.Start = timestamppb.New(start)
	}

	if !end.IsZero() {
		w.End = timestamppb.New(end)
	}

	return w
}

func offUntil(task, backOn string, w *f10v1.DayWindow) ledger.Event {
	return ledger.MustEvent(ledger.NowPutOff, &ledger.NowPutOffPayload{
		Task: task, Reason: "users are on", Stage: "built", BackOn: backOn, Window: w,
	})
}

// mustNow is the person's word on A-2.
func mustNow(must bool) ledger.Event {
	return editedNow("A-2", func(e *f10v1.NowEdited) { e.Change = &f10v1.NowEdited_Must{Must: must} })
}

func windowNow(task string, w *f10v1.DayWindow) ledger.Event {
	return editedNow(task, func(e *f10v1.NowEdited) { e.Change = &f10v1.NowEdited_Window{Window: w} })
}

// readAt is the list as it reads at now: each open task with its marks, then
// what is still off.
func readAt(events []ledger.Event, now time.Time, facts map[string]Fact) string {
	n, d := FoldNow(events), week.At(now)

	back, still := Back(n.PutOff, d, now)
	tasks := ReadOn(append(back, n.Tasks...), n.Worked, d)

	var out []string

	for _, t := range ArrangeNow(tasks, n.Groups, n.HandOrder, facts, &d, now).Tasks {
		s := t.ID

		if t.Carried != nil {
			s += " from:" + t.Carried.From[8:]
		}

		if t.LeftOver != "" {
			s += " left:" + t.LeftOver[8:]
		}

		if t.MustToday {
			s += " must"
		}

		if t.MustSince != "" {
			s += ":" + t.MustSince[8:]
		}

		if t.WindowMissed {
			s += " missed"
		} else if t.Window != nil {
			s += " window"
		}

		out = append(out, s)
	}

	line := []string{strings.Join(out, ", ")}
	for _, p := range still {
		line = append(line, "off "+p.Task)
	}

	return strings.Join(line, "; ")
}

func TestTheListReadOnAWorkingDay(t *testing.T) {
	friday := on(dec(18, 12), proposedNow(&f10v1.DayItem{Task: "A-1"}, &f10v1.DayItem{Task: "A-2"}))
	none := time.Time{}

	type read struct {
		at   time.Time
		want string
	}

	for _, c := range []struct {
		name   string
		events []ledger.Event
		reads  []read
	}{
		{"unfinished, over a weekend and a week nobody worked", []ledger.Event{friday}, []read{
			{dec(18, 23), "A-1, A-2"},
			{dec(19, 2), "A-1, A-2"}, // still Friday's work
			{dec(19, 12), "A-1 left:18, A-2 left:18"},
			{dec(28, 9), "A-1 left:18, A-2 left:18"},
		}},
		{
			"put off to the next working day",
			[]ledger.Event{friday, on(dec(18, 17), offUntil("A-1", "2026-12-21", nil))},
			[]read{
				{dec(18, 18), "A-2; off A-1"},
				{dec(19, 12), "A-2 left:18; off A-1"},
				{dec(21, 4), "A-2 left:18; off A-1"},
				{dec(21, 5), "A-1 from:18, A-2 left:18"},
				// a week nobody worked: it is there, and is not left over since a day off
				{dec(28, 9), "A-1 from:18, A-2 left:18"},
			},
		},
		{
			"back, and unfinished on a day somebody worked",
			[]ledger.Event{
				friday, on(dec(18, 17), offUntil("A-1", "2026-12-21", nil)), on(dec(28, 10), notedNow("A-2", "x")),
			},
			[]read{{dec(28, 11), "A-1 from:18, A-2 left:18"}, {dec(29, 9), "A-1 from:18 left:28, A-2 left:18"}},
		},
		{
			"back over a day off, when only the daemon wrote a row",
			[]ledger.Event{
				friday, on(dec(18, 17), offUntil("A-1", "2026-12-21", nil)), on(dec(22, 10), landedNow("A-9", 9, Merged)),
			},
			[]read{{dec(28, 9), "A-1 from:18, A-2 left:18"}},
		},
		{
			"a second proposal that says nothing of a must or a window",
			[]ledger.Event{
				on(dec(21, 9), proposedNow(
					&f10v1.DayItem{Task: "A-1"}, &f10v1.DayItem{Task: "A-2", Must: true, Window: span(none, dec(21, 18))},
				)),
				on(dec(21, 11), proposedNow(&f10v1.DayItem{Task: "A-1"}, &f10v1.DayItem{Task: "A-2"})),
			},
			[]read{{dec(21, 12), "A-2 must window, A-1"}},
		},
		{
			"put off past midnight, with a window later that date",
			[]ledger.Event{friday, on(dec(29, 2), offUntil("A-1", tue, span(dec(29, 10), none)))},
			[]read{
				{dec(29, 3), "A-2 left:18; off A-1"},
				{dec(29, 5), "A-1 from:28 window, A-2 left:18"},
				// it opened, and is over with its day
				{dec(30, 6), "A-1 from:28, A-2 left:18"},
			},
		},
		{
			"put off to a time before the day starts",
			[]ledger.Event{friday, on(dec(28, 12), offUntil("A-1", tue, span(none, dec(29, 3))))},
			[]read{
				{dec(28, 23), "A-2 left:18; off A-1"},
				{dec(29, 0), "A-1 from:28 must window, A-2 left:18"},
				{dec(29, 6), "A-1 from:28 missed, A-2 left:18"},
			},
		},
		{
			"put off with no date stays off",
			[]ledger.Event{friday, on(dec(18, 17), offUntil("A-1", "", nil))},
			[]read{{dec(28, 9), "A-2 left:18; off A-1"}},
		},
		{
			"must cleared on a later day",
			[]ledger.Event{friday, on(dec(18, 13), mustNow(true)), on(dec(22, 13), mustNow(false))},
			[]read{{dec(22, 14), "A-1 left:18, A-2 left:18"}},
		},
		{
			"must on the days after",
			[]ledger.Event{friday, on(dec(18, 13), mustNow(true))},
			[]read{{dec(18, 14), "A-2 must, A-1"}, {dec(21, 9), "A-2 left:18 must:18, A-1 left:18"}},
		},
		{
			"must ends with a put-off",
			[]ledger.Event{
				friday, on(dec(18, 13), mustNow(true)), on(dec(18, 14), offUntil("A-2", "2026-12-21", nil)),
			},
			[]read{{dec(21, 9), "A-2 from:18, A-1 left:18"}},
		},
		{
			"a window that ends today, then missed",
			[]ledger.Event{friday, on(dec(21, 9), windowNow("A-2", span(none, dec(21, 18))))},
			[]read{
				{dec(21, 10), "A-2 left:18 must window, A-1 left:18"},
				{dec(22, 4), "A-2 left:18 must window, A-1 left:18"},
				{dec(22, 9), "A-1 left:18, A-2 left:18 missed"},
			},
		},
		{
			"a window the person cleared",
			[]ledger.Event{
				friday, on(dec(21, 9), windowNow("A-2", span(none, dec(21, 18)))), on(dec(21, 10), windowNow("A-2", nil)),
			},
			[]read{{dec(21, 11), "A-1 left:18, A-2 left:18"}},
		},
		{
			"removed again once it was back",
			[]ledger.Event{
				friday, on(dec(18, 17), offUntil("A-2", "2026-12-21", nil)), on(dec(21, 9), removedNow("A-2", "")),
			},
			[]read{{dec(21, 10), "A-1 left:18"}},
		},
	} {
		for _, r := range c.reads {
			if got := readAt(c.events, r.at, nil); got != r.want {
				t.Errorf("%s, at %s:\n got %s\nwant %s", c.name, r.at.Format("2 Jan 15:04"), got, r.want)
			}
		}
	}
}

// A window with a start keeps the task at the place the proposal gave it,
// for its own day alone.
func TestAWindowThatIsOverPinsNothing(t *testing.T) {
	events := []ledger.Event{on(dec(21, 9), proposedNow(
		&f10v1.DayItem{Task: "A-1", Window: span(dec(21, 10), dec(21, 12))}, &f10v1.DayItem{Task: "A-2"},
	))}
	facts := map[string]Fact{"A-1": {Known: true, Step: "idea"}, "A-2": {Known: true, Step: "ready"}}

	if got := readAt(events, dec(21, 11), facts); got != "A-1 window, A-2" {
		t.Errorf("on its day: %s", got)
	}

	if got := readAt(events, dec(22, 11), facts); got != "A-2 left:21, A-1 left:21 missed" {
		t.Errorf("the day after: %s", got)
	}
}

// What was put off from the last Day is back on its date, unless a Day saved
// since took it in.
func TestWhatADayPutOffIsBack(t *testing.T) {
	events := timed(
		proposed(mon, item("A-1", ""), item("A-2", ""), item("A-3", "")),
		moved(mon, "A-1", tue, "users are on", nil),
		moved(mon, "A-2", thu, "", span(time.Time{}, dec(31, 7))),
		proposed(tue, item("A-4", "")),
		removed(tue, "A-1", "not now"),
	)

	n := FoldNow(events)
	for _, p := range n.PutOff {
		if want := map[string]string{"A-2": thu}[p.Task]; p.BackOn != want {
			t.Errorf("%s is back on %q, want %q", p.Task, p.BackOn, want)
		}
	}

	if got := readAt(events, dec(31, 6), nil); !strings.Contains(got, "A-2 from:28 must window") {
		t.Errorf("on its date: %s", got)
	}
}

func TestChangesAt(t *testing.T) {
	now := dec(28, 22)
	d := week.At(now)

	if got := ChangesAt(nil, nil, d, now); !got.Equal(dec(29, 5)) {
		t.Errorf("nothing waits: %s", got)
	}

	off := []PutOff{{Task: "A-1", BackOn: tue, Window: span(time.Time{}, dec(29, 3))}}
	if got := ChangesAt(nil, off, d, now); !got.Equal(dec(29, 0)) {
		t.Errorf("a task is back at midnight: %s", got)
	}

	opens := []Task{{ID: "A-2", Window: span(dec(28, 23), time.Time{})}}
	if got := ChangesAt(opens, off, d, now); !got.Equal(dec(28, 23)) {
		t.Errorf("a window opens: %s", got)
	}
}

// A Day planned the evening before is about its own date.
func TestADaySavedTheEveningBeforeIsNotLate(t *testing.T) {
	must := item("A-1", "")
	must.Must = true

	events := []ledger.Event{on(dec(28, 21), proposed(tue, must, item("A-2", "")))}

	if got := readAt(events, dec(29, 10), nil); got != "A-1 must, A-2" {
		t.Errorf("on its date: %s", got)
	}

	if got := readAt(events, dec(30, 10), nil); got != "A-1 left:29 must:29, A-2 left:29" {
		t.Errorf("the day after: %s", got)
	}
}

// 07:00 in Tokyo is 22:00 the day before in UTC.
func TestATimeInAnotherZoneIsNotMissed(t *testing.T) {
	if got := BackAt(wed, span(time.Time{}, dec(29, 22)), week.At(dec(28, 12))); !got.Equal(dec(29, 0)) {
		t.Errorf("back at %s", got)
	}
}
