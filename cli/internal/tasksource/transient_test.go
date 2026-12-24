package tasksource_test

import (
	"io"
	"os"
	"strings"
	"testing"

	"github.com/amberpixels/f10/cli/internal/ref"
	"github.com/amberpixels/f10/cli/internal/tasksource"
	"github.com/amberpixels/f10/cli/internal/transient"
)

func tref(n string) ref.Ref { return ref.Ref{ID: "WIN-" + n, Number: n} }

// A transient id routes to the transient store, a tracker id to the
// tracker, and a listing holds both.
func TestRoutedSource(t *testing.T) {
	tg := filesTarget(t)
	writeTask(t, tg, "0003-tracked.md", "# Tracked\n\nOn the tracker.\n")

	src := tasksource.TasksFor(tg)

	r, _, err := src.Create(
		t.Context(),
		io.Discard,
		tasksource.NewTask{Doc: "# An idea\n\nAn idea.\n", Transient: true},
	)
	if err != nil {
		t.Fatal(err)
	}

	if r.ID != "WIN-T1" || r.Number != "T1" {
		t.Fatalf("created %q number %q, want WIN-T1 T1", r.ID, r.Number)
	}

	if title, err := src.Title(t.Context(), tref("T1")); err != nil || title != "An idea" {
		t.Errorf("transient title = %q, %v", title, err)
	}

	if title, err := src.Title(t.Context(), wref("3")); err != nil || title != "Tracked" {
		t.Errorf("tracker title = %q, %v", title, err)
	}

	// the files tracker's 1 is not the transient's T1
	if _, err := src.Title(t.Context(), wref("1")); err == nil {
		t.Error("WIN-1 read the transient WIN-T1")
	}

	rows, err := src.List(t.Context(), 0)
	if err != nil {
		t.Fatal(err)
	}

	var ids []string
	for _, row := range rows {
		ids = append(ids, row.ID)
	}

	if strings.Join(ids, " ") != "WIN-3 WIN-T1" {
		t.Errorf("List = %v, want WIN-3 WIN-T1", ids)
	}
}

// A promoted transient reads as the tracker task it became.
func TestRoutedSourceFollowsTheAlias(t *testing.T) {
	tg := filesTarget(t)
	writeTask(t, tg, "0007-public.md", "# Public\n\nNow on the tracker.\n")

	src := tasksource.TasksFor(tg)
	if _, _, err := src.Create(
		t.Context(),
		io.Discard,
		tasksource.NewTask{Doc: "# Raw\n\nraw\n", Transient: true},
	); err != nil {
		t.Fatal(err)
	}

	err := tasksource.Locked(tasksource.TransientSource(tg), func(tx tasksource.Tx) error {
		return tx.SetMeta(tref("T1"), map[string]string{transient.KeyPromoted: "WIN-7"})
	})
	if err != nil {
		t.Fatal(err)
	}

	if title, err := src.Title(t.Context(), tref("T1")); err != nil || title != "Public" {
		t.Errorf("promoted title = %q, %v, want Public", title, err)
	}

	// its text is the tracker task's too, so a rewrite never edits the old idea
	if b, err := src.Body(t.Context(), tref("T1")); err != nil || b.Text != "Now on the tracker." || b.Local {
		t.Errorf("promoted body = %+v, %v", b, err)
	}

	got, err := tg.Reference(t.Context(), "WIN-T1")
	if err != nil || got.ID != "WIN-7" {
		t.Errorf("Reference(WIN-T1) = %q, %v, want WIN-7", got.ID, err)
	}
}

// A closed transient moves to the archive and still reads. A new one
// counts past it, so no id is used twice.
func TestTransientArchiveKeepsTheCounter(t *testing.T) {
	tg := filesTarget(t)
	src := tasksource.TasksFor(tg)

	for range 2 {
		if _, _, err := src.Create(
			t.Context(),
			io.Discard,
			tasksource.NewTask{Doc: "# Idea\n\nx\n", Transient: true},
		); err != nil {
			t.Fatal(err)
		}
	}

	if err := tasksource.CloseTransient(tg, tref("T2")); err != nil {
		t.Fatal(err)
	}

	if _, err := os.Stat(transient.File(tg.Layout.StorageRoot, "WIN-T2")); err != nil {
		t.Fatalf("archived file: %v", err)
	}

	if title, err := src.Title(t.Context(), tref("T2")); err != nil || title != "Idea" {
		t.Errorf("archived title = %q, %v", title, err)
	}

	r, _, err := src.Create(t.Context(), io.Discard, tasksource.NewTask{Doc: "# Next\n\ny\n", Transient: true})
	if err != nil || r.ID != "WIN-T3" {
		t.Errorf("next create = %q, %v, want WIN-T3", r.ID, err)
	}

	rows, err := src.Search(t.Context(), "Idea")
	if err != nil {
		t.Fatal(err)
	}

	// an archived task leaves searches and the board, and still reads by id
	for _, row := range rows {
		if row.ID == "WIN-T2" {
			t.Errorf("archived WIN-T2 found by a search")
		}
	}
}

// An expired idea still reads by id and leaves the listing.
func TestExpiredTransient(t *testing.T) {
	tg := filesTarget(t)
	src := tasksource.TasksFor(tg)

	if _, _, err := src.Create(
		t.Context(),
		io.Discard,
		tasksource.NewTask{Doc: "# Idle\n\nx\n", Transient: true},
	); err != nil {
		t.Fatal(err)
	}

	if err := tasksource.ExpireTransient(tg, tref("T1"), transient.StatusExpired); err != nil {
		t.Fatal(err)
	}

	if title, err := src.Title(t.Context(), tref("T1")); err != nil || title != "Idle" {
		t.Errorf("expired title = %q, %v", title, err)
	}

	rows, err := src.List(t.Context(), 0)
	if err != nil || len(rows) != 0 {
		t.Errorf("List = %v, %v, want nothing", rows, err)
	}
}
