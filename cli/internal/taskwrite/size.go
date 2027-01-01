package taskwrite

import (
	"cmp"
	"context"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/amberpixels/f10/cli/internal/hostops"
	"github.com/amberpixels/f10/cli/internal/ledger"
	"github.com/amberpixels/f10/cli/internal/ref"
	"github.com/amberpixels/f10/cli/internal/target"
	"github.com/amberpixels/f10/cli/internal/taskid"
	"github.com/amberpixels/f10/cli/internal/tasksize"
	"github.com/amberpixels/f10/cli/internal/tasksource"
	"github.com/amberpixels/f10/cli/internal/trackerdriver"
	"github.com/amberpixels/f10/cli/internal/ui"
)

// A Sizing is a size to give a task: who says so, and why in a clause.
type Sizing struct {
	Size, By, Why string
}

// NewSizing checks the words a caller typed. No size is no sizing, and no
// author is a person.
func NewSizing(size, by, why string) (Sizing, error) {
	by, why = strings.ToLower(strings.TrimSpace(by)), strings.Join(strings.Fields(why), " ")

	if strings.TrimSpace(size) == "" {
		if by != "" || why != "" {
			return Sizing{}, fmt.Errorf("a size's author or reason needs the size, one of %s",
				strings.Join(trackerdriver.Sizes, ", "))
		}

		return Sizing{}, nil
	}

	word := trackerdriver.SizeWord(size)
	if word == "" {
		return Sizing{}, fmt.Errorf("size %q is not one of %s", size, strings.Join(trackerdriver.Sizes, ", "))
	}

	if by != "" && !tasksize.Skill(by) {
		return Sizing{}, fmt.Errorf("a size is set by one of %s, or by a person when none is named; %q is not one",
			strings.Join(tasksize.Skills, ", "), by)
	}

	return Sizing{Size: word, By: cmp.Or(by, tasksize.ByPerson), Why: why}, nil
}

// SetSize gives r its size: on the tracker where it can hold one, and in the
// ledger always, with who said so. A skill never changes a size somebody else
// set, which is said and is no failure. Neither is a tracker that drops it,
// because the task is as it was and the ledger still holds the size.
func SetSize(ctx context.Context, warn io.Writer, t *target.Target, r ref.Ref, s Sizing) error {
	if s.Size == "" {
		return nil
	}

	row := tasksize.Read(ctx, t.RefProject(ctx), r.ID)[tasksize.Key(r.ID)]

	_, refused := RefusedUpFront(t)

	var held string

	if !refused || r.Transient() {
		info, err := tasksource.TasksFor(t).Info(ctx, r)
		if err != nil && tasksize.Skill(s.By) {
			sayOf(warn, r, "the size was not set to "+s.Size+", because the task could not be read: "+err.Error())

			return nil
		}

		held = info.Size
		if err != nil {
			held = row.Held
		}
	}

	was := tasksize.Settle(held, time.Now(), row)

	if by := tasksize.Standing(held, row); by != "" && tasksize.Skill(s.By) {
		if was != s.Size {
			who := "a person set it"
			if by == tasksize.ByTracker {
				who = "it was set on the tracker"
			}

			sayOf(warn, r, "the size stays "+was+", because "+who)
		}

		return nil
	}

	if held != s.Size {
		if err := tasksource.SetSize(ctx, t, r, s.Size); err != nil {
			sayOf(warn, r, "the tracker did not keep the size "+s.Size+", so only this machine knows it: "+err.Error())
		} else {
			held = s.Size
		}
	}

	// the same words again record nothing, unless a person makes them theirs
	if row.Size == s.Size && row.Held == held && (row.By == s.By || tasksize.Skill(s.By)) {
		return nil
	}

	return recordSize(ctx, t, tasksize.Row{Task: r.ID, Size: s.Size, Was: was, By: s.By, Why: s.Why, Held: held})
}

func recordSize(ctx context.Context, t *target.Target, row tasksize.Row) error {
	e, err := tasksize.Event(row)
	if err != nil {
		return err
	}

	p := ledger.Where(ctx, t.Dir)
	e.Project, e.ProjectLocal, e.Checkout = p.Project, p.ProjectLocal, p.Checkout

	ledger.Record(ctx, e)

	return nil
}

// carrySize gives a promoted task the size its transient had, and who set it.
// A task that has one already keeps it, so a second run changes nothing.
func carrySize(ctx context.Context, warn io.Writer, t *target.Target, from, to ref.Ref) {
	rows := tasksize.Read(ctx, t.RefProject(ctx), from.ID, to.ID)

	row := rows[tasksize.Key(from.ID)]
	if !row.Known() || rows[tasksize.Key(to.ID)].Known() {
		return
	}

	if err := SetSize(ctx, warn, t, to, Sizing{Size: row.Size, By: row.By, Why: row.Why}); err != nil {
		sayOf(warn, to, "the size "+row.Size+" was not carried over: "+err.Error())
	}
}

// sized is doc with the size this machine knows, where it differs from the
// one the tracker's text states.
func sized(ctx context.Context, t *target.Target, r ref.Ref, doc string) string {
	driver := driverDoc(t, r)
	row := tasksize.Read(ctx, t.RefProject(ctx), r.ID)[tasksize.Key(r.ID)]

	return hostops.WithSize(doc, tasksize.Settle(hostops.ReadHeader(doc, driver).Size, time.Now(), row), driver)
}

// driverDoc reports a task whose text a tracker driver writes.
func driverDoc(t *target.Target, r ref.Ref) bool {
	return !t.Files() && !taskid.IsTransient(r.ID) && t.Driver() != nil
}

// sayOf is one line on stderr about r's size.
func sayOf(warn io.Writer, r ref.Ref, text string) {
	ui.Warnf(warn, "%s: %s", r.ID, strings.Join(strings.Fields(text), " "))
}
