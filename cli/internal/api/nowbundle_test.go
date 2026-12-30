package api

import (
	"slices"
	"strconv"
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

// bundleRows is a saved board holding one bundle, which FT-1 leads.
// FT-2 was built in its branch, and FT-3 came in as request 31.
// owed names who still has to accept FT-3, "" for nobody.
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

// A list that names a bundle's lead and two of its members reads as one
// task, the lead's, which opens to every member, each once.
func TestNowFoldsABundleIntoOneTask(t *testing.T) {
	src, _ := daySrc(t, monday, bundleRows("")...)
	s := &dayService{}

	if err := propose(src, proposal("FT-2", "FT-9", "FT-1", "FT-3")); err != nil {
		t.Fatal(err)
	}

	d := mustNow(t, s, src)

	if got := nowIDs(d); len(d.GetTasks()) != 2 || !strings.Contains(got, "FT-1") || !strings.Contains(got, "FT-9") {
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

// A list that names only a member reads as the lead's task, which keeps
// that member's note, and an edit naming the lead lands on that entry.
func TestNowNamingAMemberAloneReadsAsItsBundle(t *testing.T) {
	src, _ := daySrc(t, monday, bundleRows("")...)
	s := &dayService{}

	p := proposal("FT-2")
	p.Tasks[0].Note = "run the backfill after it lands"

	if err := propose(src, p); err != nil {
		t.Fatal(err)
	}

	d := mustNow(t, s, src)
	if len(d.GetTasks()) != 1 || d.GetTasks()[0].GetTask().GetId() != "FT-1" ||
		d.GetTasks()[0].GetNote() != "run the backfill after it lands" || memberIDs(d.GetTasks()[0]) != "FT-1 FT-2 FT-3" {
		t.Fatalf("day = %v, want the lead's task with the member's note", d.GetTasks())
	}

	// the page names the bundle by its lead
	if err := edit(
		src,
		&f10v1.NowEdited{Task: "FT-1", Change: &f10v1.NowEdited_Group{Group: "read closely"}},
	); err != nil {
		t.Fatalf("an edit naming the lead: %v", err)
	}

	if d = mustNow(t, s, src); d.GetTasks()[0].GetGroup() != "read closely" {
		t.Errorf("the edit did not reach the entry that stands for the bundle: %v", d.GetTasks()[0])
	}
}

// With one sign-off missing the bundle waits, and its move names the task
// and the person.
func TestNowBundleWaitsForASignOff(t *testing.T) {
	src, _ := daySrc(t, monday, bundleRows("Bo")...)
	s := &dayService{}

	if err := propose(src, proposal("FT-1")); err != nil {
		t.Fatal(err)
	}

	task := mustNow(t, s, src).GetTasks()[0]

	if task.GetGroup() != day.GroupWaiting || task.GetProgress().GetMove() != "waiting for Bo to sign off FT-3" {
		t.Errorf("group %q, move %q; want waiting, naming FT-3 and Bo", task.GetGroup(), task.GetProgress().GetMove())
	}

	if so := task.GetMembers()[2].GetSignOff(); so.GetWho() != "Bo" || so.GetGiven() {
		t.Errorf("FT-3's sign-off = %v, want owed by Bo", so)
	}
}

// The bundle's request merging finishes the task and every member under
// it. A member's own request, merged into the branch, is never asked about
// and never lands its task.
func TestNowBundleLandsWithItsRequest(t *testing.T) {
	src, host := daySrc(t, monday, bundleRows("")...)
	s := &dayService{}

	if err := propose(src, proposal("FT-3", "FT-2")); err != nil {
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

	d := mustNow(t, s, src)
	if len(d.GetTasks()) != 1 || d.GetTasks()[0].GetState() != f10v1.DayTaskState_DAY_TASK_STATE_PLANNED {
		t.Fatalf("before the merge = %v, want one planned task", d.GetTasks())
	}

	host.states[11] = forge.PullState{Status: forge.Merged, MergedAt: monday.Add(time.Hour)}

	s.check(t.Context(), at(src, monday.Add(2*dayCheckEvery)))

	d = mustNow(t, s, at(src, monday.Add(2*dayCheckEvery)))

	if len(d.GetTasks()) != 0 || len(d.GetFinished()) != 1 {
		t.Fatalf("after the merge = %v, finished %v", d.GetTasks(), d.GetFinished())
	}

	task := d.GetFinished()[0]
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
func TestNowAfterNamesTheBundle(t *testing.T) {
	src, _ := daySrc(t, monday, bundleRows("")...)
	s := &dayService{}

	p := proposal("FT-2", "FT-9")
	p.Tasks[0].After = []string{"FT-3"}
	p.Tasks[1].After = []string{"FT-2", "FT-3"}

	if err := propose(src, p); err != nil {
		t.Fatal(err)
	}

	for _, task := range mustNow(t, s, src).GetTasks() {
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

// A member is no candidate: its lead stands for it.
func TestCandidatesLeaveMembersOut(t *testing.T) {
	src, _ := daySrc(t, monday, bundleRows("")...)
	s := &dayService{}

	if err := propose(src, proposal("FT-9")); err != nil {
		t.Fatal(err)
	}

	for _, c := range mustNow(t, s, src).GetCandidates() {
		if id := c.GetTask().GetId(); id == "FT-2" || id == "FT-3" {
			t.Errorf("%s is listed as a candidate beside its bundle", id)
		}
	}
}

// A member's own request can land before its lead has any request. The
// poller may have recorded that landing while the board still read the
// member as a task of its own: the bundle is not finished by it.
func TestNowBundleIsNotFinishedByAMembersOwnLanding(t *testing.T) {
	rows := bundleRows("")
	rows[0].Where.PR = nil

	src, _ := daySrc(t, monday, rows...)
	s := &dayService{}

	if err := propose(src, proposal("FT-3")); err != nil {
		t.Fatal(err)
	}

	if err := src.write(ledger.NowLanded, ledger.Observed, "FT-3", &f10v1.NowLanded{
		Task: "FT-3", Pr: 31, State: day.Merged, At: timestamppb.New(monday),
	}); err != nil {
		t.Fatal(err)
	}

	task := mustNow(t, s, src).GetTasks()[0]
	if task.GetTask().GetId() != "FT-1" || task.GetState() != f10v1.DayTaskState_DAY_TASK_STATE_PLANNED {
		t.Errorf("task = %v, want the bundle still planned", task)
	}
}

// A bundle Now names only through a member ends with its lead: a finish
// with no merged request, such as a local merge, names the lead alone.
func TestNowBundleEndsWithItsLeadsFinish(t *testing.T) {
	for wontDo, landed := range map[string]int{"": 1, "superseded": 0} {
		t.Run("wont do "+wontDo, func(t *testing.T) {
			src, _ := daySrc(t, monday, bundleRows("")...)

			if err := propose(src, proposal("FT-2", "FT-9")); err != nil {
				t.Fatal(err)
			}

			if err := src.write(ledger.TaskFinished, ledger.Observed, "FT-1", &f10v1.TaskFinished{
				Args: []string{"FT-1"}, WontDo: wontDo,
			}); err != nil {
				t.Fatal(err)
			}

			n := mustNow(t, &dayService{}, src)
			if nowIDs(n) != "FT-9" || len(n.GetFinished()) != landed {
				t.Errorf("Now = %s, finished %v", nowIDs(n), n.GetFinished())
			}
		})
	}
}

// A bundle put off by a member is off by its lead: it leads the candidates
// under the lead's name, and a proposal naming the lead is refused.
func TestABundlePutOffGoesByItsLead(t *testing.T) {
	src, _ := daySrc(t, monday, bundleRows("")...)

	if err := propose(src, proposal("FT-2", "FT-9")); err != nil {
		t.Fatal(err)
	}

	if err := putOff(src, "FT-1", "after the release"); err != nil {
		t.Fatal(err)
	}

	n := mustNow(t, &dayService{}, src)
	if nowIDs(n) != "FT-9" || candidateIDs(n) != "FT-1" || !n.GetCandidates()[0].GetPutOff() {
		t.Errorf("Now = %s, candidates %v", nowIDs(n), n.GetCandidates())
	}

	if err := propose(src, proposal("FT-1")); err == nil || !strings.Contains(err.Error(), "put off FT-1") {
		t.Errorf("a proposal naming the lead: %v", err)
	}
}

// A bundle's end is on record for each member: once the board has dropped
// the bundle, no member is open again, and by date the bundle is one landing.
func TestMembersOfAnEndedBundleStayEnded(t *testing.T) {
	for _, c := range []struct {
		name     string
		merged   bool
		wontDo   string
		landings string
	}{
		{"merged", true, "", "FT-1#11"},
		{"finished with no request", false, "", "FT-1#0"},
		{"closed as won't do", false, "superseded", ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			rows := bundleRows("")
			if !c.merged {
				rows[0].Where.PR, rows[1].Where.PR = nil, nil
			}

			src, host := daySrc(t, monday, rows...)
			s := &dayService{}

			if err := propose(src, proposal("FT-1", "FT-2", "FT-3", "FT-9")); err != nil {
				t.Fatal(err)
			}

			if err := src.write(ledger.TaskFinished, ledger.Observed, "FT-1", &f10v1.TaskFinished{
				Args: []string{"FT-1"}, WontDo: c.wontDo,
			}); err != nil {
				t.Fatal(err)
			}

			landings := func() string {
				t.Helper()

				res, err := finished(src, "2026-12-28", "2026-12-29", "")
				if err != nil {
					t.Fatal(err)
				}

				var out []string
				for _, f := range res.GetTasks() {
					out = append(out, f.GetTask().GetId()+"#"+strconv.Itoa(int(f.GetPr().GetNumber())))
				}

				return strings.Join(out, " ")
			}

			if c.wontDo == "" && landings() != "FT-1#0" {
				t.Errorf("before the check: landed %s, want the bundle once", landings())
			}

			if c.merged {
				host.states[11] = forge.PullState{Status: forge.Merged, MergedAt: monday.Add(time.Minute)}
			}

			s.check(t.Context(), src)
			src.saved = func() (lookaround.Board, bool) { return lookaround.Board{Rows: rows[3:]}, true }

			if n := mustNow(t, s, src); nowIDs(n) != "FT-9" {
				t.Errorf("once the board dropped the bundle: %s", nowIDs(n))
			}

			if landings() != c.landings {
				t.Errorf("landed %q, want %q", landings(), c.landings)
			}
		})
	}
}
