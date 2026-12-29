// Package bundle is the tasks one request delivers and who has to accept
// each of them. The list lives in the branch's record, which finish, the
// request's text and every task lookup read; the sign-offs are ledger rows.
package bundle

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/amberpixels/f10/cli/internal/branchmeta"
	"github.com/amberpixels/f10/cli/internal/ref"
	"github.com/amberpixels/f10/cli/internal/trace"
)

func same(a, b string) bool { return strings.EqualFold(a, b) }

func has(ids []string, id string) bool {
	return slices.ContainsFunc(ids, func(s string) bool { return same(s, id) })
}

// Join is ids with each of more added once, in order.
func Join(ids []string, more ...string) []string {
	for _, id := range more {
		if id != "" && !has(ids, id) {
			ids = append(ids, id)
		}
	}

	return ids
}

// Named is the tasks a request names, lead first: by its head branch, else
// its title, else its state block. A block naming the same lead adds its
// riders, since the branch and the title spell the lead alone.
func Named(prefix, head, title string, block *trace.State) []string {
	members := ref.Members(prefix, head)

	if members == nil {
		if id := ref.Match(prefix, head); id != "" {
			members = []string{id}
		} else if id := ref.Match(prefix, title); id != "" {
			members = []string{id}
		}
	}

	if block == nil || block.Task == "" {
		return members
	}

	if members == nil {
		return Join([]string{block.Task}, block.Riders...)
	}

	if same(members[0], block.Task) {
		return Join(members, block.Riders...)
	}

	return members
}

// Of is the bundle the record holds, lead first: the linked task, else the
// one its name spells, then the riders. It is nil for a branch naming no task.
func Of(prefix string, rec branchmeta.Record) []string {
	lead := rec.Task
	if lead == "" {
		if spelt := ref.Members(prefix, rec.Branch); spelt != nil {
			return Join(spelt, rec.Riders...)
		}

		lead = ref.Match(prefix, rec.Branch)
	}

	if lead == "" {
		return nil
	}

	return Join([]string{ref.TypedLead(lead)}, rec.Riders...)
}

// Members is branch's bundle as its record holds it, lead first.
func Members(ctx context.Context, dir, prefix, branch string) ([]string, error) {
	rec, err := branchmeta.Load(ctx, dir, branch)
	if err != nil {
		return nil, err
	}

	members := Of(prefix, rec)
	if members == nil {
		return nil, fmt.Errorf("branch %s names no task: a bundle needs a lead", branch)
	}

	return members, nil
}

// BranchOf is the branch whose bundle holds id, "" with none.
func BranchOf(ctx context.Context, dir, prefix, id string) (string, error) {
	records, err := branchmeta.LoadAll(ctx, dir)
	if err != nil {
		return "", err
	}

	found := ""

	for _, rec := range records {
		members := Of(prefix, rec)
		if !has(members, id) {
			continue
		}

		// a lead's own branch wins over one that lists it as a rider
		if found == "" || same(members[0], id) {
			found = rec.Branch
		}
	}

	return found, nil
}

// Add records id as a member of branch's bundle and returns the bundle. A
// member already listed is no change. A task another bundle lists is refused,
// because one task ships with one request.
func Add(ctx context.Context, dir, prefix, branch, id string) ([]string, error) {
	members, err := Members(ctx, dir, prefix, branch)
	if err != nil {
		return nil, err
	}

	if has(members, id) {
		return members, nil
	}

	records, err := branchmeta.LoadAll(ctx, dir)
	if err != nil {
		return nil, err
	}

	for _, rec := range records {
		if rec.Branch == branch || len(rec.Riders) == 0 {
			continue
		}

		if other := Of(prefix, rec); has(other, id) {
			return nil, fmt.Errorf("%s already ships with %s on branch %s: take it out of that bundle first",
				id, other[0], rec.Branch)
		}
	}

	members = append(members, id)

	return members, write(ctx, dir, branch, members)
}

// Remove takes id out of branch's bundle and returns the bundle. The lead
// names the bundle and stays, and so does a member whose own request merged
// into the branch (absorbed), since its code is in the branch whatever the
// list says.
func Remove(ctx context.Context, dir, prefix, branch, id string, absorbed []string) ([]string, error) {
	members, err := Members(ctx, dir, prefix, branch)
	if err != nil {
		return nil, err
	}

	switch {
	case same(members[0], id):
		return nil, fmt.Errorf("%s is the bundle's lead: the bundle is named after it", id)
	case !has(members, id):
		return nil, fmt.Errorf("%s is not in the bundle of %s (%s)", id, members[0], strings.Join(members, ", "))
	case has(absorbed, id):
		return nil, fmt.Errorf("%s stays in the bundle of %s: its own request merged into %s", id, members[0], branch)
	}

	members = slices.DeleteFunc(members, func(m string) bool { return same(m, id) })

	return members, write(ctx, dir, branch, members)
}

// write keeps the lead linked, so a branch whose name spells no id still
// answers for its bundle.
func write(ctx context.Context, dir, branch string, members []string) error {
	if err := branchmeta.Set(ctx, dir, branch, branchmeta.Task, members[0]); err != nil {
		return fmt.Errorf("recording the bundle of %s: %w", members[0], err)
	}

	if len(members) == 1 {
		if err := branchmeta.UnsetIfSet(ctx, dir, branch, branchmeta.Riders); err != nil {
			return fmt.Errorf("recording the bundle of %s: %w", members[0], err)
		}

		return nil
	}

	if err := branchmeta.Set(ctx, dir, branch, branchmeta.Riders, strings.Join(members[1:], " ")); err != nil {
		return fmt.Errorf("recording the bundle of %s: %w", members[0], err)
	}

	return nil
}
