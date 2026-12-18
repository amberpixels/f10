package panerun

import (
	"context"
	"errors"
	"regexp"
	"strings"
	"time"

	"github.com/amberpixels/f10/cli/internal/agentctl"
)

// An Outcome is how a wait ended.
type Outcome int

const (
	Exited   Outcome = iota // the command ended; Code holds its exit code
	Ready                   // the until pattern showed in its output
	TimedOut                // still running when the wait gave up
)

// ErrPaneGone is a pane closed before its command recorded an exit.
var ErrPaneGone = errors.New("its pane closed before the command finished")

// WaitOpts tune Wait. Until, when set, ends the wait once it matches the
// output; Poll is how often it looks.
type WaitOpts struct {
	Until   *regexp.Regexp
	Timeout time.Duration
	Poll    time.Duration
}

// untilLines is how much of the pane an until pattern is matched against.
const untilLines = 1000

// Wait waits on run until it exits, its output matches opts.Until, or
// opts.Timeout passes. The status is read once more after the pane is gone,
// since the command may have finished just before the pane closed.
func Wait(
	ctx context.Context,
	panes agentctl.CommandPanes,
	reg Registry,
	run Run,
	opts WaitOpts,
) (Outcome, int, error) {
	poll := opts.Poll
	if poll <= 0 {
		poll = 500 * time.Millisecond
	}

	var deadline time.Time
	if opts.Timeout > 0 {
		deadline = time.Now().Add(opts.Timeout)
	}

	for {
		if code, done, err := reg.Status(run.ID); err != nil || done {
			return Exited, code, err
		}

		open, err := panes.PaneExists(ctx, run.Kept.Pane)
		if err != nil {
			return 0, 0, err
		}

		if !open {
			if code, done, err := reg.Status(run.ID); err != nil || done {
				return Exited, code, err
			}

			return 0, 0, ErrPaneGone
		}

		if opts.Until != nil {
			out, err := panes.ReadPane(ctx, run.Kept.Pane, untilLines)
			if err != nil {
				return 0, 0, err
			}

			if opts.Until.MatchString(After(out, run.ID)) {
				return Ready, 0, nil
			}
		}

		if !deadline.IsZero() && !time.Now().Before(deadline) {
			return TimedOut, 0, nil
		}

		timer := time.NewTimer(poll)

		select {
		case <-ctx.Done():
			timer.Stop()

			return 0, 0, ctx.Err()
		case <-timer.C:
		}
	}
}

// After is the output below the line that started run id, so a pattern
// never matches the typed command itself. With that line scrolled away, all
// the output is the command's.
func After(out, id string) string {
	i := strings.LastIndex(out, id)
	if i < 0 {
		return out
	}

	if nl := strings.IndexByte(out[i:], '\n'); nl >= 0 {
		return out[i+nl+1:]
	}

	return ""
}
