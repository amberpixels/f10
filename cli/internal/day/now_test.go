package day

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"google.golang.org/protobuf/types/known/timestamppb"

	f10v1 "github.com/amberpixels/f10/cli/gen/f10/v1"
	"github.com/amberpixels/f10/cli/internal/ledger"
	"github.com/amberpixels/f10/cli/internal/seam"
)

// monNoon is Monday the 28th at noon, UTC.
var monNoon = time.Date(2026, 12, 28, 12, 0, 0, 0, time.UTC)

// timed gives each event a time an hour after the one before it, from noon
// on Monday. One with a time of its own keeps it.
func timed(events ...ledger.Event) []ledger.Event {
	for i := range events {
		if events[i].At.IsZero() {
			events[i].At = monNoon.Add(time.Duration(i) * time.Hour)
		}
	}

	return events
}

func proposedNow(items ...*f10v1.DayItem) ledger.Event {
	return ledger.MustEvent(ledger.NowProposed, &ledger.NowProposedPayload{Tasks: items})
}

func editedNow(task string, change func(*f10v1.NowEdited)) ledger.Event {
	e := &f10v1.NowEdited{Task: task}
	change(e)

	return ledger.MustEvent(ledger.NowEdited, e)
}

func addedNow(task string) ledger.Event {
	return editedNow(task, func(e *f10v1.NowEdited) {
		e.Change = &f10v1.NowEdited_Added{Added: &f10v1.DayItem{Task: task}}
	})
}

func removedNow(task, reason string) ledger.Event {
	return editedNow(task, func(e *f10v1.NowEdited) { e.Change = &f10v1.NowEdited_Removed{Removed: reason} })
}

func notedNow(task, note string) ledger.Event {
	return editedNow(task, func(e *f10v1.NowEdited) { e.Change = &f10v1.NowEdited_Note{Note: note} })
}

func orderedNow(tasks ...string) ledger.Event {
	return editedNow("", func(e *f10v1.NowEdited) {
		e.Change = &f10v1.NowEdited_Order{Order: &f10v1.DayOrder{Tasks: tasks}}
	})
}

func putOff(task, reason string) ledger.Event {
	return ledger.MustEvent(ledger.NowPutOff, &ledger.NowPutOffPayload{Task: task, Reason: reason, Stage: "built"})
}

func landedNow(task string, pr int, state string) ledger.Event {
	return ledger.MustEvent(ledger.NowLanded, &ledger.NowLandedPayload{
		Task:  task,
		Pr:    int32(pr),
		State: state,
		At:    timestamppb.New(monNoon.Add(time.Minute)),
	})
}

func finish(task, wontDo string) ledger.Event {
	return ledger.MustEvent(ledger.TaskFinished, &ledger.TaskFinishedPayload{Args: []string{task}, WontDo: wontDo})
}

func tracked(task, status string) ledger.Event {
	return ledger.MustEvent(ledger.TaskStatusChanged, &ledger.TaskStatusChangedPayload{Task: task, Status: status})
}

// shown is Now in a line: the open tasks, then what was put off, sent back,
// settled and landed.
func shown(n Now) string {
	var open, off, back, settled, landed []string

	for _, t := range n.Tasks {
		id := t.ID
		if t.State == Closed {
			id += "(closed)"
		}

		open = append(open, id)
	}

	for _, p := range n.PutOff {
		off = append(off, p.Task)
	}

	for _, b := range n.SentBack {
		back = append(back, b.Task)
	}

	for _, s := range n.Settled {
		settled = append(settled, s.ID)
	}

	for _, l := range n.Landed {
		landed = append(landed, fmt.Sprintf("%s#%d", l.Task, l.PR))
	}

	parts := []string{strings.Join(open, " ")}

	for _, part := range []struct {
		name string
		ids  []string
	}{{"off", off}, {"back", back}, {"settled", settled}, {"landed", landed}} {
		if len(part.ids) > 0 {
			parts = append(parts, part.name+" "+strings.Join(part.ids, " "))
		}
	}

	return strings.Join(parts, "; ")
}

func pr(task string, n int32) *f10v1.DayItem { return &f10v1.DayItem{Task: task, Pr: n} }

// How a task joins, stays and leaves, one rule a case.
func TestNowKeepsATaskUntilItLeaves(t *testing.T) {
	a, b := pr("A-1", 11), pr("A-2", 12)

	for _, c := range []struct {
		name   string
		events []ledger.Event
		want   string
	}{
		{"a proposal adds", []ledger.Event{proposedNow(a, b)}, "A-1 A-2"},
		{"a proposal takes nothing off", []ledger.Event{proposedNow(a, b), proposedNow(pr("A-3", 13))}, "A-3 A-1 A-2"},
		{"the person adds", []ledger.Event{proposedNow(a), addedNow("A-9")}, "A-1 A-9"},
		{"a merge lands it", []ledger.Event{proposedNow(a, b), landedNow("A-2", 12, Merged)}, "A-1; settled A-2; landed A-2#12"},
		{"a merge recorded twice lands once", []ledger.Event{
			proposedNow(a), landedNow("A-1", 11, Merged), landedNow("A-1", 11, Merged),
		}, "; settled A-1; landed A-1#11"},
		{"a request closed unmerged keeps it", []ledger.Event{
			proposedNow(a), landedNow("A-1", 11, ClosedLanded),
		}, "A-1(closed)"},
		{"closed, then reopened and merged", []ledger.Event{
			proposedNow(a), landedNow("A-1", 11, ClosedLanded), landedNow("A-1", 11, Merged),
		}, "; settled A-1; landed A-1#11"},
		{"a finish with no request", []ledger.Event{proposedNow(pr("A-1", 0)), finish("a-1", "")}, "; settled A-1; landed A-1#0"},
		{"a won't-do counts as no landing", []ledger.Event{proposedNow(a), finish("A-1", "duplicate")}, "; settled A-1"},
		{"a finish, then its merge", []ledger.Event{
			proposedNow(a), finish("A-1", ""), landedNow("A-1", 11, Merged),
		}, "; settled A-1; landed A-1#11"},
		{"a finish from before it joined", []ledger.Event{finish("A-1", ""), proposedNow(a)}, "A-1"},
		{"the tracker closed it", []ledger.Event{proposedNow(a, b), tracked("A-1", "CLOSED")}, "A-2; settled A-1"},
		{"closed on the tracker, then reopened", []ledger.Event{
			proposedNow(a), tracked("A-1", "closed"), tracked("A-1", "Todo"),
		}, "A-1"},
		{"closed on the tracker before its merge was seen", []ledger.Event{
			proposedNow(a), tracked("A-1", "closed"), landedNow("A-1", 11, Merged),
		}, "; settled A-1; landed A-1#11"},
		{"put off", []ledger.Event{proposedNow(a, b), putOff("A-2", "users are on")}, "A-1; off A-2"},
		{"a proposal does not bring back one put off", []ledger.Event{
			proposedNow(a, b), putOff("A-1", ""), proposedNow(a, b),
		}, "A-2; off A-1"},
		{"the person brings back one put off", []ledger.Event{proposedNow(a, b), putOff("A-1", ""), addedNow("A-1")}, "A-1 A-2"},
		{"one put off merges", []ledger.Event{
			proposedNow(a), putOff("A-1", ""), landedNow("A-1", 11, Merged),
		}, "; settled A-1; landed A-1#11"},
		{"one put off is closed on the tracker", []ledger.Event{
			proposedNow(a), putOff("A-1", ""), tracked("A-1", "Done"),
		}, "; settled A-1"},
		{"one put off whose request closed unmerged stays put off", []ledger.Event{
			proposedNow(a), putOff("A-1", ""), landedNow("A-1", 11, ClosedLanded),
		}, "; off A-1"},
		{"sent back", []ledger.Event{proposedNow(a, b), removedNow("A-1", "not mine")}, "A-2; back A-1"},
		{"a proposal does not bring back one sent back", []ledger.Event{
			proposedNow(a, b), removedNow("A-1", ""), proposedNow(a),
		}, "A-2; back A-1"},
		{"put off after it was sent back and added", []ledger.Event{
			proposedNow(a), removedNow("A-1", ""), addedNow("A-1"), putOff("A-1", ""),
		}, "; off A-1"},
		{"a stale proposal names a merged task", []ledger.Event{
			proposedNow(a, b), landedNow("A-1", 11, Merged), proposedNow(a, b),
		}, "A-2; settled A-1; landed A-1#11"},
		{"a proposal names it on another request", []ledger.Event{
			proposedNow(a), landedNow("A-1", 11, Merged), proposedNow(pr("A-1", 19)),
		}, "A-1; landed A-1#11"},
		{"the person adds a merged task again", []ledger.Event{
			proposedNow(a), landedNow("A-1", 11, Merged), addedNow("A-1"),
		}, "A-1; landed A-1#11"},
		{"both requests of a task land", []ledger.Event{
			proposedNow(a), landedNow("A-1", 11, Merged), addedNow("A-1"), landedNow("A-1", 19, Merged),
		}, "; settled A-1; landed A-1#11 A-1#19"},
		{"a later part is changed, so it is on the table", []ledger.Event{
			proposedNow(a), landedNow("A-1", 11, Merged), putOff("A-1", "part 2 waits"),
		}, "; off A-1; landed A-1#11"},
		{"the person's order", []ledger.Event{proposedNow(a, b), orderedNow("A-2", "A-1")}, "A-2 A-1"},
		{"the order given back", []ledger.Event{proposedNow(a, b), orderedNow("A-2", "A-1"), orderedNow()}, "A-1 A-2"},
	} {
		if got := shown(FoldNow(timed(c.events...))); got != c.want {
			t.Errorf("%s: %s, want %s", c.name, got, c.want)
		}
	}
}

// What a person set stays over proposals and while the task is put off, and
// ends when the task lands.
func TestNowKeepsWhatAPersonSet(t *testing.T) {
	proposal := proposedNow(&f10v1.DayItem{Task: "A-1", Pr: 11, Note: "the agent's", Label: "exporter"})
	rows := []ledger.Event{proposal, notedNow("A-1", "mine"), proposal, putOff("A-1", ""), addedNow("A-1")}

	one := FoldNow(timed(rows...)).Tasks[0]
	if one.Note != "mine" || one.Label != "exporter" || !slices.Equal(one.Yours, []string{YoursAdded, YoursNote}) {
		t.Errorf("after a proposal and a put-off: %+v", one)
	}

	rows = append(rows, landedNow("A-1", 11, Merged), addedNow("A-1"))

	one = FoldNow(timed(rows...)).Tasks[0]
	if one.Note != "" || !slices.Equal(one.Yours, []string{YoursAdded}) {
		t.Errorf("added again after it landed: %+v", one)
	}
}

// Another time zone changes nothing: the fold reads none, and takes no clock
// either.
func TestNowIsTheSameInEveryZone(t *testing.T) {
	events := timed(
		proposed(mon, pr("A-1", 11), pr("A-2", 12), pr("A-3", 13)),
		moved(mon, "A-3", tue, "tomorrow", nil),
		note(mon, "A-2", "mine"),
		proposedNow(pr("A-4", 14)),
		notedNow("A-1", "read closely"),
	)
	facts := map[string]Fact{"A-4": {Known: true, Step: "built"}, "A-1": {Known: true, Step: "ready"}}

	read := func() string {
		n := FoldNow(events)
		d := ArrangeNow(n.Tasks, n.Groups, n.HandOrder, facts, nil, time.Time{})

		return shown(Now{Tasks: d.Tasks, PutOff: n.PutOff}) + " next " + d.Next
	}

	want := "A-1 A-4 A-2; off A-3 next A-1"

	for _, zone := range []string{"Pacific/Kiritimati", "UTC", "Pacific/Pago_Pago"} {
		loc, err := time.LoadLocation(zone)
		if err != nil {
			t.Skip("no zone data on this machine")
		}

		inZone(t, loc)

		for i := range events {
			events[i].At = events[i].At.In(loc)
		}

		if got := read(); got != want {
			t.Errorf("read in %s: %s, want %s", zone, got, want)
		}
	}
}

// inZone runs the rest of the test with the machine in loc.
func inZone(t *testing.T, loc *time.Location) {
	t.Helper()

	seam.Swap(t, &time.Local, loc) //nolint:gosmopolitan // the test is about the machine's zone
}

// No unfinished task of the last Day is lost when Now replaces it.
func TestNowStartsFromTheLastDay(t *testing.T) {
	month := "2027-01-28"

	events := timed(
		// a Day long over: what it left unfinished is not brought back, and
		// OLD-2 was carried into the last Day
		proposed("2026-12-20", pr("OLD-1", 1), pr("OLD-2", 2)),
		moved("2026-12-20", "OLD-2", "2026-12-21", "later", nil),
		proposed(
			mon,
			pr("A-1", 11),
			pr("A-2", 12),
			pr("A-3", 13),
			pr("A-4", 14),
			pr("A-5", 15),
			pr("A-6", 16),
			pr("A-7", 17),
		),
		added(mon, "A-8"),
		note(mon, "A-1", "mine"),
		moved(mon, "A-2", tue, "users are on", nil),
		moved(mon, "A-3", month, "after the release", before(7)),
		moved(mon, "A-4", tue, "first", nil),
		added(mon, "A-4"),
		moved(mon, "A-4", wed, "second", nil),
		removed(mon, "A-5", "not mine"),
		landed(mon, "A-6", Merged),
		landed(mon, "A-7", ClosedLanded),
	)

	n := FoldNow(events)
	if got, want := shown(n), "OLD-2 A-1 A-7(closed) A-8; off A-4 A-3 A-2; back A-5; landed A-6#7"; got != want {
		t.Fatalf("Now = %s, want %s", got, want)
	}

	if one := n.Tasks[1]; one.Note != "mine" || !slices.Contains(one.Yours, YoursNote) || one.PR != 11 ||
		!one.JoinedAt.Equal(monNoon.Add(2*time.Hour)) {
		t.Errorf("A-1 = %+v", one)
	}

	if off := n.PutOff[0]; off.Reason != "second" || off.Stage != "in review" ||
		!off.At.Equal(monNoon.Add(9*time.Hour)) {
		t.Errorf("A-4 = %+v", off)
	}

	if n.LastDay != mon || n.SentBack[0].Reason != "not mine" {
		t.Errorf("last day %s, sent back %+v", n.LastDay, n.SentBack)
	}

	// one row of Now's own ends the reading of the Day's: an older f10 that
	// still writes them changes nothing
	events = append(events, timed(proposedNow(pr("A-10", 20)), proposed(mon, pr("A-11", 21)))...)
	if got := shown(
		FoldNow(events),
	); !strings.HasPrefix(
		got,
		"A-10 OLD-2 A-1 A-7(closed) A-8; off A-4 A-3 A-2; back A-5",
	) {
		t.Errorf("with a row of its own: %s", got)
	}
}

// A Day saved ahead of its date adds its tasks, and takes in what was put
// off to a date before it, as it would have.
func TestNowTakesADaySavedAhead(t *testing.T) {
	n := FoldNow(timed(
		proposed(mon, pr("A-1", 11), pr("A-2", 12), pr("A-3", 13)),
		moved(mon, "A-2", tue, "", nil), moved(mon, "A-3", "2027-01-28", "", nil),
		proposed(thu, pr("A-9", 19), pr("A-1", 11)),
	))

	if got := shown(n); got != "A-1 A-2 A-9; off A-3" {
		t.Errorf("Now = %s", got)
	}

	if n.LastDay != thu {
		t.Errorf("last day = %s", n.LastDay)
	}
}

// The Day a task was carried into names it still, with what was set on it.
func TestNowTakesATaskCarriedIntoTheLastDay(t *testing.T) {
	tuesday := proposed(tue, pr("A-2", 12))
	tuesday.At = monNoon.AddDate(0, 0, 1)

	n := FoldNow(timed(
		proposed(mon, pr("A-1", 11)), note(mon, "A-1", "mine"), moved(mon, "A-1", tue, "late", nil), tuesday,
	))

	if got := shown(n); got != "A-1 A-2" {
		t.Fatalf("Now = %s", got)
	}

	if one := n.Tasks[0]; one.Note != "mine" || one.Carried != nil || !slices.Contains(one.Yours, YoursAdded) {
		t.Errorf("A-1 = %+v", one)
	}
}

// Which Day is the latest is read in the zone the Day was saved in. One
// saved half an hour past midnight in Berlin is that date's, though it is
// still the day before in UTC, and every reader starts from it.
func TestTheLatestDayIsReadInItsOwnZone(t *testing.T) {
	monday, tuesday := proposed(mon, pr("A-1", 11)), proposed(tue, pr("A-2", 12))
	monday.At = monNoon
	tuesday.At = time.Date(2026, 12, 28, 23, 30, 0, 0, time.UTC)

	for _, zone := range []string{"UTC", "Pacific/Kiritimati", "Pacific/Pago_Pago"} {
		loc, err := time.LoadLocation(zone)
		if err != nil {
			t.Skip("no zone data on this machine")
		}

		inZone(t, loc)

		if got := shown(FoldNow([]ledger.Event{monday, tuesday})); got != "A-2" {
			t.Errorf("read in %s: %s, want Tuesday's Day alone", zone, got)
		}
	}
}

// A finish or a close recorded after the last Day placed the task ends it,
// though no row of Now's own exists yet.
func TestWhatEndedSinceTheLastDayIsNotOnTheTable(t *testing.T) {
	n := FoldNow(timed(
		tracked("A-4", "closed"),
		proposed(mon, pr("A-1", 11), pr("A-2", 12), pr("A-3", 13), pr("A-4", 14)),
		moved(mon, "A-3", tue, "", nil),
		finish("A-1", ""), tracked("A-2", "closed"), tracked("A-3", "closed"),
	))

	if got := shown(n); got != "A-4; settled A-1 A-2 A-3; landed A-1#0" {
		t.Errorf("Now = %s", got)
	}
}

// A proposal used to call the tasks to begin with "start today". They read as
// "to start", and so does a person's own pick of that group. The same words
// typed where no proposal used them are the person's.
func TestTheOldGroupToStartIsRenamed(t *testing.T) {
	t.Parallel()

	grouped := func(task, group string) ledger.Event {
		return editedNow(task, func(e *f10v1.NowEdited) { e.Change = &f10v1.NowEdited_Group{Group: group} })
	}
	old := ledger.MustEvent(ledger.NowProposed, &ledger.NowProposedPayload{
		Groups: []*f10v1.DayGroup{{Name: "start today", Reason: "picked this morning"}},
		Tasks:  []*f10v1.DayItem{{Task: "FT-1", Group: "start today"}, {Task: "FT-2", Group: "read closely"}},
	})
	inDay := ledger.MustEvent(ledger.DayProposed, &ledger.DayProposedPayload{
		Day: "2026-12-28", Zone: "UTC", Tasks: []*f10v1.DayItem{{Task: "FT-1", Group: "Start today"}, {Task: "FT-2"}},
	})

	for name, c := range map[string]struct {
		events []ledger.Event
		want   string
	}{
		"proposed, and picked":           {[]ledger.Event{old, grouped("FT-2", "start today")}, "to start, to start"},
		"proposed for a Day":             {[]ledger.Event{inDay, grouped("FT-2", "start today")}, "to start, to start"},
		"typed, and never in a proposal": {[]ledger.Event{proposedNow(&f10v1.DayItem{Task: "FT-1"}, &f10v1.DayItem{Task: "FT-2"}), grouped("FT-2", "start today")}, ", start today"},
	} {
		n := FoldNow(timed(c.events...))

		var groups []string
		for _, task := range n.Tasks {
			groups = append(groups, task.Group)
		}

		if got := strings.Join(groups, ", "); got != c.want {
			t.Errorf("%s: groups = %q, want %q", name, got, c.want)
		}
	}

	if n := FoldNow(
		timed(old),
	); len(n.Groups) != 1 ||
		n.Groups[0] != (Group{Name: "to start", Reason: "picked this morning"}) {
		t.Errorf("groups = %+v, want the reason kept under the new name", n.Groups)
	}
}
