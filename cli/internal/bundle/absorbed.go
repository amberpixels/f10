package bundle

import (
	"context"

	"github.com/amberpixels/f10/cli/internal/forge"
	"github.com/amberpixels/f10/cli/internal/trace"
)

// Bases is what is known of the branches a request can merge into, by
// name. Open are the heads of open requests, Live the task branches that
// exist with no request yet, and Landed the heads of merged requests that
// are not themselves absorbed.
type Bases struct {
	Default            string
	Open, Live, Landed map[string]bool
}

// Absorbed reports a request merged into a base that is not the default
// branch and has not landed: its work ships with that base's request. The
// board, finish and the janitor all ask here, so they agree on when a merged
// request is done. With no default branch known nothing is absorbed, and a
// base that is no task's branch, such as a release branch, absorbs nothing.
func (b Bases) Absorbed(p forge.PR) bool {
	if p.Status != forge.Merged || b.Default == "" || p.Base == "" || p.Base == b.Default {
		return false
	}

	return b.Open[p.Base] || b.Live[p.Base] && !b.Landed[p.Base]
}

// Into is the requests merged into branch, and into the branches merged
// into it, each once: what the bundle on branch absorbed. merged is every
// request merged into a base that is not the default branch.
func Into(branch string, merged []forge.PR) []forge.PR {
	var out []forge.PR

	seen := map[string]bool{branch: true}

	for queue := []string{branch}; len(queue) > 0; queue = queue[1:] {
		for _, p := range merged {
			if p.Base != queue[0] || p.Status != forge.Merged {
				continue
			}

			out = append(out, p)

			if p.Head != "" && !seen[p.Head] {
				seen[p.Head] = true
				queue = append(queue, p.Head)
			}
		}
	}

	return out
}

// TasksOf is the tasks the requests name, each once, in the requests' order.
func TasksOf(prefix string, prs []forge.PR) []string {
	var out []string

	for _, p := range prs {
		var block *trace.State
		if s, ok := trace.ParseState(p.Body); ok {
			block = &s
		}

		out = Join(out, Named(prefix, p.Head, p.Title, block)...)
	}

	return out
}

// A Host is what Sync reads: the requests merged into other branches.
type Host interface {
	MergedInto(ctx context.Context, def string, heads []string) ([]forge.PR, bool, error)
}

// Absorbed is the tasks of the requests merged into branch, read from the
// host, with the requests themselves.
func Absorbed(ctx context.Context, h Host, prefix, def, branch string) ([]string, []forge.PR, error) {
	if def == "" || branch == "" || branch == def {
		return nil, nil, nil
	}

	// nested merges name heads this call cannot know yet, so each round
	// asks for the heads the last one found
	var all []forge.PR

	heads, asked := []string{branch}, map[string]bool{}

	for len(heads) > 0 {
		for _, h := range heads {
			asked[h] = true
		}

		found, _, err := h.MergedInto(ctx, def, heads)
		if err != nil {
			return nil, nil, err
		}

		heads = nil

		for _, p := range found {
			all = append(all, p)

			if p.Head != "" && !asked[p.Head] {
				asked[p.Head] = true
				heads = append(heads, p.Head)
			}
		}
	}

	into := Into(branch, all)

	return TasksOf(prefix, into), into, nil
}

// Sync adds the tasks of the requests merged into branch to its record,
// and returns the bundle and the tasks it added.
func Sync(ctx context.Context, h Host, dir, prefix, def, branch string) ([]string, []string, error) {
	members, err := Members(ctx, dir, prefix, branch)
	if err != nil {
		return nil, nil, err
	}

	tasks, _, err := Absorbed(ctx, h, prefix, def, branch)
	if err != nil {
		return members, nil, err
	}

	var added []string

	for _, id := range tasks {
		if !has(members, id) {
			members = append(members, id)
			added = append(added, id)
		}
	}

	if len(added) == 0 {
		return members, nil, nil
	}

	return members, added, write(ctx, dir, branch, members)
}
