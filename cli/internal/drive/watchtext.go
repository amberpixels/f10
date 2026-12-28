package drive

import (
	"context"
	"fmt"
	"slices"

	"github.com/amberpixels/f10/cli/internal/asks"
	"github.com/amberpixels/f10/cli/internal/forge"
	"github.com/amberpixels/f10/cli/internal/nextaction"
	"github.com/amberpixels/f10/cli/internal/prtext"
	"github.com/amberpixels/f10/cli/internal/stack"
	"github.com/amberpixels/f10/cli/internal/state"
	"github.com/amberpixels/f10/cli/internal/trace"
)

// watchStale is an open request whose head holds commits newer than its
// title and body, told once per head.
const watchStale = "stale"

// watchText is the count the watcher last made for a head, kept on the
// stored report so a quiet request costs no fetch and no git call.
type watchText struct {
	SHA       string `yaml:"sha"`       // the request's head
	Described string `yaml:"described"` // the head its text was written for
	Newer     int    `yaml:"newer"`
	First     string `yaml:"first,omitempty"` // the oldest newer commit's subject
}

// textStep tells a description the head moved past. It says nothing while
// the task's run is under way: a flow pushes between its pr entries, and its
// last one refreshes the text.
func (in WatchInput) textStep(
	ctx context.Context,
	task WatchedTask,
	store map[string]watchReport,
	fetch *stack.FetchOnce,
) *watchReport {
	pr := task.Pr
	if task.Owner != "" || task.Off || task.HostErr != nil || pr == nil || pr.Status != forge.Open ||
		pr.HeadSHA == "" || runUnderWay(task.Run) {
		return nil
	}

	block, ok := trace.ParseState(pr.Body)
	if !ok || block.Head == "" || block.Head == pr.HeadSHA {
		return nil
	}

	held := store[task.key()]

	rec := held.Behind
	if rec == nil || rec.SHA != pr.HeadSHA || rec.Described != block.Head {
		newer, _, err := prtext.NewerThan(ctx, in.Main, pr.Base, pr.HeadSHA, block.Head, cmpFetch(task.fetch, fetch))
		if err != nil {
			in.warnf("%s: counting the commits past the description of %s: %v", task.ID, pr.URL, err)

			return nil
		}

		rec = &watchText{SHA: pr.HeadSHA, Described: block.Head, Newer: len(newer)}
		if len(newer) > 0 {
			rec.First = newer[0].Subject
		}

		held.Behind = rec
		store[task.key()] = held
	}

	if rec.Newer == 0 {
		return nil
	}

	text := fmt.Sprintf("%s has %s newer than its description", pr.URL, commits(rec.Newer))
	if rec.First != "" {
		text += " (" + rec.First + ")"
	}

	if block.Edited(pr.Title, pr.Body) {
		text += ", and its text was edited by hand"
	}

	return &watchReport{
		Kind: watchStale,
		Text: text,
		Next: "refresh its title and body: have the agent in " + task.Path + " follow " +
			nextaction.PRStep.For(task.Edition(), task.ID),
		Key: watchStale + " " + pr.HeadSHA,
	}
}

func commits(n int) string {
	if n == 1 {
		return "1 commit"
	}

	return fmt.Sprintf("%d commits", n)
}

// cmpFetch is the pass's one fetch: the catchup's when it already ran.
func cmpFetch(a, b *stack.FetchOnce) *stack.FetchOnce {
	if a != nil {
		return a
	}

	return b
}

// runUnderWay is a plan or ship phase still running.
func runUnderWay(run *state.Run) bool {
	return run != nil && (run.Status("ship") == "running" || run.Status("plan") == "running")
}

// writeBehind leaves the status line the tasks told stale this pass, per
// edition, since the renderer reads its own edition's state dir. An empty
// list removes the file, so a project with nothing stale shows nothing.
func (in WatchInput) writeBehind(tasks []WatchedTask, stale map[string]bool) {
	hash := asks.ProjectHash(in.Root)

	for _, d := range in.stateDirs() {
		if d.Dir == "" {
			continue
		}

		var ids []string

		for _, t := range tasks {
			if stale[t.key()] && t.Edition() == d.Edition && !slices.Contains(ids, t.ID) {
				ids = append(ids, t.ID)
			}
		}

		slices.Sort(ids)

		if err := state.WriteBehind(d.Dir, hash, ids); err != nil {
			in.warnf("writing the status line's list of stale descriptions: %v", err)
		}
	}
}
