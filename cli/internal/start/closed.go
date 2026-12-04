package start

import (
	"cmp"
	"context"
	"fmt"
	"strings"

	"github.com/amberpixels/f10/cli/internal/daemon"
	"github.com/amberpixels/f10/cli/internal/drivectl"
	"github.com/amberpixels/f10/cli/internal/gitx"
	"github.com/amberpixels/f10/cli/internal/hostops"
	"github.com/amberpixels/f10/cli/internal/launch"
	"github.com/amberpixels/f10/cli/internal/ref"
	"github.com/amberpixels/f10/cli/internal/regression"
	"github.com/amberpixels/f10/cli/internal/stack"
	"github.com/amberpixels/f10/cli/internal/target"
	"github.com/amberpixels/f10/cli/internal/tasksource"
)

const (
	shippedShown = 10  // shipping commits a prompt lists before "and N more"
	openListed   = 200 // open tasks read for an id one digit off
)

// A closedCheck tells a closed task from one a start may run. A task with
// a live branch is a run being resumed, such as a drive finishing a PR whose
// merge closed the issue, so it never counts as closed here; a merged head
// left on origin with nothing past it is no such branch.
type closedCheck struct {
	tr       stack.Tracker
	branched func(ctx context.Context, id string) bool
	// landed reports a commit on the default branch naming the task, the
	// proof for a tracker that states no state
	landed func(ctx context.Context, id string) bool
}

func closedCheckFor(t *target.Target) closedCheck {
	main := cmp.Or(t.Layout.MainRoot, t.Layout.CheckoutRoot)
	tr := stack.TrackerFor(t)

	return closedCheck{
		tr: tr,
		branched: func(ctx context.Context, id string) bool {
			has, err := stack.HasLiveTaskBranch(ctx, main, id, tr.Landed)

			return err != nil || has
		},
		landed: func(ctx context.Context, id string) bool {
			return len(regression.TaskLandings(ctx, main, regression.DefaultRef(ctx, main), regression.LandingQuery{
				Prefix: t.Effective.IDPrefix, IDs: map[string]bool{strings.ToUpper(id): true},
			})) > 0
		},
	}
}

// ClosedStart is the labels of the closed tasks when the start should open
// a discussion instead, else nil. It switches when every task is closed with
// no branch, or when a bundle has a closed member, because the drive judges
// a bundle by its lead and would ship that member again. A failed read
// counts as open, so the check never blocks a start. A var, so a test of a
// caller fakes the tracker's answer.
var ClosedStart = func(ctx context.Context, t *target.Target, ids []string) []string {
	return closedCheckFor(t).all(ctx, ids)
}

// A Switch is a flow start turned into a discussion, because every task it
// names is closed.
type Switch struct {
	Note  string // what the user is told first
	Token string
	Tasks []string // the other ids, after Token
	After string
	Base  string
	Agent string
}

// ClosedSwitch is the discussion the flow start a becomes when every task it
// names is closed, nil otherwise. The CLI and the API both call it, so the
// switch reads one way wherever a start comes from. A resume, a range or an
// answer goes on with a drive already agreed, so it is never switched. The
// daemon's own drive process is not switched either, because its caller
// already checked.
func ClosedSwitch(ctx context.Context, t *target.Target, a drivectl.DriveArgs) *Switch {
	if a.Resume > 0 || a.Span || len(a.Answers) > 0 || len(a.Tasks) == 0 || daemon.EnvOf(daemon.ResumeEnv) != "" {
		return nil
	}

	labels := ClosedStart(ctx, t, a.Tasks)
	if labels == nil {
		return nil
	}

	profile := switchProfile(a)

	return &Switch{
		Note:  SwitchNote(labels, switchDropped(a), profile),
		Token: a.Tasks[0],
		Tasks: a.Tasks[1:],
		After: a.After,
		Base:  a.Base,
		Agent: cmp.Or(a.Agent, profile),
	}
}

// switchProfile is the first task's :profile when no run-wide --agent or
// --model replaces it, because the discussion opens that task's worktree.
func switchProfile(a drivectl.DriveArgs) string {
	if a.Agent != "" || len(a.Profiles) == 0 {
		return ""
	}

	return a.Profiles[0]
}

// switchDropped names the flags a discussion takes no use of, and the other
// tasks' profiles, since one agent opens.
func switchDropped(a drivectl.DriveArgs) []string {
	var out []string

	if a.PlanOnly {
		out = append(out, "--plan")
	}

	if a.Flow != "" {
		out = append(out, "--flow "+a.Flow)
	}

	if a.Pace != "" {
		out = append(out, "--pace "+a.Pace)
	}

	for i, p := range a.Profiles {
		if i > 0 && p != "" {
			out = append(out, a.Tasks[i]+":"+p)
		}
	}

	return out
}

func (c closedCheck) all(ctx context.Context, ids []string) []string {
	if len(ids) == 0 {
		return nil
	}

	var (
		labels  []string
		open    bool
		bundled bool
	)

	for _, token := range ids {
		id, _ := ref.SplitSuffix(strings.TrimSpace(token))

		r, err := c.tr.Resolve(ctx, id)
		if err != nil {
			open = true

			continue
		}

		r = r.Head()
		if !c.closed(ctx, r) {
			open = true

			continue
		}

		labels = append(labels, r.Label())
		bundled = bundled || len(r.Riders()) > 0
	}

	if len(labels) == 0 || open && !bundled {
		return nil
	}

	return labels
}

// closed: a bundle counts as closed when any member is, since starting it
// would ship that member again. A tracker's stated state decides; for one
// that states none, a commit on the default branch naming the member does,
// never an archived plan, which a multi-PR task's first finish leaves too.
// A failed read is open, since the check only warns.
func (c closedCheck) closed(ctx context.Context, r ref.Ref) bool {
	if c.branched(ctx, r.ID) {
		return false
	}

	for _, m := range r.MemberRefs() {
		info, err := c.tr.Info(ctx, m)
		if err != nil {
			continue
		}

		if info.Stated && info.Closed ||
			!info.Stated && !c.tr.Storage.PlanLive(m.ID) && c.landed != nil && c.landed(ctx, m.ID) {
			return true
		}
	}

	return false
}

// SwitchNote is the line a start that became a discussion prints, naming
// the flags a discussion has no use for.
func SwitchNote(labels, dropped []string, profile string) string {
	n := fmt.Sprintf("%s %s closed: opening a discussion instead of running the flow",
		strings.Join(labels, ", "), map[bool]string{true: "is", false: "are"}[len(labels) == 1])

	if profile != "" {
		n += ", on the " + profile + " profile"
	}

	if len(dropped) > 0 {
		n += " (" + strings.Join(dropped, ", ") + " dropped)"
	}

	return n
}

// describeClosed reads, for each discussed task that is closed, what
// shipped it and the open tasks a typo would have meant.
func describeClosed(ctx context.Context, t *target.Target, labels []string) []launch.Closed {
	c := closedCheckFor(t)
	main := cmp.Or(t.Layout.MainRoot, t.Layout.CheckoutRoot)
	prefix := t.Effective.IDPrefix

	var (
		out  []launch.Closed
		open []hostops.Row
		read bool
	)

	for _, label := range labels {
		r, err := c.tr.Resolve(ctx, label)
		if err != nil || !c.closed(ctx, r.Head()) {
			continue
		}

		r = r.Head()

		if !read {
			open, read = openTasks(ctx, t), true
		}

		d := shipped(ctx, main, prefix, shippingIDs(ctx, c.tr, r))
		d.ID = r.Label()

		for _, row := range open {
			if oneDigitOff(r.ID, row.ID) {
				d.Typos = append(d.Typos, fmt.Sprintf("%s (%s)", row.ID, row.Title))
			}
		}

		out = append(out, d)
	}

	return out
}

// shippingIDs is the task's members and every subtask, closed ones kept,
// since a parent ships through its subtasks.
func shippingIDs(ctx context.Context, tr stack.Tracker, r ref.Ref) map[string]bool {
	ids := map[string]bool{}
	for _, id := range r.Members() {
		ids[strings.ToUpper(id)] = true
	}

	if tr.AllChildren == nil {
		return ids
	}

	if rows, err := tr.AllChildren(ctx, r); err == nil {
		for _, row := range rows {
			ids[strings.ToUpper(row.ID)] = true
		}
	}

	return ids
}

// openTasks is the tracker's open tasks, none when the read fails.
func openTasks(ctx context.Context, t *target.Target) []hostops.Row {
	rows, err := tasksource.TasksFor(t).List(ctx, openListed)
	if err != nil {
		return nil
	}

	out := rows[:0]

	for _, row := range rows {
		if !tasksource.ClosedState(row.Status) {
			out = append(out, row)
		}
	}

	return out
}

// shipped reads the default branch's commits that name one of ids
// (regression.TaskLandings), newest first.
func shipped(ctx context.Context, dir, prefix string, ids map[string]bool) launch.Closed {
	landings := regression.TaskLandings(ctx, dir, regression.DefaultRef(ctx, dir),
		regression.LandingQuery{Prefix: prefix, IDs: ids})

	var d launch.Closed

	for i, l := range landings {
		if i < shippedShown {
			d.Shipped = append(d.Shipped, l.Short+" "+l.Subject)
		} else {
			d.More++
		}
	}

	if len(landings) > 0 {
		tags := gitx.Out(ctx, dir, "tag", "--contains", landings[0].SHA, "--sort=creatordate")
		d.Release, _, _ = strings.Cut(tags, "\n")
	}

	return d
}

// oneDigitOff says b is a's id with exactly one digit changed: the typo
// that starts FT-530 for FT-570.
func oneDigitOff(a, b string) bool {
	ap, an, ok1 := cutNumber(a)
	bp, bn, ok2 := cutNumber(b)

	if !ok1 || !ok2 || !strings.EqualFold(ap, bp) || len(an) != len(bn) {
		return false
	}

	diff := 0

	for i := range an {
		if an[i] != bn[i] {
			diff++
		}
	}

	return diff == 1
}

// cutNumber splits an id at its last dash into the prefix and the digits.
func cutNumber(id string) (string, string, bool) {
	i := strings.LastIndex(id, "-")
	if i < 0 || i == len(id)-1 {
		return "", "", false
	}

	for _, r := range id[i+1:] {
		if r < '0' || r > '9' {
			return "", "", false
		}
	}

	return id[:i], id[i+1:], true
}
