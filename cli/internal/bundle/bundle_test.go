package bundle

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/amberpixels/f10/cli/internal/branchmeta"
	"github.com/amberpixels/f10/cli/internal/branchmeta/branchmetatest"
	"github.com/amberpixels/f10/cli/internal/forge"
	"github.com/amberpixels/f10/cli/internal/ledger"
	"github.com/amberpixels/f10/cli/internal/trace"
)

const lead = "AB-1/slug"

func seeded(t *testing.T) {
	t.Helper()

	m := branchmetatest.Use(t)
	m.Seed(lead, branchmeta.Task, "AB-1")
	m.Seed(lead, branchmeta.Riders, "AB-2")
	m.Seed("AB-7/other", branchmeta.Task, "AB-7")
	m.Seed("AB-7/other", branchmeta.Riders, "AB-8")
	m.Seed("AB-9/alone", branchmeta.Task, "AB-9")
}

func TestAdd(t *testing.T) {
	for _, c := range []struct {
		name, id, want, err string
	}{
		{name: "a new task joins", id: "AB-3", want: "AB-1 AB-2 AB-3"},
		{name: "a member is listed once", id: "ab-2", want: "AB-1 AB-2"},
		{name: "the lead is listed once", id: "AB-1", want: "AB-1 AB-2"},
		{name: "a task with a branch of its own joins", id: "AB-9", want: "AB-1 AB-2 AB-9"},
		{name: "a member of another bundle is refused", id: "AB-8", err: "already ships with AB-7"},
		{name: "the lead of another bundle is refused", id: "AB-7", err: "already ships with AB-7"},
	} {
		t.Run(c.name, func(t *testing.T) {
			seeded(t)

			got, err := Add(t.Context(), "", "AB", lead, c.id)
			if c.err != "" {
				if err == nil || !strings.Contains(err.Error(), c.err) {
					t.Fatalf("err = %v, want %q", err, c.err)
				}

				return
			}

			if err != nil || strings.Join(got, " ") != c.want {
				t.Fatalf("Add = %v, %v, want %s", got, err, c.want)
			}

			again, err := Members(t.Context(), "", "AB", lead)
			if err != nil || strings.Join(again, " ") != c.want {
				t.Errorf("the record holds %v, %v, want %s", again, err, c.want)
			}
		})
	}
}

func TestRemove(t *testing.T) {
	for _, c := range []struct {
		name, id, want, err string
		absorbed            []string
	}{
		{name: "a rider leaves", id: "AB-2", want: "AB-1"},
		{name: "the lead stays", id: "AB-1", err: "is the bundle's lead"},
		{name: "a stranger is named", id: "AB-5", err: "is not in the bundle"},
		{name: "an absorbed member stays", id: "AB-2", absorbed: []string{"ab-2"}, err: "its own request merged into"},
	} {
		t.Run(c.name, func(t *testing.T) {
			seeded(t)

			got, err := Remove(t.Context(), "", "AB", lead, c.id, c.absorbed)
			if c.err != "" {
				if err == nil || !strings.Contains(err.Error(), c.err) {
					t.Fatalf("err = %v, want %q", err, c.err)
				}

				return
			}

			if err != nil || strings.Join(got, " ") != c.want {
				t.Fatalf("Remove = %v, %v, want %s", got, err, c.want)
			}

			// the last rider leaving clears the key, so the branch reads as no bundle
			if rec, _ := branchmeta.Load(t.Context(), "", lead); len(rec.Riders) != 0 {
				t.Errorf("riders left on the record: %v", rec.Riders)
			}
		})
	}
}

func TestNamed(t *testing.T) {
	block := func(task string, riders ...string) *trace.State { return &trace.State{Task: task, Riders: riders} }

	for _, c := range []struct {
		name, head, title, want string
		block                   *trace.State
	}{
		{name: "a head spelling the bundle", head: "AB-1+AB-2/slug", want: "AB-1 AB-2"},
		{
			name: "a head naming the lead, a block naming riders", head: "AB-1/slug", block: block("AB-1", "AB-2", "AB-3"),
			want: "AB-1 AB-2 AB-3",
		},
		{
			name: "a title naming the lead, a block naming riders", head: "work", title: "AB-1: thing",
			block: block("ab-1", "AB-2"), want: "AB-1 AB-2",
		},
		{name: "a block naming another lead adds nothing", head: "AB-1/slug", block: block("AB-4", "AB-5"), want: "AB-1"},
		{name: "a rider named twice is listed once", head: "AB-1+AB-2/slug", block: block("AB-1", "AB-2"), want: "AB-1 AB-2"},
		{name: "only a block", head: "work", block: block("AB-1", "AB-2"), want: "AB-1 AB-2"},
		{name: "nothing names a task", head: "work", title: "thing", want: ""},
	} {
		if got := strings.Join(Named("AB", c.head, c.title, c.block), " "); got != c.want {
			t.Errorf("%s: Named = %q, want %q", c.name, got, c.want)
		}
	}
}

func TestAbsorbedPredicate(t *testing.T) {
	bases := Bases{
		Default: "main",
		Open:    map[string]bool{"AB-1/slug": true},
		Live:    map[string]bool{"AB-4/pushed": true, "AB-5/landed": true},
		Landed:  map[string]bool{"AB-5/landed": true},
	}

	merged := func(base string) forge.PR { return forge.PR{Status: forge.Merged, Base: base} }

	for _, c := range []struct {
		name string
		pr   forge.PR
		in   Bases
		want bool
	}{
		{"merged into the default branch", merged("main"), bases, false},
		{"merged into an open request's head", merged("AB-1/slug"), bases, true},
		{"merged into a pushed branch with no request yet", merged("AB-4/pushed"), bases, true},
		{"merged into a branch that landed", merged("AB-5/landed"), bases, false},
		{"merged into a release branch nobody's task owns", merged("release"), bases, false},
		{"still open", forge.PR{Status: forge.Open, Base: "AB-1/slug"}, bases, false},
		{"no default branch known", merged("AB-1/slug"), Bases{Open: bases.Open}, false},
	} {
		if got := c.in.Absorbed(c.pr); got != c.want {
			t.Errorf("%s: Absorbed = %v, want %v", c.name, got, c.want)
		}
	}
}

type fakeHost struct {
	merged []forge.PR
	asked  [][]string
}

func (f *fakeHost) MergedInto(_ context.Context, def string, heads []string) ([]forge.PR, bool, error) {
	f.asked = append(f.asked, heads)

	var out []forge.PR

	for _, p := range f.merged {
		if p.Base != def && slices.Contains(heads, p.Base) {
			out = append(out, p)
		}
	}

	return out, false, nil
}

func TestSync(t *testing.T) {
	seeded(t)

	host := &fakeHost{merged: []forge.PR{
		{Number: 11, Status: forge.Merged, Head: "AB-3/fix", Base: lead},
		// a rider that also came in as a request is listed once
		{Number: 12, Status: forge.Merged, Head: "AB-2/part", Base: lead},
		// a request merged into a branch that merged into this one
		{Number: 13, Status: forge.Merged, Head: "AB-4/nested", Base: "AB-3/fix"},
		{Number: 14, Status: forge.Merged, Head: "AB-6/elsewhere", Base: "AB-7/other"},
	}}

	members, added, err := Sync(t.Context(), host, "", "AB", "main", lead)
	if err != nil {
		t.Fatal(err)
	}

	if got := strings.Join(members, " "); got != "AB-1 AB-2 AB-3 AB-4" {
		t.Errorf("members = %s", got)
	}

	if got := strings.Join(added, " "); got != "AB-3 AB-4" {
		t.Errorf("added = %s", got)
	}

	// a second sync finds nothing new and writes nothing
	if _, added, err = Sync(t.Context(), host, "", "AB", "main", lead); err != nil || added != nil {
		t.Errorf("second sync added %v, %v", added, err)
	}
}

func TestSignOffs(t *testing.T) {
	at := time.Date(2026, 12, 29, 10, 0, 0, 0, time.UTC)

	row := func(e ledger.Event, err error) ledger.Event {
		if err != nil {
			t.Fatal(err)
		}

		at = at.Add(time.Minute)
		e.At = at

		return e
	}

	events := []ledger.Event{
		row(Needs("AB-1", "Ann", "me")),
		row(Given("ab-1", true, "me")),
		// a word on a task nobody has to accept is not kept
		row(Given("AB-2", true, "me")),
		row(Needs("AB-3", "Bo", "me")),
		row(Given("AB-3", true, "me")),
		row(Given("AB-3", false, "me")),
		// another person leaves it owed again
		row(Needs("AB-4", "Ann", "me")),
		row(Given("AB-4", true, "me")),
		row(Needs("AB-4", "Cy", "me")),
		// the same person named again keeps the acceptance
		row(Needs("AB-5", "Ann", "me")),
		row(Given("AB-5", true, "me")),
		row(Needs("AB-5", "ann", "me")),
		// nobody has to accept it any more
		row(Needs("AB-6", "Ann", "me")),
		row(Needs("AB-6", "", "me")),
	}

	got := SignOffs(events)

	for id, want := range map[string]struct {
		who   string
		given bool
	}{
		"AB-1": {"Ann", true}, "AB-3": {"Bo", false}, "AB-4": {"Cy", false}, "AB-5": {"Ann", true},
	} {
		s, ok := got[id]
		if !ok || s.Who != want.who || s.Given != want.given || s.Owed() == want.given {
			t.Errorf("%s = %+v (held %v), want %+v", id, s, ok, want)
		}
	}

	for _, id := range []string{"AB-2", "AB-6"} {
		if s, ok := got[id]; ok {
			t.Errorf("%s holds %+v, want none", id, s)
		}
	}

	if s := got["AB-1"]; s.By != "me" || s.At.IsZero() {
		t.Errorf("AB-1 lost who recorded it: %+v", s)
	}

	var none *SignOff
	if none.Owed() {
		t.Error("no sign-off reads as owed")
	}
}

// A member is named only where a task is declared: an id a title merely
// mentions names none, and a branch that spells no id is no task's.
func TestDelivers(t *testing.T) {
	for _, c := range []struct {
		name string
		pr   forge.PR
		want string
	}{
		{"its head branch", forge.PR{Head: "AB-3/fix", Title: "A fix"}, "AB-3"},
		{"a title that opens with the id", forge.PR{Head: "fix/typo", Title: "AB-3: fix the typo"}, "AB-3"},
		{"a title that mentions an id", forge.PR{Head: "fix/typo", Title: "Revert the AB-12 change"}, ""},
		{"its state block", forge.PR{
			Head: "fix/typo", Title: "Revert the AB-12 change",
			Body: `<!-- state {"v":1,"task":"AB-3","step":"pr"} -->`,
		}, "AB-3"},
	} {
		if got := strings.Join(Delivers("AB", c.pr), " "); got != c.want {
			t.Errorf("%s: Delivers = %q, want %q", c.name, got, c.want)
		}
	}

	if Owns("AB", "release/1.2") || !Owns("AB", "AB-1/slug") || !Owns("AB", "feat/ab-22-thing") {
		t.Error("Owns takes a release branch for a task's, or misses a task's branch")
	}
}
