package api

import (
	"context"
	"errors"
	"time"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/types/known/timestamppb"

	f10v1 "github.com/amberpixels/f10/cli/gen/f10/v1"
	"github.com/amberpixels/f10/cli/internal/board"
	"github.com/amberpixels/f10/cli/internal/follow"
	"github.com/amberpixels/f10/cli/internal/hostops"
	"github.com/amberpixels/f10/cli/internal/stack"
	"github.com/amberpixels/f10/cli/internal/target"
	"github.com/amberpixels/f10/cli/internal/tasksource"
	"github.com/amberpixels/f10/cli/internal/trackerdriver"
)

// Follow marks the project followed: a page showing its tasks is open. The
// poller then reads its host and tracker until the page stops calling, and
// the answer says how fresh each source is.
func (s *eventService) Follow(
	ctx context.Context, req *connect.Request[f10v1.FollowRequest],
) (*connect.Response[f10v1.FollowResponse], error) {
	m := req.Msg

	src, err := s.days.sources(ctx, req, m.GetProject(), m.GetCaller())
	if err != nil {
		// a mistake in the settings stops this call and not the page that shows
		// it, which has to hear when somebody corrects the file
		if t, terr := projectTarget(ctx, s.days.sup, m.GetProject(), "config"); terr == nil {
			s.settings.hold(ctx, t)
		}

		return nil, err
	}

	s.settings.hold(ctx, src.target)

	st := s.days.poll().Follow(src.caller(ctx), src.key, src.project())

	return connect.NewResponse(&f10v1.FollowResponse{
		Sources:     []*f10v1.FollowedSource{followedSource(st.Host), followedSource(st.Tracker)},
		HoldSeconds: int32(follow.Hold / time.Second),
	}), nil
}

func followedSource(s follow.Source) *f10v1.FollowedSource {
	out := &f10v1.FollowedSource{Name: s.Name, Error: s.Error}
	if !s.Answered.IsZero() {
		out.AnsweredAt = timestamppb.New(s.Answered)
	}

	if !s.LimitedUntil.IsZero() {
		out.LimitedUntil = timestamppb.New(s.LimitedUntil)
	}

	return out
}

// trackerStatuses reads tracker rows as the statuses the poller compares.
func trackerStatuses(rows []hostops.Row) []follow.TaskStatus {
	out := make([]follow.TaskStatus, 0, len(rows))
	for _, r := range rows {
		out = append(out, follow.TaskStatus{
			ID: r.ID, Status: r.Status, Title: r.Title, URL: r.URL, Size: trackerdriver.SizeWord(r.Size),
		})
	}

	return out
}

// The tracker's reads, swapped by a test.
var (
	trackerChanged = tasksource.Changed
	trackerList    = func(ctx context.Context, t *target.Target) ([]hostops.Row, error) {
		return stack.TaskRows(ctx, t, board.Page)
	}
)

// bind adds what the poller needs of a real target: its host's query size
// and rate limit, its tracker, and the watcher to wake.
func (s *dayService) bind(t *target.Target, p *follow.Project) {
	if h, err := hostops.HostOf(t); err == nil {
		p.Chunk, p.SlowBoard = h.StateChunk(), h.Name == "glab"
		p.Reset = func(ctx context.Context) time.Time {
			at, _ := h.RateReset(ctx)

			return at
		}
	}

	// a checkout with no origin has no tracker but a driver, as on the board
	if t.Probes.RemoteURL != "" || t.Driver() != nil {
		p.Changed = func(ctx context.Context, since time.Time) ([]follow.TaskStatus, error) {
			rows, err := trackerChanged(ctx, t, since)
			if errors.Is(err, tasksource.ErrNoChanges) {
				return nil, follow.ErrNoChanges
			}

			return trackerStatuses(rows), err
		}
		p.List = func(ctx context.Context) ([]follow.TaskStatus, error) {
			rows, err := trackerList(ctx, t)

			return trackerStatuses(rows), err
		}

		p.Closed = func(ctx context.Context, id string) (bool, bool) {
			r, err := t.Reference(ctx, id)
			if err != nil {
				return false, false
			}

			info, err := tasksource.Info(ctx, t, r)

			return info.Closed, err == nil && info.Stated
		}
	}

	if root := t.Layout.StorageRoot; root != "" && s.sup != nil {
		p.Nudge = func(event string) { s.sup.Nudge(string(root), "", "request "+event, true) }
	}
}
