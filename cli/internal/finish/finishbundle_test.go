package finish

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/amberpixels/f10/cli/internal/branchmeta"
	"github.com/amberpixels/f10/cli/internal/forge"
	"github.com/amberpixels/f10/cli/internal/seam"
	"github.com/amberpixels/f10/cli/internal/testkit"
)

func (fx *finishFixture) finishedIDs() []string {
	ids := []string{}
	for _, e := range fx.finished {
		ids = append(ids, e.FinishedTask())
	}

	slices.Sort(ids)

	return ids
}

// mergedInto is the host's answer for the requests merged into branches
// other than the default one.
const mergedInto = testkit.GhMergedInto + "main --json " + forge.MergedIntoFields + " --limit 200"

// A bundle's merge finishes every member it closes in the ledger, not the
// lead alone, and a rider it leaves open gets no finish.
func TestFinishRecordsEveryClosedMember(t *testing.T) {
	for name, tc := range map[string]struct {
		close []string
		want  []string
	}{
		"the rider closes":     {close: []string{"GH-2"}, want: []string{"GH-1", "GH-2"}},
		"the rider stays open": {close: []string{}, want: []string{"GH-1"}},
	} {
		t.Run(name, func(t *testing.T) {
			fx := newFinishFixture(t)
			fx.openPR()
			fx.in.Task, fx.in.Close, fx.in.HostCloses = testkit.Bundle12, tc.close, true
			fx.f.Script("gh pr view GH-1 --json body", `{"body":"Closes #1\nCloses #2"}`)
			fx.f.Absent = append(fx.f.Absent, "gh pr edit GH-1 --body-file ")

			if _, err := fx.run(t); err != nil {
				t.Fatal(err)
			}

			if got := fx.finishedIDs(); !slices.Equal(got, tc.want) {
				t.Errorf("finished %v, want %v", got, tc.want)
			}
		})
	}
}

// A sign-off somebody still owes refuses the merge, naming the task and the
// person, before anything changes; --ignore-signoffs is a person's override.
func TestFinishRefusesASignOffOwed(t *testing.T) {
	owed := func(_ context.Context, _ string, ids []string) []OwedSignOff {
		if !slices.Contains(ids, "GH-2") {
			return nil
		}

		return []OwedSignOff{{Task: "GH-2", Who: "Ann"}}
	}

	t.Run("refused", func(t *testing.T) {
		fx := newFinishFixture(t)
		fx.openPR()
		fx.in.Task, fx.in.Close = testkit.Bundle12, []string{"GH-2"}
		seam.Swap(t, &owedSignOffs, owed)

		_, err := fx.run(t)

		var so SignOffError
		if !errors.As(err, &so) || !strings.Contains(err.Error(), "GH-2 (Ann)") {
			t.Fatalf("err = %v, want the sign-off named", err)
		}

		if so.Note() != "waiting for a sign-off: GH-2 (Ann)" {
			t.Errorf("note = %q", so.Note())
		}

		if fx.f.Called("gh pr merge") || fx.f.Called("gh pr edit") || len(fx.finished) != 0 {
			t.Errorf("something changed before the sign-off: %v", fx.f.Calls)
		}
	})

	t.Run("overridden", func(t *testing.T) {
		fx := newFinishFixture(t)
		fx.openPR()
		fx.in.Task, fx.in.Close, fx.in.Flags.IgnoreSignOffs = testkit.Bundle12, []string{"GH-2"}, true
		seam.Swap(t, &owedSignOffs, owed)

		if _, err := fx.run(t); err != nil {
			t.Fatal(err)
		}

		if !fx.f.Called(testkit.GhMerge) {
			t.Errorf("not merged: %v", fx.f.Calls)
		}
	})

	// work already merged has nothing to wait for: the cleanup goes on
	t.Run("already merged", func(t *testing.T) {
		fx := newFinishFixture(t)
		fx.f.Script(testkit.GhView, testkit.PrMerged)
		fx.f.Script(testkit.LsRem, "")
		seam.Swap(t, &owedSignOffs, func(context.Context, string, []string) []OwedSignOff {
			t.Error("sign-offs read for a merged request")

			return nil
		})

		if _, err := fx.run(t); err != nil {
			t.Fatal(err)
		}
	})
}

// A task whose own request merged into a branch that has not landed is not
// finished: its finish cleans up, leaves the tracker and the ledger alone,
// and records the task in that branch's bundle. Once that branch landed, the
// same request closes its task as before.
func TestFinishOfAnAbsorbedTask(t *testing.T) {
	type absorbedCase struct {
		branch   string // the branch the request merged into
		base     string // the requests on that branch
		absorbed bool
	}

	cases := map[string]absorbedCase{}

	for name, tc := range map[string]absorbedCase{
		"its base is still open": {
			base: `[{"number":4,"state":"OPEN","headRefName":"GH-7/base","baseRefName":"main"}]`, absorbed: true,
		},
		"its base landed": {
			base: `[{"number":4,"state":"MERGED","headRefName":"GH-7/base","baseRefName":"main"}]`,
		},
	} {
		tc.branch = "GH-7/base"
		cases[name] = tc
	}

	// a branch no task owns absorbs nothing, with a request of its own or not
	cases["a release branch on origin"] = absorbedCase{branch: "release/1.2", base: `[]`}
	cases["a release branch with an open request"] = absorbedCase{
		branch: "release/1.2",
		base:   `[{"number":4,"state":"OPEN","headRefName":"release/1.2","baseRefName":"main","title":"Release 1.2"}]`,
	}

	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			fx := newFinishFixture(t)
			fx.in.HostCloses = true
			fx.f.Script(
				testkit.GhView,
				`{"state":"MERGED","url":"https://gh/pr/9","number":9,"baseRefName":"`+tc.branch+
					`","mergeCommit":{"oid":"m3rge"},"body":"Closes #1"}`,
			)
			fx.f.Script(testkit.LsRem, "")
			fx.f.Script(testkit.GhHeadOf(tc.branch), tc.base)
			fx.f.Script("git rev-parse --verify --quiet refs/heads/"+tc.branch, "b4se")
			fx.f.Script("git ls-remote --heads origin "+tc.branch, "b4se refs/heads/"+tc.branch)

			if tc.branch == "GH-7/base" {
				fx.f.Meta.Seed("GH-7/base", branchmeta.Task, "GH-7")
			}

			out, err := fx.run(t)
			if err != nil {
				t.Fatal(err)
			}

			if got := len(fx.finished) == 0; got != tc.absorbed {
				t.Errorf("finish rows = %v, absorbed %v", fx.finishedIDs(), tc.absorbed)
			}

			// the fixture's tracker takes no status, so a close is the note naming it
			if got := strings.Contains(out, "close GH-1 there"); got == tc.absorbed {
				t.Errorf("the task is named to close = %v, absorbed %v:\n%s", got, tc.absorbed, out)
			}

			if got := fx.f.Meta.Wrote("GH-7/base", branchmeta.Riders, "GH-1"); got != tc.absorbed {
				t.Errorf("recorded in the base's bundle = %v, absorbed %v", got, tc.absorbed)
			}

			if got := strings.Contains(out, "stays open and ships with GH-7"); got != tc.absorbed {
				t.Errorf("the report says it ships with its base = %v, absorbed %v:\n%s", got, tc.absorbed, out)
			}
		})
	}
}

// A task whose request merged into the branch after the description was last
// written has no line there. A batch's finish closes it all the same: its
// own request says the work delivers it, and the line is written before the
// merge.
func TestFinishClosesAMemberAbsorbedAfterTheLastWrite(t *testing.T) {
	fx := newFinishFixture(t)
	fx.in.HostCloses, fx.in.Caller = true, CallerBatch
	fx.f.Script(testkit.GhView, openWithBody("Closes #1"), mergedWithBody("Closes #1\n\nCloses #3"))
	fx.f.Script(testkit.GhRepo, testkit.AllowAll)
	fx.f.Script(testkit.GhMerge, "")
	fx.f.Script("gh pr view GH-1 --json body", `{"body":"Closes #1"}`)
	fx.f.Script(mergedInto, `[{"number":5,"state":"MERGED","headRefName":"GH-3/fix","baseRefName":"GH-1",`+
		`"title":"GH-3: fix","body":"Closes #3","mergedAt":"2026-12-01T11:00:00Z"}]`)
	fx.f.Absent = append(fx.f.Absent, "gh pr edit GH-1 --body-file ")

	out, err := fx.run(t)
	if err != nil {
		t.Fatal(err)
	}

	if !fx.f.Meta.Wrote("GH-1", branchmeta.Riders, "GH-3") {
		t.Errorf("GH-3 not recorded as a member: %v", fx.f.Calls)
	}

	edit := slices.IndexFunc(
		fx.f.Calls,
		func(c string) bool { return strings.HasPrefix(c, "gh pr edit GH-1 --body-file ") },
	)
	if edit < 0 || testkit.IndexAfter(fx.f.Calls, testkit.GhMerge, -1) < edit {
		t.Errorf("the closing line was not written before the merge: %v", fx.f.Calls)
	}

	if got := fx.finishedIDs(); !slices.Equal(got, []string{"GH-1", "GH-3"}) {
		t.Errorf("finished %v, want the lead and the absorbed member\n%s", got, out)
	}
}

// The lines finish writes for members the body names nowhere.
func TestAbsentLines(t *testing.T) {
	refs := testkit.Bundle12.MemberRefs()

	for name, tc := range map[string]struct{ body, want string }{
		"named by a closing line": {"Closes #1\nCloses #2", "Closes #1\nCloses #2"},
		"named under part of":     {"Closes #1\nPart of #2", "Closes #1\nPart of #2"},
		"named nowhere":           {"Closes #1\n", "Closes #1\n\nCloses #2\n"},
	} {
		if got := absentLines(tc.body, refs[1:]); got != tc.want {
			t.Errorf("%s: %q, want %q", name, got, tc.want)
		}
	}
}

// What a merged bundle closes, for a sweep that found it merged on the host.
func TestClosedByMerge(t *testing.T) {
	own := map[string]forge.PR{"GH-3": {Body: "Closes #3"}, "GH-4": {Body: "Part of #4"}}
	members := []string{"GH-1", "GH-2", "GH-3", "GH-4"}

	for name, tc := range map[string]struct {
		body string
		want []string
	}{
		"the body's lines":                {"Closes #1\nCloses #2\nPart of #3", []string{"GH-1", "GH-2"}},
		"an absorbed member with no line": {"Closes #1", []string{"GH-1", "GH-3"}},
		"no closing line at all":          {"", []string{"GH-1", "GH-3"}},
	} {
		if got := closedByMerge(members, tc.body, own); !slices.Equal(got, tc.want) {
			t.Errorf("%s: %v, want %v", name, got, tc.want)
		}
	}
}
