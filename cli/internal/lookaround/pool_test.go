package lookaround

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
)

var poolAt = time.Date(2026, 12, 28, 12, 0, 0, 0, time.UTC)

func poolInputs(pool func(context.Context, []Task) ([]PoolTask, error)) Inputs {
	return Inputs{
		Project: Project{LocalOnly: true},
		Tasks: func(context.Context) ([]Task, error) {
			return []Task{{ID: "FT-1", Status: "OPEN"}, {ID: "FT-2", Status: "OPEN"}}, nil
		},
		Pool: pool,
	}
}

// The pool is read beside the list, gives the listed tasks its fuller
// status word, and makes no row of its own.
func TestCollectReadsThePoolBesideTheList(t *testing.T) {
	var listed []Task

	f := Collect(t.Context(), poolInputs(func(_ context.Context, tasks []Task) ([]PoolTask, error) {
		listed = tasks

		return []PoolTask{
			{ID: "ft-1", Status: "Todo"},
			{ID: "FT-300", Status: "Backlog", Parent: "FT-1"},
		}, nil
	}))

	if len(listed) != 2 || !f.PoolRead || len(f.Pool) != 2 || f.Tasks[0].Status != "Todo" ||
		f.Tasks[1].Status != "OPEN" {
		t.Fatalf("facts = %+v", f)
	}

	with := Derive(f, poolAt, poolAt)

	f.Pool, f.PoolRead = nil, false
	without := Derive(f, poolAt, poolAt)

	if len(with.Rows) != len(without.Rows) {
		t.Errorf("the pool made rows: %d against %d", len(with.Rows), len(without.Rows))
	}
}

// A pool that fails is a note on the tracker source, and the list counts.
func TestCollectKeepsTheListWhenThePoolFails(t *testing.T) {
	f := Collect(t.Context(), poolInputs(func(context.Context, []Task) ([]PoolTask, error) {
		return nil, errors.New("HTTP 502")
	}))

	src := f.Sources[1]
	if !src.OK || len(src.Notes) != 1 || !strings.Contains(src.Notes[0], "HTTP 502") || len(f.Tasks) != 2 ||
		f.PoolRead {
		t.Errorf("source = %+v, tasks %d, read %v", src, len(f.Tasks), f.PoolRead)
	}
}
