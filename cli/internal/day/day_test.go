package day

import (
	"slices"
	"strings"
	"testing"
	"time"

	"google.golang.org/protobuf/types/known/timestamppb"

	f10v1 "github.com/amberpixels/f10/cli/gen/f10/v1"
	"github.com/amberpixels/f10/cli/internal/ledger"
)

const (
	mon = "2026-12-28"
	tue = "2026-12-29"
	wed = "2026-12-30"
	thu = "2026-12-31"
)

func item(task, group string, after ...string) *f10v1.DayItem {
	return &f10v1.DayItem{Task: task, Group: group, After: after, Pr: int32(len(task)) + 100}
}

func proposed(day string, items ...*f10v1.DayItem) ledger.Event {
	return ledger.MustEvent(ledger.DayProposed, &ledger.DayProposedPayload{
		Day: day, Zone: "Europe/Berlin", Tasks: items,
		Groups: []*f10v1.DayGroup{{Name: "merge now", Reason: "green and reviewed"}},
	})
}

func leftOut(e ledger.Event, task, reason string) ledger.Event {
	p, _ := ledger.Decode[*ledger.DayProposedPayload](e)
	p.LeftOut = append(p.LeftOut, &f10v1.DayLeftOut{Task: task, Reason: reason})

	return ledger.MustEvent(ledger.DayProposed, p)
}

func edited(day, task string, change func(*f10v1.DayEdited)) ledger.Event {
	e := &f10v1.DayEdited{Day: day, Task: task}
	change(e)

	return ledger.MustEvent(ledger.DayEdited, e)
}

func order(day string, tasks ...string) ledger.Event {
	return edited(day, "", func(e *f10v1.DayEdited) {
		e.Change = &f10v1.DayEdited_Order{Order: &f10v1.DayOrder{Tasks: tasks}}
	})
}

func group(day, task, name string) ledger.Event {
	return edited(day, task, func(e *f10v1.DayEdited) { e.Change = &f10v1.DayEdited_Group{Group: name} })
}

func note(day, task, text string) ledger.Event {
	return edited(day, task, func(e *f10v1.DayEdited) { e.Change = &f10v1.DayEdited_Note{Note: text} })
}

func added(day, task string) ledger.Event {
	return edited(day, task, func(e *f10v1.DayEdited) {
		e.Change = &f10v1.DayEdited_Added{Added: &f10v1.DayItem{Task: task, Group: "merge now"}}
	})
}

func removed(day, task, reason string) ledger.Event {
	return edited(day, task, func(e *f10v1.DayEdited) { e.Change = &f10v1.DayEdited_Removed{Removed: reason} })
}

func before(hour int) *f10v1.DayWindow {
	return &f10v1.DayWindow{
		End:  timestamppb.New(time.Date(2026, 12, 29, hour, 0, 0, 0, time.UTC)),
		Zone: "Europe/Berlin",
	}
}

func windowed(day, task string, w *f10v1.DayWindow) ledger.Event {
	return edited(day, task, func(e *f10v1.DayEdited) { e.Change = &f10v1.DayEdited_Window{Window: w} })
}

func moved(day, task, to, reason string, w *f10v1.DayWindow) ledger.Event {
	return ledger.MustEvent(ledger.DayTaskMoved, &ledger.DayTaskMovedPayload{
		Day: day, Task: task, To: to, Reason: reason, Window: w, Stage: "in review", Next: "merge",
	})
}

func landed(day, task, state string) ledger.Event {
	return ledger.MustEvent(ledger.DayTaskLanded, &ledger.DayTaskLandedPayload{
		Day: day, Task: task, Pr: 7, State: state, At: timestamppb.New(time.Date(2026, 12, 29, 9, 0, 0, 0, time.UTC)),
	})
}

func ids(tasks []Task) string {
	out := make([]string, len(tasks))
	for i, t := range tasks {
		out[i] = t.ID
	}

	return strings.Join(out, " ")
}

func find(t *testing.T, d Day, id string) Task {
	t.Helper()

	for _, task := range d.Tasks {
		if task.ID == id {
			return task
		}
	}

	t.Fatalf("%s is not in the Day: %s", id, ids(d.Tasks))

	return Task{}
}

func TestAProposalAloneIsTheDay(t *testing.T) {
	t.Parallel()

	d := Read([]ledger.Event{
		leftOut(proposed(mon, item("FT-1", "merge now"), item("FT-2", "waiting", "FT-1")), "FT-9", "not reviewed yet"),
	}).Day(mon)

	if !d.Saved || d.Zone != "Europe/Berlin" || ids(d.Tasks) != "FT-1 FT-2" || d.Next != "FT-1" {
		t.Errorf("day = %+v", d)
	}

	// a group a task names and the proposal did not list is still a group
	if len(d.Groups) != 2 || d.Groups[0].Reason == "" || d.Groups[1].Name != "waiting" {
		t.Errorf("groups = %+v", d.Groups)
	}

	// a proposal's own left-out list is no longer part of the Day
	if len(d.LeftOut) != 0 {
		t.Errorf("left out = %+v", d.LeftOut)
	}

	if got := Read(nil).Day(mon); got.Saved || len(got.Tasks) != 0 {
		t.Errorf("no rows = %+v", got)
	}
}

func TestEachEditChangesItsField(t *testing.T) {
	t.Parallel()

	d := Read([]ledger.Event{
		proposed(mon, item("FT-1", "merge now"), item("FT-2", "merge now"), item("FT-3", "merge now")),
		group(mon, "FT-1", "read closely"),
		note(mon, "ft-1", "touches billing"),
		edited(mon, "FT-2", func(e *f10v1.DayEdited) {
			e.Change = &f10v1.DayEdited_After{After: &f10v1.DayAfter{Tasks: []string{"FT-3"}}}
		}),
		windowed(mon, "FT-2", before(7)),
		added(mon, "FT-8"),
		removed(mon, "FT-3", "not today"),
		order(mon, "FT-8", "FT-2", "FT-1"),
	}).Day(mon)

	if ids(d.Tasks) != "FT-8 FT-2 FT-1" {
		t.Errorf("order = %s", ids(d.Tasks))
	}

	one := find(t, d, "FT-1")
	if one.Group != "read closely" || one.Note != "touches billing" ||
		!slices.Equal(one.Yours, []string{"group", "note"}) {
		t.Errorf("FT-1 = %+v", one)
	}

	two := find(t, d, "FT-2")
	if !slices.Equal(two.After, []string{"FT-3"}) || two.Window.GetZone() != "Europe/Berlin" ||
		!slices.Equal(two.Yours, []string{"after", "window"}) {
		t.Errorf("FT-2 = %+v", two)
	}

	if !slices.Equal(find(t, d, "FT-8").Yours, []string{"added"}) {
		t.Errorf("FT-8 = %+v", find(t, d, "FT-8"))
	}

	if len(d.LeftOut) != 1 || d.LeftOut[0] != (Out{Task: "FT-3", Reason: "not today", Yours: true}) {
		t.Errorf("left out = %+v", d.LeftOut)
	}

	// FT-2 waits on FT-3, which is outside the Day, so nothing holds it back
	if d.Next != "FT-8" {
		t.Errorf("next = %q", d.Next)
	}
}

// A later proposal changes only what the person left alone.
func TestALaterProposalKeepsWhatThePersonChanged(t *testing.T) {
	t.Parallel()

	second := proposed(mon, item("FT-1", "merge now"), item("FT-2", "merge now"), item("FT-3", "waiting"))
	p, _ := ledger.Decode[*ledger.DayProposedPayload](second)
	p.Tasks[0].Note, p.Tasks[1].Note = "the agent's note", "fresh"
	second = ledger.MustEvent(ledger.DayProposed, p)

	d := Read([]ledger.Event{
		proposed(mon, item("FT-1", "merge now"), item("FT-2", "merge now"), item("FT-3", "merge now")),
		note(mon, "FT-1", "mine"),
		group(mon, "FT-1", "deploy alone"),
		removed(mon, "FT-3", "no"),
		added(mon, "FT-8"),
		second,
	}).Day(mon)

	one := find(t, d, "FT-1")
	if one.Note != "mine" || one.Group != "deploy alone" {
		t.Errorf("FT-1 = %+v, want the person's note and group", one)
	}

	if find(t, d, "FT-2").Note != "fresh" {
		t.Errorf("FT-2 = %+v, want the new proposal's note", find(t, d, "FT-2"))
	}

	// FT-3 stays out though the proposal names it again, and FT-8 stays in
	if ids(d.Tasks) != "FT-1 FT-2 FT-8" || len(d.LeftOut) != 1 || d.LeftOut[0].Task != "FT-3" {
		t.Errorf("tasks = %s, left out = %+v", ids(d.Tasks), d.LeftOut)
	}

	back := Read([]ledger.Event{
		proposed(tue, item("FT-3", "merge now")),
		removed(tue, "FT-3", "no"),
		added(tue, "FT-3"),
	}).Day(tue)
	if ids(back.Tasks) != "FT-3" || len(back.LeftOut) != 0 {
		t.Errorf("added back = %s, left out %+v", ids(back.Tasks), back.LeftOut)
	}
}

func TestAReorderHoldsAndANewTaskFollowsWhatItMust(t *testing.T) {
	t.Parallel()

	rows := []ledger.Event{
		proposed(mon, item("FT-1", "merge now"), item("FT-2", "merge now"), item("FT-3", "merge now")),
		order(mon, "FT-3", "FT-1", "FT-2"),
	}

	follows := Read(append(slices.Clone(rows),
		proposed(mon, item("FT-1", "merge now"), item("FT-5", "merge now", "FT-3"), item("FT-2", "merge now"),
			item("FT-3", "merge now"), item("FT-6", "merge now")),
	)).Day(mon)

	if ids(follows.Tasks) != "FT-3 FT-5 FT-1 FT-2 FT-6" {
		t.Errorf("order = %s, want FT-5 after FT-3 and FT-6 last", ids(follows.Tasks))
	}

	// with no reorder the newest proposal's order is the Day's
	plain := Read([]ledger.Event{
		proposed(mon, item("FT-1", "merge now"), item("FT-2", "merge now")),
		proposed(mon, item("FT-2", "merge now"), item("FT-1", "merge now")),
	}).Day(mon)
	if ids(plain.Tasks) != "FT-2 FT-1" {
		t.Errorf("order = %s", ids(plain.Tasks))
	}
}

func TestAMovedTaskLeavesItsDayAndComesBack(t *testing.T) {
	t.Parallel()

	rows := []ledger.Event{
		proposed(mon, item("FT-1", "merge now"), item("FT-2", "merge now")),
		moved(mon, "FT-2", tue, "users are on", before(7)),
	}
	l := Read(rows)

	from := l.Day(mon)
	if ids(from.Tasks) != "FT-1" || len(from.Moved) != 1 || from.Moved[0].To != tue ||
		from.Moved[0].Reason != "users are on" || from.Moved[0].Stage != "in review" {
		t.Errorf("monday = %s, moved %+v", ids(from.Tasks), from.Moved)
	}

	// read with no Day saved: the task is there by its move alone
	to := l.Day(tue)
	two := find(t, to, "FT-2")

	if to.Saved || two.Carried == nil || two.Carried.From != mon || two.Carried.Reason != "users are on" ||
		two.Carried.Next != "merge" || two.Window.GetEnd() == nil || two.PR != 104 || two.Group != "merge now" {
		t.Errorf("tuesday = %+v, task %+v", to, two)
	}

	// two dates skipped: it is carried into whichever is read
	if got := l.Day(thu); ids(got.Tasks) != "FT-2" || got.Tasks[0].Carried == nil {
		t.Errorf("thursday = %+v", got)
	}

	// once tuesday is saved it holds the task, and thursday no longer does
	saved := Read(append(slices.Clone(rows), proposed(tue, item("FT-3", "merge now"))))
	if got := saved.Day(thu); len(got.Tasks) != 0 {
		t.Errorf("thursday after tuesday was saved = %s", ids(got.Tasks))
	}

	if got := saved.Day(tue); ids(got.Tasks) != "FT-2 FT-3" {
		t.Errorf("tuesday = %s, want the carried task first", ids(got.Tasks))
	}

	// it has not reached a date before the one it moved to
	if got := Read(append(slices.Clone(rows[:1]), moved(mon, "FT-2", wed, "", nil))).Day(tue); len(got.Tasks) != 0 {
		t.Errorf("tuesday, moved to wednesday = %s", ids(got.Tasks))
	}
}

// A proposal can neither drop a carried task nor rewrite why and when.
func TestACarriedTaskIsThePersons(t *testing.T) {
	t.Parallel()

	base := []ledger.Event{
		proposed(mon, item("FT-1", "merge now"), item("FT-2", "merge now")),
		moved(mon, "FT-2", tue, "users are on", before(7)),
	}

	listed := proposed(tue, item("FT-1", "merge now"), item("FT-2", "read closely"))
	p, _ := ledger.Decode[*ledger.DayProposedPayload](listed)
	p.Tasks[1].Window = before(15)
	otherWindow := ledger.MustEvent(ledger.DayProposed, p)

	for name, c := range map[string]struct {
		proposal ledger.Event
		order    string
		group    string
	}{
		"listed":           {listed, "FT-1 FT-2", "read closely"},
		"left out":         {leftOut(proposed(tue, item("FT-1", "merge now")), "FT-2", "later"), "FT-2 FT-1", "merge now"},
		"a different time": {otherWindow, "FT-1 FT-2", "read closely"},
	} {
		d := Read(append(slices.Clone(base), c.proposal)).Day(tue)
		two := find(t, d, "FT-2")

		if ids(d.Tasks) != c.order || two.Group != c.group || two.Carried == nil ||
			two.Carried.Reason != "users are on" || two.Window.GetEnd().AsTime().Hour() != 7 ||
			!slices.Contains(two.Yours, YoursWindow) || len(d.LeftOut) != 0 {
			t.Errorf("%s: tasks %s, FT-2 %+v, left out %+v", name, ids(d.Tasks), two, d.LeftOut)
		}
	}

	// the person can still change the time, remove it, or put it off again
	changed := Read(append(slices.Clone(base), listed, windowed(tue, "FT-2", before(15)))).Day(tue)
	if find(t, changed, "FT-2").Window.GetEnd().AsTime().Hour() != 15 {
		t.Errorf("window = %v", find(t, changed, "FT-2").Window)
	}

	gone := Read(append(slices.Clone(base), listed, removed(tue, "FT-2", "dropped"))).Day(tue)
	if ids(gone.Tasks) != "FT-1" || len(gone.LeftOut) != 1 {
		t.Errorf("removed = %s, %+v", ids(gone.Tasks), gone.LeftOut)
	}

	again := Read(append(slices.Clone(base), listed, moved(tue, "FT-2", wed, "still on", nil)))
	if d := again.Day(tue); ids(d.Tasks) != "FT-1" || len(d.Moved) != 1 {
		t.Errorf("moved again: tuesday = %s, %+v", ids(d.Tasks), d.Moved)
	}

	if two := find(t, again.Day(wed), "FT-2"); two.Carried.From != tue || two.Carried.Reason != "still on" {
		t.Errorf("moved again: wednesday = %+v", two.Carried)
	}
}

func TestALandedTaskIsFinishedInTheDayThatListedIt(t *testing.T) {
	t.Parallel()

	l := Read([]ledger.Event{
		proposed(mon, item("FT-1", "merge now"), item("FT-2", "merge now", "FT-1"), item("FT-3", "merge now")),
		proposed(tue, item("FT-4", "merge now")),
		// recorded a day late, for the Day that listed it
		landed(mon, "FT-1", Merged),
		landed(mon, "FT-3", ClosedLanded),
	})

	d := l.Day(mon)
	if find(t, d, "FT-1").State != Finished || find(t, d, "FT-1").LandedAt.IsZero() ||
		find(t, d, "FT-3").State != Closed || d.Next != "FT-2" {
		t.Errorf("monday = %+v", d.Tasks)
	}

	if d.Later != tue || l.Day(tue).Earlier != mon || l.Day(tue).Later != "" {
		t.Errorf("neighbours: %q, %q", d.Later, l.Day(tue).Earlier)
	}

	// a carried task settled in the Day it reached goes no further
	carried := Read([]ledger.Event{
		proposed(mon, item("FT-2", "merge now")),
		moved(mon, "FT-2", tue, "", nil),
		landed(tue, "FT-2", Merged),
	})
	if two := find(t, carried.Day(tue), "FT-2"); two.State != Finished {
		t.Errorf("tuesday = %+v", two)
	}

	if got := carried.Day(wed); len(got.Tasks) != 0 {
		t.Errorf("wednesday = %s, want nothing carried on", ids(got.Tasks))
	}
}

func TestTasksWaitingOnEachOtherAreNeverNext(t *testing.T) {
	t.Parallel()

	d := Read([]ledger.Event{
		proposed(mon, item("FT-1", "merge now", "FT-2"), item("FT-2", "merge now", "FT-1")),
	}).Day(mon)
	if d.Next != "" {
		t.Errorf("next = %q", d.Next)
	}
}

func TestRowsOfAnotherKindOrDateStayOut(t *testing.T) {
	t.Parallel()

	bad := proposed("not a date", item("FT-7", "merge now"))
	other := ledger.MustEvent(ledger.TaskFinished, &ledger.TaskFinishedPayload{Args: []string{"FT-1"}})

	l := Read([]ledger.Event{bad, other, proposed(tue, item("FT-1", "merge now"))})
	if got := l.Saved(); !slices.Equal(got, []string{tue}) {
		t.Errorf("saved = %v", got)
	}

	if len(l.Day(mon).Tasks) != 0 {
		t.Errorf("monday = %+v", l.Day(mon))
	}
}

func TestPendingIsTodayAndTheRecentSavedDays(t *testing.T) {
	t.Parallel()

	noPR := item("FT-5", "merge now")
	noPR.Pr = 0

	l := Read([]ledger.Event{
		proposed("2026-12-01", item("FT-0", "merge now")),
		proposed(mon, item("FT-1", "merge now"), item("FT-2", "merge now"), noPR),
		landed(mon, "FT-2", Merged),
		proposed(wed, item("FT-3", "merge now"), noPR),
	})

	got := l.Pending(wed, 7)
	want := []Pending{{mon, "FT-1", 104, Planned}, {wed, "FT-3", 104, Planned}, {wed, "FT-5", 0, Planned}}

	if !slices.Equal(got, want) {
		t.Errorf("pending = %+v, want %+v", got, want)
	}
}

func TestMovedOpenIsWhatWasPutOffAndNotSettled(t *testing.T) {
	t.Parallel()

	got := Read([]ledger.Event{
		proposed(mon, item("FT-1", "merge now"), item("FT-2", "merge now"), item("FT-3", "merge now"),
			item("FT-4", "merge now")),
		moved(mon, "FT-1", tue, "open", before(7)),
		moved(mon, "FT-2", tue, "landed", nil),
		moved(mon, "FT-3", tue, "first", nil),
		moved(mon, "FT-4", tue, "undone", nil),
		added(mon, "FT-4"),
		landed(tue, "FT-2", Merged),
		moved(tue, "FT-3", wed, "second", nil),
	}).MovedOpen()

	if len(got) != 2 || got[0].Task != "FT-1" || got[0].From != mon || got[0].Window == nil ||
		got[1].Task != "FT-3" || got[1].Reason != "second" || got[1].To != wed {
		t.Errorf("moved = %+v", got)
	}
}

// A request closed unmerged can be reopened: its task stays asked about,
// a later merge finishes it, and the close settles no move.
func TestAClosedRequestIsNotSettled(t *testing.T) {
	t.Parallel()

	rows := []ledger.Event{
		proposed(mon, item("FT-1", "merge now"), item("FT-2", "merge now")),
		landed(mon, "FT-1", ClosedLanded),
		moved(mon, "FT-2", tue, "later", nil),
		landed(mon, "FT-2", ClosedLanded),
	}
	l := Read(rows)

	if got := l.Pending(mon, 7); len(got) != 1 || got[0].Task != "FT-1" || got[0].State != Closed {
		t.Errorf("pending = %+v, want the closed task still asked about", got)
	}

	if two := find(t, l.Day(tue), "FT-2"); two.Carried == nil {
		t.Errorf("tuesday = %+v, want the task carried though its request was closed", two)
	}

	if open := l.MovedOpen(); len(open) != 1 || open[0].Task != "FT-2" {
		t.Errorf("moved open = %+v", open)
	}

	merged := Read(append(slices.Clone(rows), landed(mon, "FT-1", Merged)))
	if one := find(t, merged.Day(mon), "FT-1"); one.State != Finished {
		t.Errorf("FT-1 after the merge = %+v", one)
	}
}

// What the person set on a task the day it left goes with it.
func TestACarriedTaskKeepsWhatThePersonSetOnIt(t *testing.T) {
	t.Parallel()

	rows := []ledger.Event{
		proposed(mon, item("FT-1", "merge now"), item("FT-2", "merge now")),
		note(mon, "FT-2", "run the backfill first"),
		group(mon, "FT-2", "deploy alone"),
		moved(mon, "FT-2", tue, "", nil),
	}

	for name, l := range map[string]Log{
		"no Day saved":        Read(rows),
		"a proposal lists it": Read(append(slices.Clone(rows), proposed(tue, item("FT-2", "merge now")))),
	} {
		two := find(t, l.Day(tue), "FT-2")
		if two.Note != "run the backfill first" || two.Group != "deploy alone" ||
			!slices.Equal(two.Yours, []string{"group", "note"}) {
			t.Errorf("%s: FT-2 = %+v", name, two)
		}
	}

	// a note written on the new day wins over the one it came with
	again := Read(append(slices.Clone(rows), note(tue, "FT-2", "backfill ran")))
	if two := find(
		t,
		again.Day(tue),
		"FT-2",
	); two.Note != "backfill ran" ||
		!slices.Equal(two.Yours, []string{"group", "note"}) {
		t.Errorf("a new note: FT-2 = %+v", two)
	}
}

// A task moved and then added back the same day never left it.
func TestATaskAddedBackIsNotCarried(t *testing.T) {
	t.Parallel()

	l := Read([]ledger.Event{
		proposed(mon, item("FT-1", "merge now"), item("FT-2", "merge now")),
		moved(mon, "FT-2", tue, "by mistake", before(7)),
		added(mon, "FT-2"),
	})

	if d := l.Day(mon); ids(d.Tasks) != "FT-1 FT-2" || len(d.Moved) != 0 {
		t.Errorf("monday = %s, moved %+v", ids(d.Tasks), d.Moved)
	}

	if d := l.Day(tue); len(d.Tasks) != 0 {
		t.Errorf("tuesday = %s, want nothing carried", ids(d.Tasks))
	}
}

func TestALabelIsTheProposalsAlone(t *testing.T) {
	labelled := func(task, label string) *f10v1.DayItem {
		it := item(task, "merge now")
		it.Label = label

		return it
	}

	log := Read([]ledger.Event{
		proposed(mon, labelled("FT-1", "theme"), labelled("FT-2", "layout")),
		added(mon, "FT-3"),
		proposed(mon, labelled("FT-1", "dark theme"), labelled("FT-2", "layout")),
		moved(mon, "FT-2", tue, "not today", nil),
	})

	d := log.Day(mon)
	if got := find(t, d, "FT-1").Label; got != "dark theme" {
		t.Errorf("a later proposal's label: %q", got)
	}

	if got := find(t, d, "FT-3").Label; got != "" {
		t.Errorf("a task a person added has no label: %q", got)
	}

	if got := find(t, log.Day(tue), "FT-2").Label; got != "layout" {
		t.Errorf("a carried task keeps its label: %q", got)
	}
}
