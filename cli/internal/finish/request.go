package finish

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"
	"time"

	"github.com/amberpixels/f10/cli/internal/edition"
	"github.com/amberpixels/f10/cli/internal/hostops"
	"github.com/amberpixels/f10/cli/internal/ref"
	"github.com/amberpixels/f10/cli/internal/target"
	"github.com/amberpixels/f10/cli/internal/ui"
)

// A Request is a finish as its caller words it.
type Request struct {
	Token string // the task id, any bundle member, or "" for the branch's
	Close string // the riders the PR delivers: ids, all or none
	Flags Flags
	// WontDoOf is the task a duplicate or superseded won't-do names
	WontDoOf string
	// Cwd and Workspace are where the caller runs; a finish from inside the
	// task's own workspace closes it last
	Cwd, Workspace string
	// Caller is who asks: the command, or the API for a client
	Caller Caller
	// NoLanding and ConfirmHead are FinishInput's
	NoLanding   error
	ConfirmHead string
}

// Run finishes the task req names in t's project, writing the report to w
// and the janitor's lines to progress.
func Run(ctx context.Context, w, progress io.Writer, t *target.Target, req Request, out *Finished) error {
	in, err := inputOf(ctx, t, req)
	if err != nil {
		return err
	}

	// drive's own finish runs under the lease drive holds, so only a caller
	// from outside takes it
	lease, err := Lease(edition.From(ctx), t.Layout.StorageRoot.Path(), in.Task.ID)
	if err != nil {
		return err
	}
	defer lease.Release()

	in.Outcome = out
	in.Sweep = func(ctx context.Context) {
		SweepIfDue(
			ctx,
			progress,
			t.Layout.StorageRoot.JanitorStamp(),
			time.Now(),
			func(ctx context.Context) ([]string, error) { return Janitor(ctx, JanitorFor(t)) },
		)
	}

	err = Finish(ctx, w, in)

	return exitOf(err)
}

// inputOf is req as a finish's input, refused where its flags or its task
// cannot make one. It reads the task and changes nothing.
func inputOf(ctx context.Context, t *target.Target, req Request) (FinishInput, error) {
	f := req.Flags
	if f.Keep && (f.Merge || f.LeaveOpen) {
		return FinishInput{}, errors.New(
			"--keep keeps a spike's experiment, which has no PR to --merge or leave --local")
	}

	if err := refuseWontDoMix(req); err != nil {
		return FinishInput{}, err
	}

	// a checkout with no origin lands here, through a host with no requests
	h, err := hostops.LandingHostOf(t)
	if err != nil {
		return FinishInput{}, err
	}

	r, suffix, branch, err := Ref(ctx, t, req.Token)
	if err != nil {
		return FinishInput{}, err
	}

	if suffix != "" && r.Bundle != nil {
		return FinishInput{}, fmt.Errorf("%s ships in bundle %s, which takes no suffix", r.ID, r.Label())
	}

	// any member finishes the whole bundle, found by its lead
	r = r.Head()

	var closing []string

	if v := strings.TrimSpace(req.Close); v != "" {
		if len(r.Riders()) == 0 {
			return FinishInput{}, fmt.Errorf("--close names riders, and %s ships alone", r.ID)
		}

		resolve := func(tok string) (ref.Ref, error) { return t.Reference(ctx, tok) }
		if closing, err = CloseChoice(r, v, resolve); err != nil {
			return FinishInput{}, err
		}
	}

	in := InputFor(t, cmp.Or(t.Layout.MainRoot, t.Layout.CheckoutRoot), h, r)
	in.Cwd, in.Workspace, in.Caller = req.Cwd, req.Workspace, req.Caller
	in.NoLanding, in.ConfirmHead = req.NoLanding, req.ConfirmHead
	in.Suffix, in.Branch = suffix, branch
	in.Flags = f
	in.Close = closing

	if req.Flags.WontDo.NeedsOther() {
		if in.Other, err = wontDoOther(ctx, t, r, req.WontDoOf); err != nil {
			return FinishInput{}, err
		}
	}

	return in, nil
}

// exitOf gives each choice the code its skill asks by. Someone else's PR
// alone is 3 and the riders alone 7. The self-close or parent question, or
// several choices at once, is 9.
func exitOf(err error) error {
	var (
		ce ChoicesError
		fp ForeignPullError
		re RidersError
		sc SelfCloseError
		pe ParentError
		st StaleTextError
		so SignOffError
	)

	switch {
	case errors.As(err, &ce):
		return ui.Exit(ui.ExitChoices, "%v", ce)
	case errors.As(err, &fp):
		return ui.Refuse(ui.ExitDeclined, "finish it from its own checkout, or let its author finish it", "%v", fp)
	case errors.As(err, &so):
		return ui.Exit(ui.ExitSignOffs, "%v", so)
	case errors.As(err, &re):
		return ui.Exit(ui.ExitRiders, "%v", re)
	case errors.As(err, &st):
		return ui.Exit(ui.ExitChoices, "%v", st)
	case errors.As(err, &sc):
		return ui.Exit(ui.ExitChoices, "%v", sc)
	case errors.As(err, &pe):
		return ui.Exit(ui.ExitChoices, "%v", pe)
	}

	return err
}

// refuseWontDoMix refuses the flags a won't-do cannot carry. Those are a merge
// mode, a spike's keep, a discard and a riders answer, because the whole
// bundle is abandoned. It also refuses an other task the reason takes none of.
func refuseWontDoMix(req Request) error {
	f := req.Flags
	if f.WontDo == "" {
		if strings.TrimSpace(req.WontDoOf) != "" {
			return errors.New(
				"a task to name as the duplicate or replacement goes with --wont-do duplicate or superseded",
			)
		}

		return nil
	}

	switch {
	case f.Merge || f.LeaveOpen || f.Keep || f.Discard:
		return errors.New(
			"--wont-do closes the task without landing it, so it takes no --merge, --local, --keep or --discard",
		)
	case strings.TrimSpace(req.Close) != "":
		return errors.New("--wont-do abandons the whole bundle, so it takes no --close")
	case f.WontDo.NeedsOther() && strings.TrimSpace(req.WontDoOf) == "":
		return fmt.Errorf("--wont-do %s names the other task: --wont-do %s <task-id>", f.WontDo, f.WontDo)
	case !f.WontDo.NeedsOther() && strings.TrimSpace(req.WontDoOf) != "":
		return fmt.Errorf("--wont-do names another task only as duplicate or superseded: "+
			"--wont-do duplicate %s", strings.TrimSpace(req.WontDoOf))
	}

	return nil
}

// wontDoOther resolves the task a duplicate or superseded close names. A
// transient task is refused, since its id means nothing on the tracker.
func wontDoOther(ctx context.Context, t *target.Target, task ref.Ref, token string) (ref.Ref, error) {
	other, err := t.Reference(ctx, strings.TrimSpace(token))
	if err != nil {
		return ref.Ref{}, err
	}

	switch {
	case other.Transient():
		return ref.Ref{}, fmt.Errorf("%s is a task only on this machine, so the tracker cannot link it: "+
			"capture it first", other.ID)
	case slices.Contains(task.Members(), other.ID):
		return ref.Ref{}, fmt.Errorf("%s cannot be a duplicate of, or superseded by, itself", other.ID)
	}

	return other, nil
}
