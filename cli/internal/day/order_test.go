package day

import (
	"slices"
	"testing"
	"time"

	"google.golang.org/protobuf/types/known/timestamppb"

	f10v1 "github.com/amberpixels/f10/cli/gen/f10/v1"
	"github.com/amberpixels/f10/cli/internal/ledger"
	"github.com/amberpixels/f10/cli/internal/lookaround"
)

var noon = time.Date(2026, 12, 28, 12, 0, 0, 0, time.UTC)

func at(hour int) *timestamppb.Timestamp {
	return timestamppb.New(time.Date(2026, 12, 28, hour, 0, 0, 0, time.UTC))
}

func fact(step string, size int, holds ...string) Fact {
	return Fact{Known: true, Step: step, Lines: size, Holds: holds}
}

// with sets fields a proposal's item carries beyond its task and group.
func with(it *f10v1.DayItem, set func(*f10v1.DayItem)) *f10v1.DayItem {
	set(it)

	return it
}

func arranged(date string, facts map[string]Fact, events ...ledger.Event) Day {
	d := Read(events).Day(date)
	Arrange(&d, facts, noon)

	return d
}

func TestArrangeOrdersByTheFacts(t *testing.T) {
	t.Parallel()

	ready, reviewed, built := lookaround.StepReady, lookaround.StepReviewed, lookaround.StepBuilt

	for _, c := range []struct {
		name  string
		items []*f10v1.DayItem
		facts map[string]Fact
		want  string
	}{
		{
			"a green reviewed request comes before a large one in review, whatever its group",
			[]*f10v1.DayItem{item("FT-1", "merge now"), item("FT-2", "waiting")},
			map[string]Fact{"FT-1": fact(reviewed, 900), "FT-2": fact(ready, 40)},
			"FT-2 FT-1",
		},
		{
			"a conflict and changes requested stay inside their step",
			[]*f10v1.DayItem{item("FT-1", ""), item("FT-2", ""), item("FT-3", ""), item("FT-4", "")},
			map[string]Fact{
				"FT-1": fact(built, 10),
				"FT-2": fact(reviewed, 10, lookaround.HoldConflict),
				"FT-3": fact(reviewed, 500),
				"FT-4": fact(reviewed, 10, lookaround.HoldChangesRequested),
			},
			"FT-3 FT-2 FT-4 FT-1",
		},
		{
			"checks still running are not waiting, and a missing review is",
			[]*f10v1.DayItem{item("FT-1", ""), item("FT-2", ""), item("FT-3", "")},
			map[string]Fact{
				"FT-1": fact(reviewed, 10, lookaround.HoldReview),
				"FT-2": fact(built, 10),
				"FT-3": fact(reviewed, 10, lookaround.HoldChecksRunning),
			},
			"FT-3 FT-2 FT-1",
		},
		{
			"the person's word comes first, and its prerequisite with it",
			[]*f10v1.DayItem{
				item("FT-1", ""), item("FT-2", ""),
				with(item("FT-3", "", "FT-2"), func(it *f10v1.DayItem) { it.Must = true }),
			},
			map[string]Fact{
				"FT-1": fact(ready, 10),
				"FT-2": fact(reviewed, 10, lookaround.HoldReview),
				"FT-3": fact(built, 10),
			},
			"FT-2 FT-3 FT-1",
		},
		{
			"a window that closes today is a must, the earlier end first",
			[]*f10v1.DayItem{
				item("FT-1", ""),
				with(item("FT-2", ""), func(it *f10v1.DayItem) { it.Window = &f10v1.DayWindow{End: at(17), Zone: "UTC"} }),
				with(item("FT-3", ""), func(it *f10v1.DayItem) { it.Window = &f10v1.DayWindow{End: at(9), Zone: "UTC"} }),
			},
			map[string]Fact{"FT-1": fact(ready, 10), "FT-2": fact(built, 10), "FT-3": fact(built, 10)},
			"FT-3 FT-2 FT-1",
		},
		{
			"a task with a start time and one that deploys alone keep their place",
			[]*f10v1.DayItem{
				with(item("FT-1", ""), func(it *f10v1.DayItem) { it.Alone = true }),
				item("FT-2", ""),
				item("FT-3", ""),
				with(item("FT-4", ""), func(it *f10v1.DayItem) {
					it.Window = &f10v1.DayWindow{Start: at(16), End: at(17), Zone: "UTC"}
				}),
				item("FT-5", ""),
			},
			map[string]Fact{
				"FT-1": fact(built, 10), "FT-2": fact(built, 10), "FT-3": fact(reviewed, 10),
				"FT-4": fact(ready, 10), "FT-5": fact(ready, 10),
			},
			"FT-1 FT-5 FT-3 FT-4 FT-2",
		},
		{
			"a task that must land after a pinned one stays behind it, however ready it is",
			[]*f10v1.DayItem{
				item("FT-1", ""),
				with(item("FT-2", ""), func(it *f10v1.DayItem) { it.Alone = true }),
				with(item("FT-3", "", "FT-2"), func(it *f10v1.DayItem) { it.Must = true }),
			},
			map[string]Fact{"FT-1": fact(built, 10), "FT-2": fact(built, 10), "FT-3": fact(ready, 10)},
			"FT-2 FT-3 FT-1",
		},
		{
			"what a pinned task must follow comes before it, and the pinned one is not moved",
			[]*f10v1.DayItem{
				with(item("FT-1", "", "FT-3"), func(it *f10v1.DayItem) { it.Alone = true }),
				item("FT-2", ""),
				item("FT-3", ""),
			},
			map[string]Fact{"FT-1": fact(ready, 10), "FT-2": fact(ready, 10), "FT-3": fact(built, 10)},
			"FT-3 FT-1 FT-2",
		},
		{
			"a dependent already behind its prerequisite does not move, and one before it does",
			[]*f10v1.DayItem{item("FT-1", "", "FT-3"), item("FT-2", ""), item("FT-3", "")},
			map[string]Fact{"FT-1": fact(ready, 10), "FT-2": fact(reviewed, 10), "FT-3": fact(built, 10)},
			"FT-3 FT-1 FT-2",
		},
		{
			"the smaller change first, then the proposal's order",
			[]*f10v1.DayItem{item("FT-1", ""), item("FT-2", ""), item("FT-3", "")},
			map[string]Fact{"FT-1": fact(ready, 300), "FT-2": fact(ready, 20), "FT-3": fact(ready, 20)},
			"FT-2 FT-3 FT-1",
		},
		{
			"a task the board does not hold goes last",
			[]*f10v1.DayItem{item("FT-1", ""), item("FT-2", "")},
			map[string]Fact{"FT-2": fact(lookaround.StepIdea, 0)},
			"FT-2 FT-1",
		},
	} {
		if got := ids(arranged(mon, c.facts, proposed(mon, c.items...)).Tasks); got != c.want {
			t.Errorf("%s: order = %s, want %s", c.name, got, c.want)
		}
	}
}

func TestArrangeMovesATaskWhenItsFactsChange(t *testing.T) {
	t.Parallel()

	events := []ledger.Event{proposed(mon,
		item("FT-1", "read closely"),
		with(item("FT-2", "waiting"), func(it *f10v1.DayItem) {
			it.Note, it.NoteWhile = "conflicts with main", []string{lookaround.HoldConflict}
		}),
	)}

	before := arranged(mon, map[string]Fact{
		"FT-1": fact(lookaround.StepReviewed, 10),
		"FT-2": fact(lookaround.StepReviewed, 10, lookaround.HoldConflict),
	}, events...)

	two := find(t, before, "FT-2")
	if ids(before.Tasks) != "FT-1 FT-2" || two.Group != GroupSettleFirst || two.NoteOutdated {
		t.Errorf("with the conflict: %s, FT-2 %+v", ids(before.Tasks), two)
	}

	// the same rows, read again once the branch is caught up and green
	after := arranged(mon, map[string]Fact{
		"FT-1": fact(lookaround.StepReviewed, 10),
		"FT-2": fact(lookaround.StepReady, 10),
	}, events...)

	two = find(t, after, "FT-2")
	if ids(after.Tasks) != "FT-2 FT-1" || two.Group != GroupMergeNow || !two.NoteOutdated || after.Next != "FT-2" {
		t.Errorf("caught up: %s, FT-2 %+v, next %s", ids(after.Tasks), two, after.Next)
	}

	g := after.Groups
	if len(g) != 2 || g[0].Name != GroupMergeNow || g[0].Reason == "" || g[1].Name != "read closely" {
		t.Errorf("groups = %+v", g)
	}
}

func TestArrangeKeepsWhatThePersonSet(t *testing.T) {
	t.Parallel()

	facts := map[string]Fact{
		"FT-1": fact(lookaround.StepBuilt, 10),
		"FT-2": fact(lookaround.StepReady, 10),
		"FT-3": fact(lookaround.StepReviewed, 10, lookaround.HoldReview),
	}
	base := proposed(tue, item("FT-1", ""), item("FT-2", ""), item("FT-3", ""))

	// a hand order holds against the facts, and giving it back returns to them
	hand := arranged(tue, facts, base, order(tue, "FT-1", "FT-3", "FT-2"))
	if ids(hand.Tasks) != "FT-1 FT-3 FT-2" || !hand.HandOrder {
		t.Errorf("hand order = %s, %v", ids(hand.Tasks), hand.HandOrder)
	}

	back := arranged(tue, facts, base, order(tue, "FT-1", "FT-3", "FT-2"), order(tue))
	if ids(back.Tasks) != "FT-2 FT-1 FT-3" || back.HandOrder {
		t.Errorf("order given back = %s, %v", ids(back.Tasks), back.HandOrder)
	}

	// a group the person chose stays, and so does a note they wrote
	own := arranged(tue, facts, base, group(tue, "FT-3", "after lunch"), note(tue, "FT-3", "ask Ana"))
	if three := find(t, own, "FT-3"); three.Group != "after lunch" || three.NoteOutdated {
		t.Errorf("FT-3 = %+v", three)
	}

	if three := find(t, arranged(tue, facts, base), "FT-3"); three.Group != GroupWaiting {
		t.Errorf("a missing review: group = %q", three.Group)
	}

	// the person's word sets and clears a must
	must := func(on bool) ledger.Event {
		return edited(tue, "FT-1", func(e *f10v1.DayEdited) { e.Change = &f10v1.DayEdited_Must{Must: on} })
	}

	if d := arranged(tue, facts, base, must(true)); ids(d.Tasks) != "FT-1 FT-2 FT-3" || !find(t, d, "FT-1").MustToday {
		t.Errorf("must = %s", ids(d.Tasks))
	}

	if d := arranged(tue, facts, base, must(true), must(false)); ids(d.Tasks) != "FT-2 FT-1 FT-3" {
		t.Errorf("must cleared = %s", ids(d.Tasks))
	}
}

// A task held by one that waits is not next, though it does not wait itself.
func TestNextIsNeverATaskHeldByAWaitingOne(t *testing.T) {
	t.Parallel()

	facts := map[string]Fact{
		"FT-1": fact(lookaround.StepReviewed, 10, lookaround.HoldReview),
		"FT-2": fact(lookaround.StepReady, 10),
		"FT-3": fact(lookaround.StepBuilt, 10),
	}

	d := arranged(mon, facts, proposed(mon, item("FT-1", ""), item("FT-2", "", "FT-1"), item("FT-3", "")))
	if d.Next != "FT-3" {
		t.Errorf("order = %s, next = %s, want FT-3", ids(d.Tasks), d.Next)
	}

	// with nothing else free, the waiting task itself is what comes next
	d = arranged(mon, facts, proposed(mon, item("FT-1", ""), item("FT-2", "", "FT-1")))
	if d.Next != "FT-1" {
		t.Errorf("order = %s, next = %s, want FT-1", ids(d.Tasks), d.Next)
	}
}

func TestArrangeLeavesWhatItCannotKnow(t *testing.T) {
	t.Parallel()

	events := []ledger.Event{
		proposed(mon,
			with(item("FT-1", "waiting"), func(it *f10v1.DayItem) {
				it.Note, it.NoteWhile = "conflicts with main", []string{lookaround.HoldConflict}
			}),
			item("FT-2", "merge now"), item("FT-3", "merge now"),
		),
		landed(mon, "FT-3", Merged),
	}

	d := arranged(mon, map[string]Fact{"FT-2": fact(lookaround.StepReady, 10)}, events...)

	// a task the board does not hold keeps its group and its note as written
	if one := find(t, d, "FT-1"); one.Group != "waiting" || one.NoteOutdated {
		t.Errorf("FT-1 = %+v", one)
	}

	// finished tasks lead, and the next one is the first open task
	if ids(d.Tasks) != "FT-3 FT-2 FT-1" || d.Next != "FT-2" {
		t.Errorf("order = %s, next %s", ids(d.Tasks), d.Next)
	}
}

// A task's size comes before the lines its request changes, and one not known
// counts as medium. The candidates' order leaves the size out, since there
// the higher priority leads among equal steps.
func TestSizeOrdersTheDayAndNotThePool(t *testing.T) {
	facts := map[string]Fact{
		"FT-1": {Known: true, Step: lookaround.StepReady, Size: "very large"},
		"FT-2": {Known: true, Step: lookaround.StepReady, Lines: 900},
		"FT-3": {Known: true, Step: lookaround.StepReady, Size: "medium", Lines: 20},
		"FT-4": {Known: true, Step: lookaround.StepReady, Size: "small", Lines: 3000},
	}

	d := Day{Date: "2026-12-29"}
	for _, id := range []string{"FT-1", "FT-2", "FT-3", "FT-4"} {
		d.Tasks = append(d.Tasks, Task{ID: id, State: Planned})
	}

	Arrange(&d, facts, time.Date(2026, 12, 29, 12, 0, 0, 0, time.UTC))

	var got []string
	for _, task := range d.Tasks {
		got = append(got, task.ID)
	}

	if want := []string{"FT-4", "FT-3", "FT-2", "FT-1"}; !slices.Equal(got, want) {
		t.Errorf("the Day = %v, want %v", got, want)
	}

	pool := map[string]Fact{
		"FT-1": {Known: true, Step: lookaround.StepIdea, Size: "large"},
		"FT-2": {Known: true, Step: lookaround.StepIdea, Size: "small"},
	}
	if ids := ByFacts([]string{"FT-1", "FT-2"}, pool, "", time.Now()); ids[0] != "FT-1" {
		t.Errorf("the pool = %v, want the order given", ids)
	}
}

func TestNamedGroup(t *testing.T) {
	t.Parallel()

	for name, want := range map[string]bool{
		"": false, GroupMergeNow: false, "Settle First": false, GroupWaiting: false, " in progress ": false, "read closely": true,
	} {
		if NamedGroup(name) != want {
			t.Errorf("NamedGroup(%q) = %v", name, !want)
		}
	}
}
