package taskstatus

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/amberpixels/f10/cli/internal/facts"
	"github.com/amberpixels/f10/cli/internal/hostops"
	"github.com/amberpixels/f10/cli/internal/ref"
	"github.com/amberpixels/f10/cli/internal/shell"
	"github.com/amberpixels/f10/cli/internal/testkit"
)

// recorder is a Mover whose writes are collected as "<id> <word>".
func recorder(t *testing.T, host bool, words map[string]string, fail string) (Mover, *[]string) {
	t.Helper()

	tg := testkit.DeclaredTracker(t, facts.TrackerGitHub)
	tg.Effective.TrackerStatus = words
	tg.Effective.ReportBack = true

	var got []string

	m := Mover{t: tg, write: func(_ context.Context, r ref.Ref, word string) error {
		if r.ID == fail {
			return errors.New("tracker down")
		}

		got = append(got, r.ID+" "+word)

		return nil
	}}

	if host {
		h := hostops.NewHost("gh", tg.Dir)
		m.host = &h
	}

	return m, &got
}

func TestWord(t *testing.T) {
	for _, c := range []struct {
		name     string
		host     bool
		statuses bool
		words    map[string]string
		want     map[Moment]string
	}{
		{
			name: "github statuses, nothing declared", host: true, statuses: true,
			want: map[Moment]string{
				Started: "In progress", Shipped: "In review", Finished: "Done",
				Dropped: "Not planned", Reopened: "In progress",
				Duplicate: "Not planned", Superseded: "Not planned",
			},
		},
		{
			name: "github statuses, a declared override", host: true, statuses: true,
			words: map[string]string{"shipped": "Todo"},
			want:  map[Moment]string{Started: "In progress", Shipped: "Todo"},
		},
		{
			name: "host without statuses keeps closed for finished", host: true,
			want: map[Moment]string{Started: "", Shipped: "", Finished: "closed", Reopened: ""},
		},
		{
			// a bare close reads as completed on GitHub, so a won't-do asks
			// for the not planned close hostops makes
			name: "host without statuses closes a won't-do as not planned", host: true,
			want: map[Moment]string{Dropped: "not planned", Duplicate: "not planned", Superseded: "not planned"},
		},
		{
			name:  "driver words, a won't-do reason falls back to dropped",
			words: map[string]string{"dropped": "Cancelled", "duplicate": "Duplicate"},
			want:  map[Moment]string{Dropped: "Cancelled", Duplicate: "Duplicate", Superseded: "Cancelled"},
		},
		{
			name:  "driver with no dropped word has none for a won't-do",
			words: map[string]string{"finished": "Done"},
			want:  map[Moment]string{Dropped: "", Duplicate: "", Superseded: ""},
		},
		{
			name:  "driver words, reopened falls back to started",
			words: map[string]string{"started": "Doing", "finished": "Done"},
			want:  map[Moment]string{Started: "Doing", Reopened: "Doing", Finished: "Done", Shipped: "", Dropped: ""},
		},
		{
			name:  "a declared reopened wins over started",
			words: map[string]string{"started": "Doing", "reopened": "Rework"},
			want:  map[Moment]string{Reopened: "Rework"},
		},
	} {
		t.Run(c.name, func(t *testing.T) {
			f := testkit.NewFakes(t)
			if c.statuses {
				f.Script(testkit.GhStatuses, testkit.IssueStatuses)
			}

			m, _ := recorder(t, c.host, c.words, "")

			for moment, want := range c.want {
				if got := m.Word(t.Context(), moment); got != want {
					t.Errorf("%s = %q, want %q", moment, got, want)
				}
			}
		})
	}
}

// off, and a tracker nothing writes to, move nothing.
func TestForMovesNothing(t *testing.T) {
	testkit.NewFakes(t)

	off := testkit.DeclaredTracker(t, facts.TrackerGitHub)
	off.Effective.TrackerStatusOff = true
	off.Effective.TrackerStatus = map[string]string{"started": "Doing"}

	notion := testkit.DeclaredTracker(t, facts.TrackerNotion) // no driver installed

	for name, m := range map[string]Mover{"off": For(off), "no driver": For(notion)} {
		if m.Enabled() || m.Word(t.Context(), Started) != "" ||
			m.MoveShipped(t.Context(), ref.Ref{ID: "FT-1"}) != nil {
			t.Errorf("%s: a mover that writes", name)
		}
	}

	if !For(testkit.DeclaredTracker(t, facts.TrackerGitHub)).Enabled() {
		t.Error("github issues: no mover")
	}
}

// MoveShipped writes each member and turns a failure into a note.
func TestMoveShippedNotes(t *testing.T) {
	testkit.NewFakes(t)

	m, got := recorder(t, false, map[string]string{"shipped": "Doing"}, "FT-2")
	task := ref.Ref{ID: "FT-1", Number: "1", Bundle: []string{"FT-1", "FT-2", "FT-3"}}

	notes := m.MoveShipped(t.Context(), task)
	if !slices.Equal(*got, []string{"FT-1 Doing", "FT-3 Doing"}) || len(notes) != 1 {
		t.Errorf("writes %v, notes %v", *got, notes)
	}
}

// shipped waits on report_back, and on the host never closes the issue at
// PR open.
func TestShippedWord(t *testing.T) {
	f := testkit.NewFakes(t)
	f.Script(testkit.GhStatuses, testkit.IssueStatuses)

	m, _ := recorder(t, true, nil, "")
	if got := m.ShippedWord(t.Context()); got != "In review" {
		t.Errorf("default = %q", got)
	}

	m.t.Effective.ReportBack = false
	if got := m.ShippedWord(t.Context()); got != "" {
		t.Errorf("report_back off = %q", got)
	}

	for _, word := range []string{"closed", "Done", "not planned"} {
		m, _ := recorder(t, true, map[string]string{"shipped": word}, "")
		if got := m.ShippedWord(t.Context()); got != "" {
			t.Errorf("host shipped %q = %q, want skipped", word, got)
		}
	}

	driver, _ := recorder(t, false, map[string]string{"shipped": "Done"}, "")
	if got := driver.ShippedWord(t.Context()); got != "Done" {
		t.Errorf("driver shipped Done = %q, want kept", got)
	}
}

// On GitHub issues with statuses, shipped reaches the issue through the
// host's Update: the issue is read for its title, then moved to In review.
func TestMoveShippedOnGitHub(t *testing.T) {
	f := testkit.NewFakes(t)
	f.Script(testkit.GhStatuses, testkit.IssueStatuses)
	f.Script("gh issue view 7 --json number,title,state,labels,createdAt,url,body,assignees",
		`{"title":"FT-7: Ship it","url":"https://github.com/o/r/issues/7"}`)
	f.ScriptIssueStatus("7", "IS_review", "OPEN")

	tg := testkit.DeclaredTracker(t, facts.TrackerGitHub)
	tg.Effective.ReportBack = true

	notes := For(tg).MoveShipped(t.Context(), ref.Ref{ID: "FT-7", Number: "7"})
	if len(notes) != 0 || !f.Called(testkit.SetIssueStatusCall("7")) {
		t.Errorf("notes %v; status mutation called: %v", notes, f.Called(testkit.SetIssueStatusCall("7")))
	}
}

// A status list that cannot be read is said: started and shipped are
// skipped with the reason, never in silence, and finished still closes.
func TestAFailedStatusReadIsSaid(t *testing.T) {
	f := testkit.NewFakes(t)
	f.Fail(testkit.GhStatuses, shell.Result{Code: 1, Stderr: "HTTP 502"})

	m, got := recorder(t, true, nil, "")
	task := ref.Ref{ID: "FT-1", Number: "1"}

	if moved, err := m.Move(t.Context(), task, Started); moved || err == nil ||
		!strings.Contains(err.Error(), "reading the issue statuses") {
		t.Errorf("started: moved %v, err %v; want the read's error", moved, err)
	}

	notes := m.MoveShipped(t.Context(), task)
	if len(notes) != 1 ||
		!strings.Contains(notes[0], "FT-1 was not moved to its shipped status: reading the issue statuses") {
		t.Errorf("shipped notes = %q", notes)
	}

	if moved, err := m.Move(
		t.Context(),
		task,
		Finished,
	); !moved || err != nil ||
		!slices.Contains(*got, "FT-1 closed") {
		t.Errorf("finished: moved %v, err %v, wrote %v; want closed", moved, err, *got)
	}
}

// A host without statuses skips started by design, with nothing to say.
func TestNoStatusesSkipsQuietly(t *testing.T) {
	testkit.NewFakes(t)

	m, _ := recorder(t, true, nil, "")

	if moved, err := m.Move(t.Context(), ref.Ref{ID: "FT-1", Number: "1"}, Started); moved || err != nil {
		t.Errorf("started: moved %v, err %v; want a quiet skip", moved, err)
	}
}
