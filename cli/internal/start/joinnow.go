package start

import (
	"context"
	"time"

	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/amberpixels/f10/cli/internal/ledger"
	"github.com/amberpixels/f10/cli/internal/ref"
)

// NowStarted is the row that puts a started task in Now. typed is when a
// person typed the start, and batch the batch that runs it, 0 for none.
func NowStarted(task ref.Ref, typed, at time.Time, batch int) ledger.Event {
	p := &ledger.NowStartedPayload{
		Task: task.Head().ID, StartedAt: timestamppb.New(typed), Batch: int32(batch), //nolint:gosec // a batch number
	}
	if len(task.Riders()) > 0 {
		p.Members = task.Members()
	}

	e := ledger.MustEvent(ledger.NowStarted, p)
	e.At, e.Task, e.Source = at, p.GetTask(), ledger.Observed

	return e
}

// joinNow records a picked-up task's start, placed in main as Now's rows are.
func joinNow(main string) func(context.Context, ref.Ref) {
	return func(ctx context.Context, task ref.Ref) {
		now := time.Now()
		e := NowStarted(task, now, now, 0)

		place := ledger.Where(ctx, main)
		e.Project, e.ProjectLocal, e.Checkout, e.Branch = place.Project, place.ProjectLocal, place.Checkout, place.Branch

		ledger.Record(ctx, e)
	}
}
