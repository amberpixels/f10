package start

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"

	"github.com/amberpixels/f10/cli/internal/agentctl"
	"github.com/amberpixels/f10/cli/internal/drivectl"
	"github.com/amberpixels/f10/cli/internal/facts"
	"github.com/amberpixels/f10/cli/internal/forge"
	"github.com/amberpixels/f10/cli/internal/hostops"
	"github.com/amberpixels/f10/cli/internal/launch"
	"github.com/amberpixels/f10/cli/internal/ref"
	"github.com/amberpixels/f10/cli/internal/runplan"
	"github.com/amberpixels/f10/cli/internal/stack"
	"github.com/amberpixels/f10/cli/internal/target"
	"github.com/amberpixels/f10/cli/internal/taskid"
	"github.com/amberpixels/f10/cli/internal/taskwrite"
	"github.com/amberpixels/f10/cli/internal/ui"
	"github.com/amberpixels/f10/cli/internal/worktree"
)

// A Request is a start as its caller words it: the task or PR, how far the
// agent runs, and the flow, pace, base and agent profile, any of them empty.
type Request struct {
	Token string // the task id, with an optional suffix, or a PR url or #n
	Mode  string // "" ships; launch.ModePlan or launch.ModeDiscuss stop earlier
	Flow  string
	Pace  string
	After string // the task this one builds on
	Base  string // a branch to start from
	Task  string // the task a picked-up PR is for
	Agent string
	Model string
	Note  string
	Also  []string // the other tasks a discussion covers, after Token
}

// Prepare settles everything a start needs before anything is created:
// every refusal a request can meet happens here.
func Prepare(ctx context.Context, t *target.Target, req Request) (StartInput, error) {
	if err := RefuseFlags(req); err != nil {
		return StartInput{}, err
	}

	token := strings.TrimSpace(req.Token)
	if token == "" {
		return StartInput{}, errors.New("start needs a task id")
	}

	run, err := runplan.ResolveRun(ctx, t.Effective, runplan.RunInput{Pace: req.Pace})
	if err != nil {
		return StartInput{}, err
	}

	fl, err := run.Flow(req.Flow)
	if err != nil {
		return StartInput{}, err
	}

	pick, pr, err := PickupFor(ctx, t, token)
	if err != nil {
		return StartInput{}, err
	}

	note := strings.TrimSpace(req.Note)
	if err := RefuseNote(req.Mode, pick, note); err != nil {
		return StartInput{}, err
	}

	if err := RefuseLandedPlan(req.Mode, pick); err != nil {
		return StartInput{}, err
	}

	r, suffix, err := startRef(ctx, t, token, pick, pr, req)
	if err != nil {
		return StartInput{}, err
	}

	var promoted []string

	if r, promoted, err = promoteForFlow(ctx, t, r, fl, req.Mode); err != nil {
		return StartInput{}, err
	}

	discussion, err := settleDiscussion(ctx, t, r, pick, req)
	if err != nil {
		return StartInput{}, err
	}

	in := StartInput{
		Main:     cmp.Or(t.Layout.MainRoot, t.Layout.CheckoutRoot),
		Driver:   t.Driver(),
		Task:     r,
		Suffix:   suffix,
		Mode:     req.Mode,
		Flow:     fl,
		Pace:     strings.ToLower(strings.TrimSpace(req.Pace)),
		Base:     req.Base,
		Storage:  t.Layout.StorageRoot,
		TasksDir: FilesTasksDir(t.Effective, t.Layout.StorageRoot),
		Title:    worktree.TitleLookup(t, r.Number),
		Pick:     pick,
		Note:     note,
		Landed:   LandedFor(t),
		Tracker:  stack.TrackerFor(t),

		Discussion: discussion,
	}

	if pick == nil {
		in.Started = StartedMove(t)
	} else if req.Mode != launch.ModeDiscuss {
		in.Join = joinNow(in.Main)
	}

	if err := startDependency(ctx, t, &in, r, pick, req.After, req.Base); err != nil {
		return StartInput{}, err
	}

	if err := startProfile(ctx, t, &in, req); err != nil {
		return StartInput{}, err
	}

	// after startProfile, which replaces the notes before it
	in.Notes = append(in.Notes, promoted...)

	if req.Mode == launch.ModeDiscuss && pick == nil {
		in.Closed = describeClosed(ctx, t, discussedLabels(r, discussion))
		if discussion != nil {
			discussion.Closed = in.Closed
		}

		for _, c := range in.Closed {
			in.Notes = append(in.Notes, c.Note())

			// a closed task is never moved back to started
			if c.ID == r.Label() {
				in.Started = nil
			}
		}
	}

	return in, nil
}

// promoteForFlow makes each transient task of the run a tracker task before
// its branch is named, unless the flow needs none. A start that only plans
// or discusses never promotes, because thinking about an idea must not
// publish it, and neither does one whose transient already has a branch.
func promoteForFlow(
	ctx context.Context,
	t *target.Target,
	r ref.Ref,
	fl runplan.ShipFlow,
	mode string,
) (ref.Ref, []string, error) {
	if fl.Untracked || mode == launch.ModePlan || mode == launch.ModeDiscuss {
		return r, nil, nil
	}

	var notes []string

	members := r.Members()

	for i, id := range members {
		if !taskid.IsTransient(id) {
			continue
		}

		idx, err := stack.LoadBranchIndex(ctx, t.Dir)
		if err != nil {
			return r, nil, err
		}

		// work already under the transient id ships as it is
		if taskwrite.BranchHasWork(ctx, t, idx.Linked(id)) {
			continue
		}

		to, said, err := promote(ctx, t, id)
		if err != nil {
			return r, nil, fmt.Errorf("promoting %s before its branch is made: %w", id, err)
		}

		notes = append(notes, fmt.Sprintf("%s is now %s on the tracker, created from its text as written", id, to.ID))
		notes = append(notes, said...)
		members[i] = to.ID
	}

	if len(notes) == 0 {
		return r, nil, nil
	}

	out, err := t.Reference(ctx, strings.Join(members, ref.Separator))
	if err != nil {
		return r, nil, err
	}

	return out.Head(), notes, nil
}

// RefuseFlags refuses the exclusive pairs before anything is looked up.
func RefuseFlags(req Request) error {
	return drivectl.RefusePairs(req.Flow, req.Mode, req.After, req.Base)
}

// startRef is the task the run starts and its suffix: a picked-up PR's one
// task, else the token's task, widened to its bundle's lead.
func startRef(
	ctx context.Context,
	t *target.Target,
	token string,
	pick *hostops.Pickup,
	pr forge.PR,
	req Request,
) (ref.Ref, string, error) {
	task := strings.TrimSpace(req.Task)

	var (
		r      ref.Ref
		suffix string
		err    error
	)

	if task, err = PickedTask(t.Effective.IDPrefix, t.HostIssues(), pick, pr, task); err != nil {
		return ref.Ref{}, "", err
	}

	switch {
	case pick != nil:
		if err := RefusePickupFlags(req.Flow, req.After, req.Base); err != nil {
			return ref.Ref{}, "", err
		}

		if strings.Contains(task, ref.Separator) {
			return ref.Ref{}, "", fmt.Errorf("--task %s: a PR is picked up for one task, not a bundle", task)
		}

		if r, err = t.Reference(ctx, task); err != nil {
			return ref.Ref{}, "", fmt.Errorf("%s: %w", pick.URL, err)
		}

		r.Bundle = nil
	default:
		var id string

		id, suffix = ref.SplitSuffix(token)

		if r, err = t.Reference(ctx, id); err != nil {
			return ref.Ref{}, "", err
		}

		if suffix != "" && r.Bundle != nil {
			return ref.Ref{}, "", fmt.Errorf("%s ships in bundle %s, which takes no suffix", r.ID, r.Label())
		}

		// any member starts, or reopens, the whole bundle under its lead
		r = r.Head()
	}

	return r, suffix, nil
}

// startDependency fetches a picked-up PR, or settles the task this one is
// stacked on: --after, else the body's After: line unless --base named a ref.
func startDependency(
	ctx context.Context,
	t *target.Target,
	in *StartInput,
	r ref.Ref,
	pick *hostops.Pickup,
	after, base string,
) error {
	var err error

	switch {
	case pick != nil:
		if err := FetchPickup(ctx, in.Main, pick); err != nil {
			return err
		}
	case after != "":
		afterRef, err := t.Reference(ctx, after)
		if err != nil {
			return fmt.Errorf("--after: %w", err)
		}

		in.After = afterRef.Head().ID
	case base == "":
		if in.After, in.Notes, err = AfterFromBody(ctx, in.Tracker, in.Main, r); err != nil {
			return err
		}
	}

	return nil
}

// startProfile resolves the agent profile from --agent or --model over the
// project's default.
func startProfile(ctx context.Context, t *target.Target, in *StartInput, req Request) error {
	flag, err := runplan.ProfileFlag(req.Agent, req.Model)
	if err != nil {
		return err
	}

	profile, lines, err := defaultProfile(ctx, t, runplan.RunInput{Pace: req.Pace, Profile: flag})
	if err != nil {
		return err
	}

	in.Profile, in.ProfileFlagged = profile, flag != ""
	in.Notes = append(lines, in.Notes...)

	return nil
}

// defaultProfile is the profile a task's agent starts on under in, with the
// lines a report says about it.
func defaultProfile(
	ctx context.Context, t *target.Target, in runplan.RunInput,
) (agentctl.Profile, []string, error) {
	run, err := runplan.ResolveRun(ctx, t.Effective, in)
	if err != nil {
		return agentctl.Profile{}, nil, err
	}

	layers, err := run.Agents(ctx)
	if err != nil {
		return agentctl.Profile{}, nil, err
	}

	resolved := layers.ProfileFor(facts.AgentKeyDefault, "")

	return resolved.Profile, resolved.Lines(runplan.ClaudeSettingsPath()), nil
}

// RefuseNote stops a note no prompt can carry: only the prompts that stop
// and wait are plain text, and a driven chain's arguments belong to its
// skills.
func RefuseNote(mode string, pick *hostops.Pickup, note string) error {
	if note == "" || mode == launch.ModeDiscuss || (pick != nil && mode != launch.ModePlan) {
		return nil
	}

	return fmt.Errorf("%q: a note goes to an agent that stops and waits, with --discuss or a PR picked up; "+
		"a driven run takes its instructions from the task", note)
}

// RefuseLandedPlan stops --plan on a merged or closed PR: its diff is no
// starting point once it landed, and going on from it is a task of its own.
func RefuseLandedPlan(mode string, pick *hostops.Pickup) error {
	if pick == nil || !pick.Landed() || mode != launch.ModePlan {
		return nil
	}

	return fmt.Errorf("--plan continues an open PR; %s is %s: start its task by id to go on from it",
		pick.URL, pick.State)
}

// RefusePickupFlags stops the flags a picked-up PR has no use for: its
// branch and base are the PR's, and nobody ships someone else's PR unread.
func RefusePickupFlags(flow, after, base string) error {
	switch {
	case after != "" || base != "":
		return errors.New("--after and --base do not apply to a PR: its branch and its base are the PR's")
	case flow != "":
		return errors.New(
			"--local and --flow do not apply to a PR: the agent summarises it and waits, or plans with --plan",
		)
	}

	return nil
}

// idPiece splits one task word of a start line into its ids and the
// bundle, order and profile marks between them, which stay as typed.
var idPiece = regexp.MustCompile(`[^+,@:]+|[+,@:]`)

// PromoteArgs promotes the transient tasks a batch's line names and writes
// their tracker ids into it, so no batch record or branch holds a transient
// id. Only the task words and --after's value are read, never a flag's
// value. A plan-only batch, or one on an untracked flow, keeps its line.
func PromoteArgs(ctx context.Context, t *target.Target, argv []string) ([]string, []string, error) {
	a, err := drivectl.ParseDriveArgs(argv)
	if err != nil || a.PlanOnly || a.Plan != nil || t.Effective.UntrackedFlow(a.Flow) {
		return argv, nil, nil //nolint:nilerr // the caller parses the line again and reports what it cannot read
	}

	idx, err := stack.LoadBranchIndex(ctx, t.Dir)
	if err != nil {
		return argv, nil, err
	}

	var (
		notes []string
		fail  error
	)

	done := map[string]string{}

	promote := func(id string) string {
		if _, _, ok := taskid.ParseTransient(id); !ok || fail != nil {
			return id
		}

		if to, ok := done[strings.ToUpper(id)]; ok {
			return to
		}

		r, err := t.Reference(ctx, id)
		if err != nil {
			fail = err

			return id
		}

		if !r.Transient() || taskwrite.BranchHasWork(ctx, t, idx.Linked(r.ID)) {
			return id
		}

		to, said, err := promote(ctx, t, r.ID)
		if err != nil {
			fail = fmt.Errorf("promoting %s before its branch is made: %w", r.ID, err)

			return id
		}

		done[strings.ToUpper(id)] = to.ID
		notes = append(notes, fmt.Sprintf("%s is now %s on the tracker, created from its text as written", r.ID, to.ID))
		notes = append(notes, said...)

		return to.ID
	}

	out := slices.Clone(argv)

	for i := 0; i < len(out); i++ {
		word := out[i]
		name, value, inline := strings.Cut(word, "=")

		if f, ok := drivectl.DriveFlagNamed(name); ok && f.Value != "" {
			switch {
			case name == "--after" && inline:
				out[i] = name + "=" + promote(value)
			case name == "--after" && i+1 < len(out):
				out[i+1] = promote(out[i+1])
			}

			if !inline {
				i++ // the value is the flag's, never a task
			}

			continue
		}

		if strings.HasPrefix(word, "-") || strings.Contains(word, "://") {
			continue
		}

		out[i] = taskWord(word, promote)
	}

	return out, notes, fail
}

// taskWord applies promote to each id of a task word, a :profile left as
// it is.
func taskWord(word string, promote func(string) string) string {
	var b strings.Builder

	profile := false

	for _, piece := range idPiece.FindAllString(word, -1) {
		switch {
		case piece == ":":
			profile = true
		case strings.ContainsAny(piece, "+,@"):
			profile = false
		case !profile:
			piece = promote(piece)
		}

		b.WriteString(piece)
	}

	return b.String()
}

// promote gives the transient task id a tracker task, and returns what the
// create warned about, a line each, for the start's notes.
func promote(ctx context.Context, t *target.Target, id string) (ref.Ref, []string, error) {
	var warn strings.Builder

	to, _, err := taskwrite.Promote(ctx, &warn, t, taskwrite.Promotion{ID: id})

	var said []string

	for line := range strings.Lines(warn.String()) {
		if line = strings.TrimSpace(strings.TrimPrefix(line, ui.Prefixed(""))); line != "" {
			said = append(said, line)
		}
	}

	return to, said, err
}
