package settings

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"go.yaml.in/yaml/v3"

	"github.com/amberpixels/f10/cli/internal/branchmeta"
	"github.com/amberpixels/f10/cli/internal/drivestore"
	"github.com/amberpixels/f10/cli/internal/edition"
	"github.com/amberpixels/f10/cli/internal/facts"
	"github.com/amberpixels/f10/cli/internal/runplan"
	"github.com/amberpixels/f10/cli/internal/yamledit"
)

const keyFlows = "flows"

// A flowUser is an unfinished task whose branch records a flow.
type flowUser struct{ branch, task string }

// usersOf are the branches that record the flow. Names are compared without
// case, as a run looks a flow up.
func usersOf(ctx context.Context, main, name string) ([]flowUser, error) {
	records, err := branchmeta.LoadAll(ctx, main)
	if err != nil {
		return nil, fmt.Errorf("reading which tasks run the %s flow: %w", name, err)
	}

	var out []flowUser

	for _, r := range records {
		if strings.EqualFold(r.Flow, name) {
			out = append(out, flowUser{branch: r.Branch, task: r.Task})
		}
	}

	return out, nil
}

// heldByBatch refuses to take the flow's name away while a batch still sends
// it. One that runs keeps in memory what each of its tasks' branches
// recorded, so correcting the record would not reach it.
func heldByBatch(root, name string, users []flowUser) error {
	for _, b := range drivestore.Active(root) {
		id := b.Name(root)
		if id == "" {
			continue // a newer batch holds all it had, so nothing resumes it
		}

		stop := fmt.Sprintf("wait for it to end, or stop it with `%s stop %s`", edition.CLI(), id)

		if strings.EqualFold(b.Flow, name) {
			return fmt.Errorf("batch %d runs the %s flow: %s", b.Number, name, stop)
		}

		if !b.Running {
			continue
		}

		for _, u := range users {
			at := drivestore.HolderOf(b.Tasks, u.task)
			if u.task != "" && at >= 0 && b.Tasks[at].Phase != drivestore.PhaseEnded {
				return fmt.Errorf("batch %d runs %s through the %s flow: %s", b.Number, u.task, name, stop)
			}
		}
	}

	return nil
}

// goneFlows are the flows the change leaves the project without.
func goneFlows(before, after *facts.Effective, renamed string) []string {
	var out []string

	for _, name := range before.FlowNames() {
		if _, ok := after.Flows[name]; !ok && name != renamed {
			out = append(out, name)
		}
	}

	return out
}

// leaveFlows checks that the flows the change takes away can go, and is what
// to say before they do.
func (w *writer) leaveFlows(before, after checked) ([]string, error) {
	if before.project == nil || after.project == nil {
		return nil, nil
	}

	var (
		words []string
		old   = w.oldFlow()
		root  = w.main.Layout.StorageRoot.Path()
		main  = w.main.Layout.MainRoot
	)

	if main == "" {
		main = w.main.Layout.CheckoutRoot
	}

	gone := goneFlows(before.project, after.project, old)
	if old != "" {
		gone = append(gone, old)
	}

	for _, name := range gone {
		users, err := usersOf(w.ctx, main, name)
		if err != nil {
			return nil, err
		}

		if err := heldByBatch(root, name, users); err != nil {
			return nil, err
		}

		if name == old {
			w.users = users

			continue
		}

		if name == runplan.LocalFlow {
			words = append(words, edition.CLI()+" start --local takes this flow, and stops working.")
		}

		if len(users) > 0 {
			words = append(words, fmt.Sprintf(
				"%s began with the %s flow. When it goes on, it takes the flow of its run, else the one its area picks or the default.",
				namesOf(users),
				name,
			))
		}
	}

	return words, nil
}

func namesOf(users []flowUser) string {
	names := make([]string, len(users))
	for i, u := range users {
		if names[i] = u.task; u.task == "" {
			names[i] = u.branch
		}
	}

	slices.Sort(names)

	return strings.Join(slices.Compact(names), ", ")
}

// oldFlow is the flow the change renames, "" for a change that renames none.
func (w *writer) oldFlow() string {
	if w.change.Rename == "" {
		return ""
	}

	return w.place.Path[1]
}

// renamable is why the setting cannot be given the new name.
func (w *writer) renamable() error {
	to := w.change.Rename
	if to == "" {
		return nil
	}

	p := w.place

	switch {
	case p.File != "" || len(p.Path) != 2 || p.Path[0] != keyFlows:
		return fmt.Errorf("%s keeps its name: only a flow takes another one", p.Named)
	case w.change.Unset:
		return errors.New("a flow is renamed or taken out, not both")
	case p.Path[1] == facts.FlowDefault:
		return errors.New("the default flow keeps its name, because a task that names no flow takes it")
	case p.Path[1] == runplan.LocalFlow:
		return fmt.Errorf(
			"the local flow keeps its name, because `%s start --local` takes it by that name", edition.CLI())
	}

	if _, err := facts.Find(keyFlows+"."+to, false); err != nil {
		return wrongName(p.Named, cmp.Or(errors.Unwrap(err), err), err)
	}

	return nil
}

// wrongName is a mistake in the name that the setting has or is to get.
func wrongName(setting string, mistake, err error) error {
	if _, ok := errors.AsType[facts.MistakesError](mistake); !ok {
		mistake = facts.MistakesError{{Step: -1, Field: "name", Text: mistake.Error()}}
	}

	return wrongValue(setting, mistake, err)
}

// rename gives the flow its new name in the block, and with it the areas and
// the list that name it.
func (w *writer) rename(block []byte) ([]byte, error) {
	old, to := w.oldFlow(), w.change.Rename

	block, err := yamledit.Rename(block, []string{keyFlows, old}, to)
	if errors.Is(err, yamledit.ErrLayout) {
		return nil, err
	} else if err != nil {
		return nil, wrongName(w.place.Named, err, err)
	}

	root, err := yamledit.Parse(block)
	if err != nil {
		return nil, err
	}

	word := func(text string) *yaml.Node { return &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: text} }

	areas := yamledit.Lookup(root, []string{"flow_by_area"})
	for _, area := range keysOf(areas) {
		path := []string{"flow_by_area", area}
		if n := yamledit.Lookup(root, path); n != nil && n.Value == old {
			if block, err = yamledit.Set(block, path, word(to)); err != nil {
				return nil, err
			}
		}
	}

	path := []string{"untracked"}

	list := yamledit.Lookup(root, path)
	if list == nil {
		return block, nil
	}

	named := func(n *yaml.Node) *yaml.Node {
		if strings.EqualFold(strings.TrimSpace(n.Value), old) {
			return word(to)
		}

		return n
	}

	now := named(list)
	if list.Kind == yaml.SequenceNode {
		now = &yaml.Node{Kind: yaml.SequenceNode, Tag: "!!seq"}
		for _, n := range list.Content {
			now.Content = append(now.Content, named(n))
		}
	}

	return yamledit.Set(block, path, now)
}

// carry gives each branch that records the renamed flow its new name. The
// file is right by now, so one that fails is said and stops nothing.
func (w *writer) carry() []string {
	var notes []string

	main := w.main.Layout.MainRoot
	if main == "" {
		main = w.main.Layout.CheckoutRoot
	}

	for _, u := range w.users {
		// it may have moved to another flow since it was read
		now, err := branchmeta.Get(w.ctx, main, u.branch, branchmeta.Flow)
		if err == nil && strings.EqualFold(now, w.oldFlow()) {
			err = branchmeta.Set(w.ctx, main, u.branch, branchmeta.Flow, w.change.Rename)
		}

		if err != nil {
			notes = append(notes, fmt.Sprintf("the branch %s still names the %s flow: %v", u.branch, w.oldFlow(), err))
		}
	}

	return notes
}
