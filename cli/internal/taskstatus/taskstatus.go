// Package taskstatus writes the status moments f10 causes onto a project's
// tracker. GitHub takes its issue statuses, and a host without them takes
// open or closed. A driver takes the words tracker.status declares.
package taskstatus

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/amberpixels/f10/cli/internal/forge"
	"github.com/amberpixels/f10/cli/internal/hostops"
	"github.com/amberpixels/f10/cli/internal/ref"
	"github.com/amberpixels/f10/cli/internal/target"
	"github.com/amberpixels/f10/cli/internal/tasksource"
)

// A Moment is a point in a task's life that f10 causes. facts.StatusMoments
// lists the moments tracker.status may map.
type Moment string

const (
	Started    Moment = "started"    // f10 start opened its worktree
	Shipped    Moment = "shipped"    // f10 pr create opened its PR
	Finished   Moment = "finished"   // f10 finish landed it
	Dropped    Moment = "dropped"    // f10 finish --wont-do closed it with nothing landed
	Reopened   Moment = "reopened"   // its PR closed unmerged, which no command applies yet
	Duplicate  Moment = "duplicate"  // f10 finish --wont-do duplicate; falls back to dropped's word
	Superseded Moment = "superseded" // f10 finish --wont-do superseded; falls back to dropped's word
)

// notPlanned is the close a won't-do moment takes on a host with no issue
// statuses: hostops closes it with GitHub's not planned reason, which a bare
// close would record as completed, and GitLab closes it plainly.
const notPlanned = "not planned"

// WontDo reports a moment that closes a task without landing it.
func (m Moment) WontDo() bool { return m == Dropped || m == Duplicate || m == Superseded }

// nativeDefaults are the GitHub statuses a moment takes when tracker.status
// names no word for it.
var nativeDefaults = map[Moment]string{
	Started:  "In progress",
	Shipped:  "In review",
	Finished: "Done",
	Dropped:  "Not planned",
	Reopened: "In progress",
}

// A Mover resolves moments to words and writes them through the tracker's
// Update, so a driver, a files tracker and the host take one path.
type Mover struct {
	t    *target.Target
	host *hostops.Host // set when the host's issues are the tracker
	// write is the tracker's Update with a status, which a test swaps
	write func(context.Context, ref.Ref, string) error
}

// For is the mover of t's tracker. One where nothing takes a write (off, no
// driver and not the host's issues, a checkout with no origin) moves nothing.
func For(t *target.Target) Mover {
	m := Mover{t: t}

	switch {
	case t.Effective == nil || t.Effective.TrackerStatusOff:
		return m
	case t.Driver() != nil || t.Files():
	case t.HostCloses() && !t.Probes.LocalOnly():
		h, err := hostops.HostOf(t)
		if err != nil {
			return m
		}

		m.host = &h
	default:
		return m
	}

	m.write = func(ctx context.Context, task ref.Ref, word string) error {
		return tasksource.TasksFor(t).Update(ctx, io.Discard, task, hostops.Props{Status: word})
	}

	return m
}

// Enabled reports a tracker f10 writes statuses on.
func (m Mover) Enabled() bool { return m.write != nil }

// Word is the status the moment writes, "" for none. The declared word
// comes first, and reopened falls back to started's. On the host, GitHub's
// own statuses follow. Without them finished is `closed`, since such an
// issue is only open or closed.
func (m Mover) Word(ctx context.Context, moment Moment) string {
	word, _ := m.word(ctx, moment)

	return word
}

// Move writes the moment's word on task. It reports false when there is none.
func (m Mover) Move(ctx context.Context, task ref.Ref, moment Moment) (bool, error) {
	word, err := m.word(ctx, moment)
	if word == "" {
		return false, err
	}

	return true, m.write(ctx, task, word)
}

// ShippedWord is shipped's word as pr create writes it, "" to skip it.
// report_back: off skips it. On the host's issues, a word that would close
// the issue is skipped too, because the merge's closing keyword closes it.
func (m Mover) ShippedWord(ctx context.Context) string {
	if !m.Enabled() || !m.t.Effective.ReportBack {
		return ""
	}

	word := m.Word(ctx, Shipped)
	if word != "" && m.host != nil && m.closes(ctx, word) {
		return ""
	}

	return word
}

// MoveShipped moves every member of task to its shipped status, and turns
// each failure into a note.
func (m Mover) MoveShipped(ctx context.Context, task ref.Ref) []string {
	if _, err := m.word(ctx, Shipped); err != nil && m.t.Effective.ReportBack {
		return []string{fmt.Sprintf("%s was not moved to its shipped status: %v", task.ID, err)}
	}

	return m.writeAll(ctx, task, Shipped, m.ShippedWord(ctx))
}

// word is Word, with the error of a status list that could not be read. A
// move that read would have named is then skipped, and the caller says so,
// where a host without statuses skips it by design.
func (m Mover) word(ctx context.Context, moment Moment) (string, error) {
	if !m.Enabled() {
		return "", nil
	}

	declared := m.t.Effective.TrackerStatus
	if w := declared[string(moment)]; w != "" {
		return w, nil
	}

	if moment == Reopened && declared[string(Started)] != "" {
		return declared[string(Started)], nil
	}

	if moment.WontDo() && declared[string(Dropped)] != "" {
		return declared[string(Dropped)], nil
	}

	if m.host == nil {
		return "", nil
	}

	_, err := m.host.Statuses(ctx)

	switch {
	case err == nil && moment.WontDo():
		return nativeDefaults[Dropped], nil
	case err == nil:
		return nativeDefaults[moment], nil
	case moment == Finished:
		return "closed", nil
	case moment.WontDo() && errors.Is(err, forge.ErrUnsupported):
		return notPlanned, nil
	case errors.Is(err, forge.ErrUnsupported):
		return "", nil
	}

	return "", fmt.Errorf("reading the issue statuses: %w", err)
}

// MoveAll moves each member to the moment, in order. It returns the members
// moved, the members left (a failed move or no word) and each failure by id,
// so every caller words its own notes.
func MoveAll(
	ctx context.Context, members []ref.Ref, moment Moment, move func(context.Context, ref.Ref, Moment) (bool, error),
) ([]ref.Ref, []ref.Ref, map[string]error) {
	var (
		moved, left []ref.Ref
		errs        map[string]error
	)

	for _, member := range members {
		applied, err := move(ctx, member, moment)
		if err != nil {
			if errs == nil {
				errs = map[string]error{}
			}

			errs[member.ID] = err
		}

		if err != nil || !applied {
			left = append(left, member)

			continue
		}

		moved = append(moved, member)
	}

	return moved, left, errs
}

// writeAll writes word on every member of task. The status trails work that
// already happened, so a failure is a note, never an error.
func (m Mover) writeAll(ctx context.Context, task ref.Ref, moment Moment, word string) []string {
	if word == "" {
		return nil
	}

	write := func(ctx context.Context, r ref.Ref, _ Moment) (bool, error) { return true, m.write(ctx, r, word) }
	_, left, errs := MoveAll(ctx, task.MemberRefs(), moment, write)

	return failedNotes(left, errs, moment)
}

// failedNotes words each failure in left, in order, for a status that trails
// work already done.
func failedNotes(left []ref.Ref, errs map[string]error, moment Moment) []string {
	var notes []string

	for _, member := range left {
		if err := errs[member.ID]; err != nil {
			notes = append(notes, fmt.Sprintf("%s was not moved to its %s status: %v", member.ID, moment, err))
		}
	}

	return notes
}

// closes reports a host word that closes the issue: closed or done, as
// Update reads them, or an issue status whose category is closed.
func (m Mover) closes(ctx context.Context, word string) bool {
	switch strings.ToLower(strings.TrimSpace(word)) {
	case "closed", "close", "done":
		return true
	}

	s, err := m.host.Status(ctx, word)

	return err == nil && s.Closed
}
