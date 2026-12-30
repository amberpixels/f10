package start

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/amberpixels/f10/cli/internal/agentctl"
	"github.com/amberpixels/f10/cli/internal/agents"
	"github.com/amberpixels/f10/cli/internal/asks"
	"github.com/amberpixels/f10/cli/internal/auditmap"
	"github.com/amberpixels/f10/cli/internal/edition"
	"github.com/amberpixels/f10/cli/internal/flock"
	"github.com/amberpixels/f10/cli/internal/gitx"
	"github.com/amberpixels/f10/cli/internal/launch"
	"github.com/amberpixels/f10/cli/internal/runplan"
	"github.com/amberpixels/f10/cli/internal/skillrun"
	"github.com/amberpixels/f10/cli/internal/stack"
	"github.com/amberpixels/f10/cli/internal/target"
	"github.com/amberpixels/f10/cli/internal/textx"
	"github.com/amberpixels/f10/cli/internal/worktree"
)

// A SkillRequest is a skill to start on a project, with no task.
type SkillRequest struct {
	Skill    string
	Args     string
	By       string    // who asks, in a word
	Progress io.Writer // where a wait is reported, nil for nowhere
}

// skillLockWait is how long a start or a close waits for another one. A
// start waits on a shell and an agent, so it can hold the lock for a while.
const skillLockWait = time.Minute

// ErrSkillArgs is a start refused for what it was asked to cover.
var ErrSkillArgs = errors.New("not started")

// SkillBusyError is a start refused because a run of the skill is not over.
type SkillBusyError struct{ Status skillrun.Status }

func (e SkillBusyError) Error() string {
	msg := fmt.Sprintf("this project has %s %s already, and it %s",
		article(e.Status.Skill), e.Status.Skill, standing(e.Status.State))
	if e.Status.Why != "" {
		msg += ": " + e.Status.Why
	}

	if e.Status.State == skillrun.Stopped {
		msg += "; close it first (" + edition.CLI() + " skill close " + e.Status.Skill + ")"
	}

	return msg
}

func article(word string) string {
	if word != "" && strings.ContainsRune("aeiou", rune(word[0])) {
		return "an"
	}

	return "a"
}

func standing(s skillrun.State) string {
	switch s {
	case skillrun.Asking:
		return "waits for your answer"
	case skillrun.Reported:
		return "is done"
	case skillrun.Stopped:
		return "stopped"
	case skillrun.Unknown:
		return "cannot be read"
	case skillrun.Starting, skillrun.Working:
	}

	return "is running"
}

// SkillRuns is the project's started skills with where each stands on host.
func SkillRuns(ctx context.Context, t *target.Target, host skillrun.Host) ([]skillrun.Status, error) {
	return skillrun.All(ctx, t.Layout.StorageRoot, host, time.Now())
}

// ErrNoHost is a start with no agent host to open an agent in.
var ErrNoHost = errors.New("no agent can be opened")

// HostNow asks the agent host for its agents. Its Err is why none can be
// opened: a host that was quit still looks reachable until it is asked.
func HostNow(ctx context.Context) skillrun.Host {
	b := agents.Agents("")
	if err := b.Available(); err != nil {
		return skillrun.Host{Err: err}
	}

	l, ok := b.(agentctl.Lister)
	if !ok {
		return skillrun.Host{Err: fmt.Errorf("%s does not list its agents", b.Name())}
	}

	list, err := l.Agents(ctx)

	return skillrun.Host{Agents: list, Err: err}
}

// SkillBase is the commit a skill started now would work at: the default
// branch, where a task with no base starts too.
func SkillBase(ctx context.Context, t *target.Target) (auditmap.Source, error) {
	src := auditmap.SourceOf(t)
	src.Dir = mainOf(t)

	rev := stack.DefaultBranch(ctx, src.Dir)
	if rev == "" {
		rev = "HEAD"
	}

	sha, err := gitx.Exec(ctx, src.Dir, "rev-parse", "--verify", rev+"^{commit}")
	if err != nil {
		return src, fmt.Errorf("reading the default branch: %w", err)
	}

	src.Head = strings.TrimSpace(sha)

	return src, nil
}

func mainOf(t *target.Target) string {
	if t.Layout.MainRoot != "" {
		return t.Layout.MainRoot
	}

	return t.Layout.CheckoutRoot
}

// StartSkill opens an agent on the project for a listed skill. It gets a
// worktree of its own, because the host would hand back the person's session
// in the main checkout, whose files can also change under a long run. One run
// of a skill goes at a time, and a finished one is closed first.
func StartSkill(ctx context.Context, t *target.Target, req SkillRequest) (skillrun.Run, []string, error) {
	// a page that closes must not leave half a start behind
	ctx = context.WithoutCancel(ctx)

	sk, err := skillrun.Find(edition.From(ctx), req.Skill)
	if err != nil {
		return skillrun.Run{}, nil, err
	}

	args, err := sk.Args(req.Args)
	if err != nil {
		return skillrun.Run{}, nil, fmt.Errorf("%w: %w", ErrSkillArgs, err)
	}

	store := skillrun.In(t.Layout.StorageRoot)

	release, err := flock.Wait(store.Lock(), skillLockWait)
	if err != nil {
		return skillrun.Run{}, nil, fmt.Errorf("another start is under way: %w", err)
	}
	defer release()

	src, err := SkillBase(ctx, t)
	if err != nil {
		return skillrun.Run{}, nil, err
	}

	if err := sk.Check(ctx, src, t.Layout.StorageRoot, args); err != nil {
		return skillrun.Run{}, nil, fmt.Errorf("%w: %w", ErrSkillArgs, err)
	}

	host := HostNow(ctx)
	if host.Err != nil {
		return skillrun.Run{}, nil, fmt.Errorf("%w: %w", ErrNoHost, host.Err)
	}

	profile, _, err := defaultProfile(ctx, t, runplan.RunInput{})
	if err != nil {
		return skillrun.Run{}, nil, err
	}

	notes, err := makeRoom(ctx, t, host, sk.Name)
	if err != nil {
		return skillrun.Run{}, nil, err
	}

	now := time.Now()
	main := mainOf(t)
	r := skillrun.Run{
		Skill: sk.Name, Args: args, Started: now, By: req.By, Commit: src.Head,
		Branch: stack.FreeName(ctx, main, sk.Name+"/"+now.Format("20060102-1504")),
	}
	r.ID = strings.ReplaceAll(r.Branch, "/", "-")

	if r.Worktree, err = worktree.Checkout(ctx, main, r.Branch, r.Commit, true); err != nil {
		return skillrun.Run{}, nil, err
	}

	note, err := openSkill(ctx, t, store, &r, sk, profile.Over(agentctl.Profile{}), req.Progress)
	if err != nil {
		return skillrun.Run{}, nil, errors.Join(err, discard(ctx, t, r))
	}

	return r, textx.AppendNote(notes, note), nil
}

// makeRoom closes the skill's finished and declined runs, and refuses over
// any other.
func makeRoom(ctx context.Context, t *target.Target, host skillrun.Host, skill string) ([]string, error) {
	runs, err := SkillRuns(ctx, t, host)
	if err != nil {
		return nil, err
	}

	for _, st := range runs {
		if st.Skill == skill && st.State != skillrun.Reported && !st.Declined {
			return nil, SkillBusyError{Status: st}
		}
	}

	var notes []string

	for _, st := range runs {
		if st.Skill != skill {
			continue
		}

		note, err := closeRun(ctx, t, st.Run)
		if err != nil {
			return nil, fmt.Errorf("closing the last %s: %w", skill, err)
		}

		notes = textx.AppendNote(notes, note)
	}

	return notes, nil
}

// openSkill opens r's workspace and starts its agent. The record is saved
// first, because the prompt can be on the agent's command line and its hooks
// then look the run up before the start returns.
func openSkill(
	ctx context.Context, t *target.Target, store skillrun.Store, r *skillrun.Run, sk skillrun.Skill,
	profile agentctl.Profile, progress io.Writer,
) (string, error) {
	if err := store.Save(*r); err != nil {
		return "", err
	}

	ws, _, err := agents.Agents(mainOf(t)).Open(ctx, r.Worktree, r.Branch)
	if err != nil {
		return "", err
	}

	r.Workspace = ws.ID

	if err := errors.Join(store.Save(*r), makeStorageDirs(t.Layout.StorageRoot)); err != nil {
		return "", err
	}

	name := agentctl.AgentName(r.Skill, "", r.Worktree)
	l := &pendingLaunch{
		agent: name, profile: profile,
		args:    LaunchArgs(profile, t.Layout.StorageRoot, r.Worktree, true),
		waiting: shellWait(progress, ws.Slot),
	}
	text := sk.Prompt(edition.From(ctx), r.Args)
	sent := time.Now()

	argv, err := l.start(ctx, r.Worktree, ws, text)
	if err != nil {
		return "", err
	}

	r.Agent = name
	if err := store.Save(*r); err != nil {
		return "", err
	}

	if argv {
		return "", nil
	}

	b := agents.Agents(r.Worktree)
	if err := promptStarted(ctx, b, name, text); err != nil {
		return "", err
	}

	return launch.WatchEnter(ctx, b, r.Worktree, name, text, sent), nil
}

// discard takes back what a failed start made. The worktree is new, so
// nothing in it is anyone's.
func discard(ctx context.Context, t *target.Target, r skillrun.Run) error {
	return errors.Join(
		closeWorkspace(ctx, t, r),
		worktree.RemoveCheckout(ctx, mainOf(t), r.Worktree, r.Branch),
		skillrun.In(t.Layout.StorageRoot).Remove(r.ID),
	)
}

// ErrNoSkillRun is a close of a skill that has no run.
var ErrNoSkillRun = errors.New("there is no run of it to close")

// CloseSkill ends a finished or a stopped run: its workspace, then its
// worktree and branch. The note names what was kept.
func CloseSkill(ctx context.Context, t *target.Target, skill string) (string, error) {
	ctx = context.WithoutCancel(ctx)

	release, err := flock.Wait(skillrun.In(t.Layout.StorageRoot).Lock(), skillLockWait)
	if err != nil {
		return "", fmt.Errorf("a start is under way: %w", err)
	}
	defer release()

	runs, err := SkillRuns(ctx, t, HostNow(ctx))
	if err != nil {
		return "", err
	}

	for _, st := range runs {
		if st.Skill != skill {
			continue
		}

		if st.State != skillrun.Reported && st.State != skillrun.Stopped {
			return "", SkillBusyError{Status: st}
		}

		return closeRun(ctx, t, st.Run)
	}

	return "", fmt.Errorf("%s: %w", skill, ErrNoSkillRun)
}

func closeRun(ctx context.Context, t *target.Target, r skillrun.Run) (string, error) {
	main := mainOf(t)

	kept, err := workIn(ctx, main, r)
	if err != nil {
		return "", err
	}

	if err := closeWorkspace(ctx, t, r); err != nil {
		return "", err
	}

	note := ""

	wts, err := gitx.Worktrees(ctx, main)
	if err != nil {
		return "", err
	}

	switch {
	case stack.WorktreeOf(wts, r.Branch) == "":
		// removed by hand
	case kept != "":
		note = fmt.Sprintf("kept %s: it holds %s", r.Worktree, kept)
	default:
		if err := worktree.RemoveCheckout(ctx, main, r.Worktree, r.Branch); err != nil {
			return "", err
		}
	}

	// an ask of an agent that is gone can never be answered
	key := asks.Key(t.Layout.StorageRoot.Path(), r.Skill)
	if _, open, err := asks.Get(asks.Dir(ctx), key); err == nil && open {
		_, _ = asks.Claim(asks.Dir(ctx), key, asks.ByCancelled, "", false, time.Now())
	}

	return note, skillrun.In(t.Layout.StorageRoot).Remove(r.ID)
}

// workIn is what the run's worktree holds that a removal would lose.
func workIn(ctx context.Context, main string, r skillrun.Run) (string, error) {
	wts, err := gitx.Worktrees(ctx, main)
	if err != nil || stack.WorktreeOf(wts, r.Branch) == "" {
		return "", err
	}

	dirty, err := gitx.Exec(ctx, r.Worktree, "status", "--porcelain")
	if err != nil {
		return "", err
	}

	if strings.TrimSpace(dirty) != "" {
		return "uncommitted changes", nil
	}

	own, err := gitx.Exec(ctx, main, "rev-list", "--count", r.Commit+".."+r.Branch, "--")
	if err != nil {
		return "", err
	}

	if strings.TrimSpace(own) != "0" {
		return "commits of its own", nil
	}

	return "", nil
}

// closeWorkspace closes the run's workspace when the host still shows it.
func closeWorkspace(ctx context.Context, t *target.Target, r skillrun.Run) error {
	b := agents.Agents(mainOf(t))

	wss, err := b.Workspaces(ctx)
	if err != nil {
		return err
	}

	ws := worktree.WorkspaceAt(wss, r.Worktree)
	if ws == nil {
		return nil
	}

	if land := worktree.WorkspaceAt(wss, mainOf(t)); land != nil {
		if err := agents.LeaveWorkspace(ctx, b, ws.ID, land.ID); err != nil {
			return err
		}
	}

	return b.Close(ctx, ws.ID)
}
