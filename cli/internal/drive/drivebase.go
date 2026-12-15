package drive

import (
	"context"
	"strings"

	"github.com/amberpixels/f10/cli/internal/branchmeta"
	"github.com/amberpixels/f10/cli/internal/gitx"
	"github.com/amberpixels/f10/cli/internal/stack"
	"github.com/amberpixels/f10/cli/internal/state"
)

// A waitBase is the base a ship waits on: a run in this batch, or a base
// another batch or none holds, read by its branch alone.
type waitBase struct {
	ID, Branch string
	run        *DriveRun // nil for a base outside the batch
	// origin is set for an outside base with no local branch when first read,
	// which --after stacks on as origin holds it
	origin bool
}

// ref is the ref b's branch is read at.
func (b *waitBase) ref() string {
	if b.origin {
		return "refs/remotes/origin/" + b.Branch
	}

	return "refs/heads/" + b.Branch
}

// waitBase is what r's ship waits on: its listed base, else the base outside
// the batch its run's wait names. The outside one is read from the branch's
// dependency once and kept, because finish unsets that record when it merges.
func (in *DriveInput) waitBase(ctx context.Context, r *DriveRun, run *state.Run) *waitBase {
	if r.Base != nil {
		return &waitBase{ID: r.Base.Task.Ref.ID, Branch: r.Base.O.Branch, run: r.Base}
	}

	if r.Outside != nil || run == nil || run.Wait == "" {
		return r.Outside
	}

	after, err := branchmeta.Get(ctx, in.Main, r.O.Branch, branchmeta.After)
	if err != nil || after == "" || !strings.EqualFold(after, run.Wait) {
		return nil
	}

	branch, err := branchmeta.Get(ctx, in.Main, r.O.Branch, branchmeta.AfterBranch)
	if err != nil || branch == "" {
		return nil
	}

	local, err := gitx.Ref(ctx, in.Main, "refs/heads/"+branch)
	if err != nil {
		return nil
	}

	r.Outside = &waitBase{ID: after, Branch: branch, origin: local == ""}

	return r.Outside
}

// gateBase is the base next holds skill on: a listed base for any skill but
// finish, and an outside base only for a ship that stopped on it, parked here
// or, on a fresh drive with nothing in memory, still on its run file.
func (in *DriveInput) gateBase(ctx context.Context, r *DriveRun, skill string) *waitBase {
	switch {
	case skill == "finish":
		return nil
	case r.Base != nil:
		return in.waitBase(ctx, r, nil)
	case skill != "ship":
		return nil
	case r.Outside != nil:
		return r.Outside
	}

	run, _ := in.run(r.O.Path)
	if run == nil || !state.Stopped(run.Ship) {
		return nil
	}

	return in.waitBase(ctx, r, run)
}

// baseThrough reports b done: a listed run ended well, and an outside base
// merged, which finish marks on the dependent as landed and by deleting the
// base's branch where it was read.
func (in *DriveInput) baseThrough(ctx context.Context, r *DriveRun, b *waitBase) bool {
	if b.run != nil {
		return b.run.through()
	}

	landed, err := branchmeta.Get(ctx, in.Main, r.O.Branch, branchmeta.Landed)
	if err == nil && strings.EqualFold(landed, b.ID) {
		return true
	}

	head, err := gitx.Ref(ctx, in.Main, b.ref())

	return err == nil && head == ""
}

// baseReleased reports b's code there for a dependent, as released reads a
// listed run; an outside base's branch is read against the default branch.
// Callers ask baseThrough first, since an outside base done has no branch.
func (in *DriveInput) baseReleased(ctx context.Context, b *waitBase) bool {
	if b.run != nil {
		return in.released(ctx, b.run)
	}

	def, err := stack.LocalDefault(ctx, in.Main)
	if err != nil {
		return false
	}

	if b.origin {
		return stack.OriginBaseHasCode(ctx, in.Main, b.Branch, def)
	}

	return stack.BaseHasCode(ctx, in.Main, b.Branch, def)
}

// waitingOn names the base a parked task waits on, listed or outside.
func (r *DriveRun) waitingOn() string {
	if r.Base != nil {
		return r.Base.Task.Ref.ID
	}

	if r.Outside != nil {
		return r.Outside.ID
	}

	return r.Task.Base
}
