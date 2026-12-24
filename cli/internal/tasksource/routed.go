package tasksource

import (
	"context"
	"io"
	"time"

	"github.com/amberpixels/f10/cli/internal/hostops"
	"github.com/amberpixels/f10/cli/internal/ledger"
	"github.com/amberpixels/f10/cli/internal/ref"
	"github.com/amberpixels/f10/cli/internal/target"
	"github.com/amberpixels/f10/cli/internal/transient"
)

// RoutedSource sends a verb that names a task to the transient store when
// the id has the transient form, else to the tracker. A promoted transient
// is answered by the tracker for the task it became.
type RoutedSource struct {
	Tracker   taskSource
	transient FilesSource
	t         *target.Target
}

func (s RoutedSource) Read(ctx context.Context, r ref.Ref) (string, ledger.TaskRef, error) {
	src, r := s.route(r)

	return src.Read(ctx, r)
}

func (s RoutedSource) Ref(ctx context.Context, r ref.Ref) (ledger.TaskRef, error) {
	src, r := s.route(r)

	return src.Ref(ctx, r)
}

func (s RoutedSource) Info(ctx context.Context, r ref.Ref) (TaskInfo, error) {
	src, r := s.route(r)

	return src.Info(ctx, r)
}

func (s RoutedSource) URL(ctx context.Context, r ref.Ref) (string, error) {
	src, r := s.route(r)

	return src.URL(ctx, r)
}

func (s RoutedSource) Index(ctx context.Context) (string, error) { return s.Tracker.Index(ctx) }

// List is the tracker's rows, then the open transient tasks, so the board
// shows an idea. The limit holds for the tracker's rows alone.
func (s RoutedSource) List(ctx context.Context, limit int) ([]hostops.Row, error) {
	rows, err := s.Tracker.List(ctx, limit)
	if err != nil {
		return nil, err
	}

	more, err := s.transient.List(ctx, 0)
	if err != nil {
		return nil, err
	}

	return append(rows, more...), nil
}

func (s RoutedSource) Search(ctx context.Context, query string) ([]hostops.Row, error) {
	rows, err := s.Tracker.Search(ctx, query)
	if err != nil {
		return nil, err
	}

	more, err := s.transient.Search(ctx, query)
	if err != nil {
		return nil, err
	}

	return append(rows, more...), nil
}

func (s RoutedSource) Children(ctx context.Context, r ref.Ref) ([]RawChild, error) {
	src, r := s.route(r)

	return src.Children(ctx, r)
}

func (s RoutedSource) Parent(ctx context.Context, r ref.Ref) (string, error) {
	src, r := s.route(r)

	return src.Parent(ctx, r)
}

func (s RoutedSource) Created(ctx context.Context, r ref.Ref) (time.Time, error) {
	src, r := s.route(r)

	return src.Created(ctx, r)
}

func (s RoutedSource) Title(ctx context.Context, r ref.Ref) (string, error) {
	src, r := s.route(r)

	return src.Title(ctx, r)
}

func (s RoutedSource) Comment(ctx context.Context, warnTo io.Writer, r ref.Ref, body string) (string, error) {
	src, r := s.route(r)

	return src.Comment(ctx, warnTo, r, body)
}

func (s RoutedSource) Update(ctx context.Context, warnTo io.Writer, r ref.Ref, p hostops.Props) error {
	src, r := s.route(r)

	return src.Update(ctx, warnTo, r, p)
}

func (s RoutedSource) Relink(ctx context.Context, warnTo io.Writer, r ref.Ref, parent, unwritten string) error {
	src, r := s.route(r)

	return src.Relink(ctx, warnTo, r, parent, unwritten)
}

func (s RoutedSource) SetAfter(ctx context.Context, warnTo io.Writer, r, base ref.Ref) error {
	src, r := s.route(r)

	return src.SetAfter(ctx, warnTo, r, base)
}

func (s RoutedSource) Body(ctx context.Context, r ref.Ref) (TaskBody, error) {
	src, r := s.route(r)

	return src.Body(ctx, r)
}

func (s RoutedSource) SetBody(ctx context.Context, r ref.Ref, was, body string) error {
	src, r := s.route(r)

	return src.SetBody(ctx, r, was, body)
}

// Create makes a tracker task, or a transient one when nt says so.
func (s RoutedSource) Create(ctx context.Context, warnTo io.Writer, nt NewTask) (ref.Ref, string, error) {
	if nt.Transient {
		return s.transient.Create(ctx, warnTo, nt)
	}

	return s.Tracker.Create(ctx, warnTo, nt)
}

// route is the source that answers for r, and the reference to ask it with.
func (s RoutedSource) route(r ref.Ref) (taskSource, ref.Ref) {
	if !r.Transient() && !s.transient.owns(r.Number) {
		return s.Tracker, r
	}

	if r.ID == "" {
		r.ID = ref.TransientID(s.t.Effective.IDPrefix, r.Number)
	}

	if to := transient.Promoted(s.t.Layout.StorageRoot, r.ID); to != "" {
		if promoted, err := s.t.Reference(context.Background(), to); err == nil && !promoted.Transient() {
			return s.Tracker, promoted
		}
	}

	return s.transient, r
}
