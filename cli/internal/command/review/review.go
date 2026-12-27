// Package review is the f10 review command: it reads, awaits, triggers,
// acknowledges and settles the remote review on a PR or MR.
package review

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/urfave/cli/v3"

	"github.com/amberpixels/f10/cli/internal/command"
	"github.com/amberpixels/f10/cli/internal/hostops"
	"github.com/amberpixels/f10/cli/internal/render"
	"github.com/amberpixels/f10/cli/internal/reviews"
	"github.com/amberpixels/f10/cli/internal/target"
	"github.com/amberpixels/f10/cli/internal/ui"
)

// Command is the review noun, which reads the declared remote review off the branch's request.
// The Review section's four facts and the optional settled mark are the whole
// configuration; only ack, settle and trigger write to the host.
func Command() *cli.Command {
	return &cli.Command{
		Name:     "review",
		Hidden:   true,
		Category: command.Plumbing,
		Usage:    "read, await or acknowledge the remote review of a branch's PR or MR",
		Commands: []*cli.Command{
			{
				Name:      "pick",
				Usage:     "write the latest unhandled review to stdout",
				ArgsUsage: "[number]",
				Flags: []cli.Flag{
					ui.JSONFlag("emit the review as JSON instead of markdown"),
					&cli.BoolFlag{Name: "latest", Usage: "the latest review whether handled or settled"},
				},
				Action: runReviewPick,
			},
			{
				Name:      "wait",
				Usage:     "poll until the latest unhandled review is done, within a budget",
				ArgsUsage: "[number]",
				Flags: []cli.Flag{
					ui.JSONFlag("emit the review as JSON instead of markdown"),
					&cli.DurationFlag{Name: "budget", Value: 10 * time.Minute, Usage: "give up after this long"},
					&cli.DurationFlag{Name: "every", Value: 20 * time.Second, Usage: "poll interval"},
					&cli.TimestampFlag{
						Name:   "since",
						Usage:  "count only a review posted or updated after this time, as trigger printed it",
						Config: cli.TimestampConfig{Layouts: []string{time.RFC3339}},
					},
				},
				Action: runReviewWait,
			},
			{
				Name:      "trigger",
				Usage:     "perform the declared manual trigger: post its comment or request its review",
				ArgsUsage: "[number]",
				Action:    runReviewTrigger,
			},
			{
				Name:      "ack",
				Usage:     "mark the latest unhandled review handled, the way Review declares",
				ArgsUsage: "[number]",
				Flags: []cli.Flag{
					&cli.StringFlag{
						Name:  "id",
						Usage: "the review to mark, as pick printed it, instead of the latest unhandled",
					},
				},
				Action: runReviewAck,
			},
			{
				Name:      "settle",
				Usage:     "mark a review settled, the way Review declares, unless it changed since it was read",
				ArgsUsage: "[number]",
				Flags: []cli.Flag{
					&cli.StringFlag{Name: "id", Required: true, Usage: "the review's id, as pick printed it"},
					&cli.StringFlag{
						Name:     "revision",
						Required: true,
						Usage:    "the revision the review was read at, as pick printed it",
					},
				},
				Action: runReviewSettle,
			},
			{
				Name: "round",
				Usage: "print the task's findings directory, its latest round and the next one, or why none is " +
					"allowed (exit 3)",
				ArgsUsage: "[task-id]",
				Flags: []cli.Flag{
					ui.JSONFlag("emit the rounds as JSON"),
					&cli.BoolFlag{
						Name: "snapshot",
						Usage: "keep the tree the next round reads under a local ref, and print its " +
							"reviewed: and snapshot: header lines",
					},
				},
				Action: runReviewRound,
			},
		},
	}
}

// remoteReviewer refuses before any host call, each refusal naming what to fix.
func remoteReviewer(ctx context.Context, cmd *cli.Command) (*reviews.Reviewer, error) {
	t, err := target.For(ctx, cmd)
	if err != nil {
		return nil, err
	}

	f := t.Effective.Review
	if err := f.Validate(); err != nil {
		return nil, err
	}

	h, err := hostops.HostOf(t)
	if err != nil {
		return nil, err
	}

	return reviews.NewReviewer(ctx, h, f, cmd.Args().First())
}

func runReviewPick(ctx context.Context, cmd *cli.Command) error {
	rv, err := remoteReviewer(ctx, cmd)
	if err != nil {
		return err
	}

	pick := rv.Pick
	if cmd.Bool("latest") {
		pick = rv.Latest
	}

	r, err := pick(ctx)
	if err != nil {
		return err
	}

	return writeReview(ctx, cmd, rv, r)
}

func runReviewWait(ctx context.Context, cmd *cli.Command) error {
	rv, err := remoteReviewer(ctx, cmd)
	if err != nil {
		return err
	}

	r, err := AwaitReview(ctx, rv, cmd.Timestamp("since"), cmd.Duration("budget"), cmd.Duration("every"))
	if err != nil {
		return err
	}

	return writeReview(ctx, cmd, rv, r)
}

// AwaitReview reads everything short of done (nothing posted, still running,
// not updated after since, a transient host error) as "not yet", quoting the
// last reason when the budget expires.
func AwaitReview(
	ctx context.Context,
	rv *reviews.Reviewer,
	since time.Time,
	budget, every time.Duration,
) (reviews.RemoteReview, error) {
	if every <= 0 {
		return reviews.RemoteReview{}, ui.Refuse(
			ui.ExitUsage,
			"pass --every as a positive duration, such as 30s",
			"--every must be positive",
		)
	}

	deadline := time.Now().Add(budget)

	var last string

	for {
		r, err := rv.Pick(ctx)

		switch {
		case err == nil && !since.IsZero() && !r.UpdatedAt.After(since):
			last = "the latest review (" + r.URL + ") predates " + since.UTC().Format(time.RFC3339)
		case err == nil && r.Done:
			return r, nil
		case err == nil:
			last = "the latest review (" + r.URL + ") is not done"
		default:
			last = err.Error()
		}

		remaining := time.Until(deadline)
		if remaining <= 0 {
			return reviews.RemoteReview{}, fmt.Errorf(
				"no completed review from %s within %s: %s",
				rv.Facts.Reviewer,
				budget,
				last,
			)
		}

		timer := time.NewTimer(min(every, remaining))

		select {
		case <-ctx.Done():
			timer.Stop()

			return reviews.RemoteReview{}, ctx.Err()
		case <-timer.C:
		}
	}
}

func runReviewTrigger(ctx context.Context, cmd *cli.Command) error {
	rv, err := remoteReviewer(ctx, cmd)
	if err != nil {
		return err
	}

	what, url, at, err := rv.Trigger(ctx)
	if err != nil {
		return err
	}

	_, err = fmt.Fprintf(cmd.Writer, "%s  %s  %s\n", at.UTC().Format(time.RFC3339), what, url)

	return err
}

func runReviewAck(ctx context.Context, cmd *cli.Command) error {
	rv, err := remoteReviewer(ctx, cmd)
	if err != nil {
		return err
	}

	r, err := rv.AckTarget(ctx, cmd.String("id"))
	if err != nil {
		return err
	}

	what, err := rv.Ack(ctx, r)
	if err != nil {
		return err
	}

	_, err = fmt.Fprintf(cmd.Writer, "%s  %s  %s\n", r.ID, what, r.URL)

	return err
}

func runReviewSettle(ctx context.Context, cmd *cli.Command) error {
	rv, err := remoteReviewer(ctx, cmd)
	if err != nil {
		return err
	}

	r, err := rv.SettleTarget(ctx, cmd.String("id"), cmd.String("revision"))
	if err != nil {
		return err
	}

	what, err := rv.Settle(ctx, r)
	if err != nil {
		return err
	}

	_, err = fmt.Fprintf(cmd.Writer, "%s  %s  %s\n", r.ID, what, r.URL)

	return err
}

func writeReview(ctx context.Context, cmd *cli.Command, rv *reviews.Reviewer, r reviews.RemoteReview) error {
	if cmd.Bool("json") {
		return ui.JSON(cmd.Writer, r)
	}

	return render.WriteDoc(ctx, cmd.Writer, rv.H.Dir, ReviewDoc(r))
}

func ReviewDoc(r reviews.RemoteReview) string {
	var b strings.Builder

	fmt.Fprintf(&b, "# review by %s · %s\n\n", r.Author, r.Kind)

	state := "not done"
	if r.Done {
		state = "done"
	}

	handled := "unhandled"
	if r.Handled {
		handled = "handled"
	}

	meta := []string{r.URL, r.SHA, "posted " + r.CreatedAt.UTC().Format(time.RFC3339), state, handled}
	if r.Settled {
		meta = append(meta, "settled")
	}

	if r.Stale {
		meta = append(meta, "stale")
	}

	meta = append(meta, "revision "+r.Revision)

	if !r.UpdatedAt.IsZero() && !r.UpdatedAt.Equal(r.CreatedAt) {
		meta = append(meta, "updated "+r.UpdatedAt.UTC().Format(time.RFC3339))
	}

	b.WriteString(strings.Join(meta, " · "))
	b.WriteString("\n\n")
	b.WriteString(strings.TrimSpace(r.Body))
	b.WriteString("\n")

	return b.String()
}
