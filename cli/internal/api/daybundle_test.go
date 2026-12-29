package api

import (
	"slices"
	"strings"
	"testing"
	"time"

	"google.golang.org/protobuf/types/known/timestamppb"

	f10v1 "github.com/amberpixels/f10/cli/gen/f10/v1"
	"github.com/amberpixels/f10/cli/internal/day"
	"github.com/amberpixels/f10/cli/internal/forge"
	"github.com/amberpixels/f10/cli/internal/ledger"
	"github.com/amberpixels/f10/cli/internal/lookaround"
)

// bundleRows is a saved board holding one bundle: FT-1 leads, FT-2 was
// built in its branch, and FT-3 came in as request 31, merged into that
// branch. owed names who still has to accept FT-3, "" for nobody.
func bundleRows(owed string) []lookaround.Row {
	lead, rider, absorbed := dayRow("FT-1", "Lead", 11), dayRow("FT-2", "Rider", 11), dayRow("FT-3", "Absorbed", 31)
	rider.In, absorbed.In = "FT-1", "FT-1"
	absorbed.Where.PR.State = forge.Merged

	ready := &lookaround.Progress{Step: lookaround.StepReady}
	lead.Progress, rider.Progress, absorbed.Progress = ready, ready, ready

	var sign *lookaround.SignOff

	if owed != "" {
		sign = &lookaround.SignOff{Who: owed}
		waits := &lookaround.Progress{
			Step: lookaround.StepReviewed, Mover: lookaround.MoverBlocked,
			Move: "waiting for " + owed + " to sign off FT-3", Holds: []string{lookaround.HoldSignOff},
		}
		lead.Progress, absorbed.Progress = waits, waits
	}

	lead.Bundle = &lookaround.Bundle{Members: []lookaround.Member{
		{Key: "FT-1", Task: lead.Task, Progress: ready},
		{Key: "FT-2", Task: rider.Task, Progress: ready},
		{Key: "FT-3", Task: absorbed.Task, Progress: absorbed.Progress, SignOff: sign, PR: absorbed.Where.PR},
	}}

	return []lookaround.Row{lead, rider, absorbed, dayRow("FT-9", "Alone", 19)}
}

func memberIDs(t *f10v1.DayTask) string {
	ids := make([]string, 0, len(t.GetMembers()))
	for _, m := range t.GetMembers() {
		ids = append(ids, m.GetTask().GetId())
	}

	return strings.Join(ids, " ")
}

// A Day that names a bundle's lead and two of its members reads as one
// task, the lead's, which opens to every member, each once.
func TestDayFoldsABundleIntoOneTask(t *testing.T) {
	src, _ := daySrc(t, monday, bundleRows("")...)
	s := &dayService{}

	if _, err := propose(src, proposal("FT-2", "FT-9", "FT-1", "FT-3")); err != nil {
		t.Fatal(err)
	}

	d := mustDay(t, s, src, "2026-12-28")

	if got := dayIDs(d); len(d.GetTasks()) != 2 || !strings.Contains(got, "FT-1") || !strings.Contains(got, "FT-9") {
		t.Fatalf("tasks = %s, want the bundle once and the task shipped alone", got)
	}

	for _, task := range d.GetTasks() {
		switch task.GetTask().GetId() {
		case "FT-1":
			if got := memberIDs(task); got != "FT-1 FT-2 FT-3" {
				t.Errorf("members = %s, want every member once", got)
			}

			if task.GetPr().GetNumber() != 11 || task.GetMembers()[2].GetPr().GetNumber() != 31 {
				t.Errorf(
					"the bundle's request = %v, the absorbed member's = %v",
					task.GetPr(),
					task.GetMembers()[2].GetPr(),
				)
			}
		case "FT-9":
			if len(task.GetMembers()) != 0 {
				t.Errorf("a task shipped alone has members: %s", memberIDs(task))
			}
		}
	}
}

// A Day that names only a member reads as the lead's task, which keeps
// that member's note, and an edit naming the lead lands on that entry.
func TestDayNamingAMemberAloneReadsAsItsBundle(t *testing.T) {
	src, _ := daySrc(t, monday, bundleRows("")...)
	s := &dayService{}

	p := proposal("FT-2")
	p.Tasks[0].Note = "run the backfill after it lands"

	if _, err := propose(src, p); err != nil {
		t.Fatal(err)
	}

	d := mustDay(t, s, src, "2026-12-28")
	if len(d.GetTasks()) != 1 || d.GetTasks()[0].GetTask().GetId() != "FT-1" ||
		d.GetTasks()[0].GetNote() != "run the backfill after it lands" || memberIDs(d.GetTasks()[0]) != "FT-1 FT-2 FT-3" {
		t.Fatalf("day = %v, want the lead's task with the member's note", d.GetTasks())
	}

	// the page names the bundle by its lead
	if _, err := edit(src, &f10v1.DayEdited{Task: "FT-1", Change: &f10v1.DayEdited_Must{Must: true}}); err != nil {
		t.Fatalf("an edit naming the lead: %v", err)
	}

	if d = mustDay(t, s, src, "2026-12-28"); !d.GetTasks()[0].GetMust() {
		t.Errorf("the edit did not reach the entry that stands for the bundle: %v", d.GetTasks()[0])
	}
}

// With one sign-off missing the bundle waits, and its move names the task
// and the person.
func TestDayBundleWaitsForASignOff(t *testing.T) {
	src, _ := daySrc(t, monday, bundleRows("Bo")...)
	s := &dayService{}

	if _, err := propose(src, proposal("FT-1")); err != nil {
		t.Fatal(err)
	}

	task := mustDay(t, s, src, "2026-12-28").GetTasks()[0]

	if task.GetGroup() != day.GroupWaiting || task.GetProgress().GetMove() != "waiting for Bo to sign off FT-3" {
		t.Errorf("group %q, move %q; want waiting, naming FT-3 and Bo", task.GetGroup(), task.GetProgress().GetMove())
	}

	if so := task.GetMembers()[2].GetSignOff(); so.GetWho() != "Bo" || so.GetGiven() {
		t.Errorf("FT-3's sign-off = %v, want owed by Bo", so)
	}
}

// The bundle's request merging finishes the Day task and every member under
// it. A member's own request, merged into the branch, is never asked about
// and never lands its task.
func TestDayBundleLandsWithItsRequest(t *testing.T) {
	src, host := daySrc(t, monday, bundleRows("")...)
	s := &dayService{}

	if _, err := propose(src, proposal("FT-3", "FT-2")); err != nil {
		t.Fatal(err)
	}

	host.asked = nil
	host.states[31] = forge.PullState{Status: forge.Merged, MergedAt: monday.Add(-48 * time.Hour)}
	host.states[11] = forge.PullState{Status: forge.Open}

	s.check(t.Context(), src)

	for _, asked := range host.asked {
		if slices.Contains(asked, 31) {
			t.Errorf("the absorbed member's own request was asked about: %v", host.asked)
		}
	}

	d := mustDay(t, s, src, "2026-12-28")
	if len(d.GetTasks()) != 1 || d.GetTasks()[0].GetState() != f10v1.DayTaskState_DAY_TASK_STATE_PLANNED {
		t.Fatalf("before the merge = %v, want one planned task", d.GetTasks())
	}

	host.states[11] = forge.PullState{Status: forge.Merged, MergedAt: monday.Add(time.Hour)}

	s.check(t.Context(), at(src, monday.Add(2*dayCheckEvery)))

	d = mustDay(t, s, at(src, monday.Add(2*dayCheckEvery)), "2026-12-28")

	task := d.GetTasks()[0]
	if task.GetTask().GetId() != "FT-1" || task.GetState() != f10v1.DayTaskState_DAY_TASK_STATE_FINISHED {
		t.Fatalf("after the merge = %v, want the bundle finished", task)
	}

	for _, m := range task.GetMembers() {
		if m.GetProgress().GetStep() != lookaround.StepDone {
			t.Errorf("%s is %q after the bundle merged, want done", m.GetTask().GetId(), m.GetProgress().GetStep())
		}
	}
}

// What must land first names bundles too: a member reads as its lead, and a
// member never waits for its own bundle.
func TestDayAfterNamesTheBundle(t *testing.T) {
	src, _ := daySrc(t, monday, bundleRows("")...)
	s := &dayService{}

	p := proposal("FT-2", "FT-9")
	p.Tasks[0].After = []string{"FT-3"}
	p.Tasks[1].After = []string{"FT-2", "FT-3"}

	if _, err := propose(src, p); err != nil {
		t.Fatal(err)
	}

	for _, task := range mustDay(t, s, src, "2026-12-28").GetTasks() {
		var after []string
		for _, a := range task.GetAfter() {
			after = append(after, a.GetId())
		}

		want := map[string]string{"FT-1": "", "FT-9": "FT-1"}[task.GetTask().GetId()]
		if got := strings.Join(after, " "); got != want {
			t.Errorf("%s lands after %q, want %q", task.GetTask().GetId(), got, want)
		}
	}
}

// A past Day reads as it stood: its tasks are not folded.
func TestPastDayIsNotFolded(t *testing.T) {
	src, _ := daySrc(t, monday, bundleRows("")...)
	s := &dayService{}

	if _, err := propose(src, proposal("FT-2", "FT-3")); err != nil {
		t.Fatal(err)
	}

	if got := dayIDs(mustDay(t, s, at(src, monday.Add(24*time.Hour)), "2026-12-28")); got != "FT-2 FT-3" {
		t.Errorf("yesterday's tasks = %s, want them as proposed", got)
	}
}

// A member is no candidate: its lead stands for it.
func TestCandidatesLeaveMembersOut(t *testing.T) {
	src, _ := daySrc(t, monday, bundleRows("")...)
	s := &dayService{}

	if _, err := propose(src, proposal("FT-9")); err != nil {
		t.Fatal(err)
	}

	for _, c := range mustDay(t, s, src, "2026-12-28").GetCandidates() {
		if id := c.GetTask().GetId(); id == "FT-2" || id == "FT-3" {
			t.Errorf("%s is listed as a candidate beside its bundle", id)
		}
	}
}

// A member's own request can land before its lead has any request. The
// poller may have recorded that landing while the board still read the
// member as a task of its own: the bundle is not finished by it.
func TestDayBundleIsNotFinishedByAMembersOwnLanding(t *testing.T) {
	rows := bundleRows("")
	rows[0].Where.PR = nil

	src, _ := daySrc(t, monday, rows...)
	s := &dayService{}

	if _, err := propose(src, proposal("FT-3")); err != nil {
		t.Fatal(err)
	}

	if err := src.write(ledger.DayTaskLanded, ledger.Observed, "FT-3", &f10v1.DayTaskLanded{
		Day: "2026-12-28", Task: "FT-3", Pr: 31, State: day.Merged, At: timestamppb.New(monday),
	}); err != nil {
		t.Fatal(err)
	}

	task := mustDay(t, s, src, "2026-12-28").GetTasks()[0]
	if task.GetTask().GetId() != "FT-1" || task.GetState() != f10v1.DayTaskState_DAY_TASK_STATE_PLANNED {
		t.Errorf("task = %v, want the bundle still planned", task)
	}
}
