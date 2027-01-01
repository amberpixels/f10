package taskwrite

import (
	"cmp"
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/amberpixels/f10/cli/internal/branchmeta"
	"github.com/amberpixels/f10/cli/internal/drivestore"
	"github.com/amberpixels/f10/cli/internal/fsx"
	"github.com/amberpixels/f10/cli/internal/gitx"
	"github.com/amberpixels/f10/cli/internal/hostops"
	"github.com/amberpixels/f10/cli/internal/ref"
	"github.com/amberpixels/f10/cli/internal/stack"
	"github.com/amberpixels/f10/cli/internal/storage"
	"github.com/amberpixels/f10/cli/internal/target"
	"github.com/amberpixels/f10/cli/internal/taskid"
	"github.com/amberpixels/f10/cli/internal/tasksource"
	"github.com/amberpixels/f10/cli/internal/transient"
	"github.com/amberpixels/f10/cli/internal/ui"
)

// A Promotion makes a transient task a tracker task.
type Promotion struct {
	ID string // the transient id
	// Doc is the drafted task, `# <title>` first. Empty promotes the
	// transient's own text, under the saved plan's title when there is one.
	Doc string
	// As names a tracker task that already exists for it: the user's answer
	// after a create whose outcome was unknown.
	As string
	// Clear drops the unknown-outcome mark, so the next run creates.
	Clear bool
	// Assignee is who gets the tracker task. Empty is tracker.create's
	// assignee, unless Unassigned.
	Assignee   string
	Unassigned bool
}

// Promote creates the tracker task for a transient one, or completes a
// promotion a failure cut short. Every step after the create is safe to
// run again. The create runs once, because its id is written in the same
// locked step, and an unknown outcome is marked and never retried.
func Promote(ctx context.Context, warn io.Writer, t *target.Target, p Promotion) (ref.Ref, string, error) {
	typed, number, ok := taskid.ParseTransient(strings.TrimSpace(p.ID))
	if !ok {
		return ref.Ref{}, "", fmt.Errorf("%s is not a transient task id, such as %s", p.ID,
			ref.TransientID(t.Effective.IDPrefix, "T12"))
	}

	if own := t.Effective.IDPrefix; typed != "" && own != "" && !strings.EqualFold(typed, own) {
		return ref.Ref{}, "", fmt.Errorf("%s is another project's transient task: this project's look like %s",
			strings.TrimSpace(p.ID), ref.TransientID(own, "T12"))
	}

	old := ref.Ref{
		ID:     ref.TransientID(cmp.Or(strings.ToUpper(typed), t.Effective.IDPrefix), number),
		Number: number, Origin: ref.OriginExplicit,
	}
	root := t.Layout.StorageRoot
	store := tasksource.TransientSource(t)

	var (
		promoted ref.Ref
		url      string
		existed  bool
		owed     string
	)

	err := tasksource.Locked(store, func(tx tasksource.Tx) error {
		doc, _, err := tx.Doc(old)
		if err != nil {
			return err
		}

		clean, err := refuseBranch(ctx, t, old.ID)
		if err != nil {
			return err
		}

		to, err := tx.Meta(old, transient.KeyPromoted)
		if err != nil {
			return err
		}

		existed = to != ""
		if !existed {
			if to, url, err = createPromoted(ctx, warn, t, tx, old, doc, p); err != nil || to == "" {
				return err
			}
		}

		if promoted, err = t.Reference(ctx, to); err != nil {
			return fmt.Errorf("%s names %s as its tracker task: %w", old.ID, to, err)
		}

		if owed, err = tx.Meta(old, transient.KeyAssign); err != nil {
			return err
		}

		if err := renameFiles(root, t.LoreRoot(), old.ID, promoted.ID); err != nil {
			return err
		}

		if err := renameBranches(ctx, t, clean, old.ID, promoted); err != nil {
			return err
		}

		return tx.Archive(old)
	})

	// after the lock, which other commands wait on for a few seconds only,
	// and after a failed rename too, since the task exists by then
	if promoted.ID != "" {
		assignPromoted(ctx, warn, t, promoted, p, existed, owed != "")
		carrySize(ctx, warn, t, old, promoted)

		if owed != "" {
			// a mark that stays only has a rerun assign the task again
			_ = tasksource.Locked(store, func(tx tasksource.Tx) error {
				return tx.SetMeta(old, map[string]string{transient.KeyAssign: ""})
			})
		}
	}

	return promoted, url, err
}

// assignPromoted gives the promoted task to whom p names, else to the
// default assignee when it is owed. A task that existed before this run
// took no assignee in its create, so a named one is written here.
func assignPromoted(
	ctx context.Context, warn io.Writer, t *target.Target, r ref.Ref, p Promotion, existed, owed bool,
) {
	switch {
	case existed && p.Assignee != "":
		if err := tasksource.Assign(ctx, t, r, p.Assignee); err != nil {
			ui.Warnf(
				warn,
				"%s was created earlier, and is not assigned to %s: %v; set it by hand",
				r.ID,
				p.Assignee,
				err,
			)
		}
	case existed && p.Unassigned && !owed:
		ui.Warnf(warn, "%s was created earlier, so an assignee it has stays; remove it by hand", r.ID)
	case owed && p.Assignee == "" && !p.Unassigned:
		assignDefault(ctx, warn, t, r)
	}
}

// createPromoted creates the tracker task and writes its id into the
// transient before the lock is released. It returns "" with no error when
// the run only cleared the unknown-outcome mark.
func createPromoted(
	ctx context.Context,
	warn io.Writer,
	t *target.Target,
	tx tasksource.Tx,
	old ref.Ref,
	doc string,
	p Promotion,
) (string, string, error) {
	if p.Clear {
		return "", "", tx.SetMeta(old, map[string]string{transient.KeyPromoting: ""})
	}

	if as := strings.TrimSpace(p.As); as != "" {
		r, err := t.Reference(ctx, as)
		if err != nil || r.Transient() {
			return "", "", fmt.Errorf("--as %s: not a tracker task id", as)
		}

		return r.ID, "", tx.SetMeta(old, map[string]string{transient.KeyPromoted: r.ID, transient.KeyPromoting: ""})
	}

	if mark, _ := tx.Meta(old, transient.KeyPromoting); mark == transient.Unknown {
		return "", "", fmt.Errorf("an earlier promotion of %s may have created its tracker task: check the tracker, "+
			"then run it again with `--as <tracker id>` when the task exists, or `--clear` when it does not", old.ID)
	}

	if strings.TrimSpace(p.Doc) != "" {
		doc = p.Doc
	} else if title := planTitle(t.Layout.StorageRoot, old.ID); title != "" {
		_, body, _ := strings.Cut(doc, "\n")
		doc = "# " + title + "\n" + body
	}

	doc = dropTransientAfter(doc, warn)

	// Promote writes the default assignee, once the id is saved below
	r, k, err := Create(ctx, warn, t, New{Doc: doc, Props: hostops.Props{Assignee: p.Assignee}, Unassigned: true})
	if err != nil {
		if strings.Contains(err.Error(), tasksource.MayExist) {
			_ = tx.SetMeta(old, map[string]string{transient.KeyPromoting: transient.Unknown})
		}

		return "", "", err
	}

	saved := map[string]string{transient.KeyPromoted: r.ID, transient.KeyPromoting: ""}
	if t.Effective.CreateAssignee != "" && p.Assignee == "" && !p.Unassigned {
		saved[transient.KeyAssign] = transient.AssignDefault
	}

	return r.ID, k.URL, tx.SetMeta(old, saved)
}

// planTitle is the title a saved plan's heading gives the task, "" for none.
func planTitle(root storage.Root, id string) string {
	data, err := os.ReadFile(root.Plan(id))
	if err != nil {
		return ""
	}

	line, _, _ := strings.Cut(strings.TrimLeft(string(data), " \t\r\n"), "\n")

	title, ok := strings.CutPrefix(line, "# ")
	if !ok {
		return ""
	}

	// a plan's heading opens with its task's id
	if head, rest, found := strings.Cut(title, ": "); found && strings.EqualFold(head, id) {
		title = rest
	}

	return strings.TrimSpace(title)
}

// dropTransientAfter leaves out an After: line that names a transient task,
// because the tracker's text must hold no transient id.
func dropTransientAfter(doc string, warn io.Writer) string {
	after := hostops.AfterIn(doc)
	if after == "" || !taskid.IsTransient(after) {
		return doc
	}

	ui.Warnf(warn, "left the After: line out, because %s is not on the tracker", after)

	return hostops.WithKey(doc, "After", "")
}

// refuseBranch refuses a transient whose branch has work on it, because
// its commits' trailers already name the transient id. It returns the
// linked branches with none, which the promotion renames.
func refuseBranch(ctx context.Context, t *target.Target, id string) ([]string, error) {
	idx, err := stack.LoadBranchIndex(ctx, t.Dir)
	if err != nil {
		return nil, err
	}

	linked := idx.Linked(id)

	for _, branch := range linked {
		if why := branchWork(ctx, t, branch); why != "" {
			return nil, fmt.Errorf("%s ships as it is: its branch %s %s", id, branch, why)
		}
	}

	return linked, nil
}

// BranchHasWork reports a branch of branches that a promotion refuses.
func BranchHasWork(ctx context.Context, t *target.Target, branches []string) bool {
	for _, branch := range branches {
		if branchWork(ctx, t, branch) != "" {
			return true
		}
	}

	return false
}

// branchWork is why a branch cannot be renamed for a tracker task: it is
// on origin, or it holds a commit past its base. "" is a clean branch.
func branchWork(ctx context.Context, t *target.Target, branch string) string {
	if gitx.Out(ctx, t.Dir, "rev-parse", "--verify", "--quiet", "refs/remotes/origin/"+branch) != "" {
		return "is on origin, and a pushed branch is not renamed"
	}

	base := cmp.Or(branchmeta.Out(ctx, t.Dir, branch, branchmeta.Tip), stack.DefaultBranch(ctx, t.Dir))
	if base == "" {
		// a checkout with no origin compares with its local trunk
		base, _ = stack.LocalDefault(ctx, t.Dir)
	}

	if base != "" && gitx.Out(ctx, t.Dir, "rev-list", "--count", base+".."+branch) != "0" {
		return "has commits whose trailers name the transient id"
	}

	return ""
}

// renameFiles moves the transient's files under the storage root to the
// tracker id. Its lore moves wherever the project keeps it, which is the
// checkout under lore: committed. Each move is skipped when its target
// exists, so a rerun completes a promotion a failure cut short.
func renameFiles(root storage.Root, lore, old, to string) error {
	moves := [][2]string{
		{root.Plan(old), root.Plan(to)},
		{root.Verdicts(old), root.Verdicts(to)},
		{root.Reviews(old), root.Reviews(to)},
		{root.DebugBrief(old), root.DebugBrief(to)},
		{filepath.Join(lore, old), filepath.Join(lore, to)},
	}

	for _, m := range moves {
		if !fsx.Exists(m[0]) || fsx.Exists(m[1]) {
			continue
		}

		if err := os.Rename(m[0], m[1]); err != nil {
			return fmt.Errorf("renaming %s for %s: %w", m[0], to, err)
		}
	}

	return rewriteLoreChange(filepath.Join(lore, to), old, to)
}

// rewriteLoreChange rewrites the `change:` line of each entry in dir, since
// the store keys an entry by that field and not by its directory alone.
func rewriteLoreChange(dir, old, to string) error {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil //nolint:nilerr // a task with no lore has nothing to rewrite
	}

	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".md") {
			continue
		}

		path := filepath.Join(dir, e.Name())

		data, err := os.ReadFile(path)
		if err != nil {
			return fmt.Errorf("rewriting the lore of %s: %w", to, err)
		}

		lines := strings.Split(string(data), "\n")
		changed := false

		for i, line := range lines {
			if i > 0 && strings.TrimSpace(line) == "---" {
				break
			}

			if v, ok := strings.CutPrefix(line, "change:"); ok && strings.TrimSpace(v) == old {
				lines[i], changed = "change: "+to, true
			}
		}

		if !changed {
			continue
		}

		//nolint:gosec // lore entries are read by every clone, as the store writes them
		if err := os.WriteFile(path, []byte(strings.Join(lines, "\n")), 0o644); err != nil {
			return fmt.Errorf("rewriting the lore of %s: %w", to, err)
		}
	}

	return nil
}

// renameBranches gives each clean branch of the transient the tracker
// task's name, links it to that task and renames the task in the batch
// records that hold it.
func renameBranches(ctx context.Context, t *target.Target, clean []string, old string, to ref.Ref) error {
	for _, branch := range clean {
		name, _, err := stack.BranchName(ctx, t.Driver(), to, "", func(ctx context.Context) (string, error) {
			return tasksource.TasksFor(t).Title(ctx, to)
		})
		if err != nil {
			return err
		}

		if name != branch {
			if out, err := gitx.Exec(ctx, t.Dir, "branch", "-m", branch, name); err != nil {
				return fmt.Errorf("renaming the branch %s to %s: %w: %s", branch, name, err, strings.TrimSpace(out))
			}
		}

		if err := branchmeta.Set(ctx, t.Dir, name, branchmeta.Task, to.ID); err != nil {
			return err
		}
	}

	recs, err := drivestore.List(t.Layout.StorageRoot.Path())
	if err != nil {
		return nil //nolint:nilerr // a record that does not read is left as it is, since no run depends on its id
	}

	for _, rec := range recs {
		if !rec.Holds(old) {
			continue
		}

		_, _ = drivestore.Update(t.Layout.StorageRoot.Path(), rec.Number, func(r *drivestore.Record) {
			for i := range r.Tasks {
				if strings.EqualFold(r.Tasks[i].ID, old) {
					r.Tasks[i].ID = to.ID
				}
			}
		})
	}

	return nil
}
