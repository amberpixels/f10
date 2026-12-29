package finish

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/amberpixels/f10/cli/internal/forge"
	"github.com/amberpixels/f10/cli/internal/ref"
	"github.com/amberpixels/f10/cli/internal/textx"
	"github.com/amberpixels/f10/cli/internal/trace"
)

// A bundle's riders at finish. The PR body says which riders the PR
// delivers: `Closes #n` closes one on merge, `Part of #n` leaves it open.
// The drive and the watcher follow the body; a manual finish asks once,
// offering the body's choice, and --close overrides it.

const (
	closeAll  = "all"
	closeNone = "none"
)

// A RidersError is a bundle finished without --close: nothing changed.
type RidersError struct {
	task ref.Ref
	body []string // the riders the PR body closes
	read bool     // the body was read; false with no PR, or a tracker that is not the host
}

func (e RidersError) Error() string {
	msg := fmt.Sprintf("%s ships with riders %s: pass --close with the riders this change delivers "+
		"(ids, %s or %s); the rest stay open", e.task.ID, strings.Join(e.task.Riders(), ", "), closeAll, closeNone)

	switch {
	case !e.read:
		return msg
	case len(e.body) == 0:
		return msg + "; the PR body closes none of them: --close " + closeNone + " follows it"
	default:
		return msg + "; the PR body closes " + strings.Join(e.body, ", ") +
			": --close " + strings.Join(e.body, ",") + " follows it"
	}
}

// CloseChoice reads --close; a token outside the bundle is a typo, refused.
func CloseChoice(task ref.Ref, value string, resolve func(string) (ref.Ref, error)) ([]string, error) {
	riders := task.Riders()

	tokens := strings.FieldsFunc(value, func(r rune) bool { return r == ',' || r == ' ' })

	switch {
	case len(tokens) == 1 && strings.EqualFold(tokens[0], closeAll):
		return slices.Clone(riders), nil
	case len(tokens) == 1 && strings.EqualFold(tokens[0], closeNone):
		return []string{}, nil
	}

	closing := []string{}

	for _, tok := range tokens {
		r, err := resolve(tok)
		if err != nil {
			return nil, fmt.Errorf("--close %s: %w", tok, err)
		}

		if !slices.Contains(riders, r.ID) {
			return nil, fmt.Errorf("--close %s: not a rider of %s (%s)", r.ID, task.ID, strings.Join(riders, ", "))
		}

		if !slices.Contains(closing, r.ID) {
			closing = append(closing, r.ID)
		}
	}

	return closing, nil
}

// settleRiders makes the merge close only the chosen riders: before the
// merge by editing the body's keywords, after one by reopening or closing
// each rider the body got the other way. A merge closes nothing on a
// tracker that is not the host, so settleTracker settles the riders there.
func settleRiders(
	ctx context.Context,
	in FinishInput,
	branch string,
	merged bool,
	title, mergedBody string,
) ([]string, error) {
	var kept, closing []ref.Ref

	for _, m := range in.Task.MemberRefs()[1:] {
		if slices.Contains(in.Close, m.ID) {
			closing = append(closing, m)
		} else {
			kept = append(kept, m)
		}
	}

	var notes []string

	// the tracker is not the host, so the merge closes nothing: settleTracker
	// closes the chosen riders with the lead, or names them
	if !in.HostCloses {
		return textx.AppendNote(notes, keptNote(kept)), nil
	}

	switch {
	case merged:
		var err error
		if notes, err = settleMerged(ctx, in, mergedBody, kept, closing); err != nil {
			return nil, err
		}
	default:
		body, err := in.Host.PRBody(ctx, branch)
		if err != nil {
			return nil, err
		}

		// a rerun after a failed merge may close a rider an earlier run kept
		edited := body
		for _, m := range kept {
			edited = forge.KeepOpen(edited, m.Number)
		}

		for _, m := range closing {
			edited = forge.CloseAgain(edited, m.Number)
		}

		edited = absentLines(edited, closing)

		if edited != body {
			// the keywords are this finish's own write, so the text must not
			// read as edited by hand if the merge then fails. A body with no
			// state block has no stamp, and takes the lines as they are
			if stamped, serr := trace.Restamp(title, body, title, edited); serr == nil {
				edited = stamped
			} else if _, held := trace.ParseState(body); held {
				return nil, serr
			}

			if err := in.Host.EditPull(ctx, branch, "", edited); err != nil {
				return nil, fmt.Errorf("editing the closing keywords in the PR body: %w", err)
			}
		}
	}

	return textx.AppendNote(notes, keptNote(kept)), nil
}

// settleMerged brings the riders in line with the choice after the merge
// acted on the body: a kept rider the body closed reopens, and a chosen one
// the body left under `Part of` closes.
func settleMerged(ctx context.Context, in FinishInput, body string, kept, closing []ref.Ref) ([]string, error) {
	var notes []string

	if reopen := bodyCloses(body, kept); len(reopen) > 0 {
		for _, m := range kept {
			if slices.Contains(reopen, m.ID) {
				if err := in.Host.SetIssueOpen(ctx, m.Number, true); err != nil {
					return nil, fmt.Errorf("reopening %s, which the merge closed: %w", m.ID, err)
				}
			}
		}

		notes = append(notes, "reopened "+strings.Join(reopen, ", ")+", which the merge had closed")
	}

	closedByMerge := bodyCloses(body, closing)

	var shut []string

	for _, m := range closing {
		if slices.Contains(closedByMerge, m.ID) {
			continue
		}

		if err := in.Host.SetIssueOpen(ctx, m.Number, false); err != nil {
			return nil, fmt.Errorf("closing %s, which the merge left open: %w", m.ID, err)
		}

		shut = append(shut, m.ID)
	}

	if len(shut) > 0 {
		notes = append(notes, "closed "+strings.Join(shut, ", ")+", which the merge had left open")
	}

	return notes, nil
}

func keptNote(kept []ref.Ref) string {
	if len(kept) == 0 {
		return ""
	}

	return "left open: " + strings.Join(refIDs(kept), ", ")
}

func refIDs(refs []ref.Ref) []string {
	ids := make([]string, 0, len(refs))
	for _, r := range refs {
		ids = append(ids, r.ID)
	}

	return ids
}
