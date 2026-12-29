package finish

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/amberpixels/f10/cli/internal/branchmeta"
	"github.com/amberpixels/f10/cli/internal/bundle"
	"github.com/amberpixels/f10/cli/internal/forge"
	"github.com/amberpixels/f10/cli/internal/gitx"
	"github.com/amberpixels/f10/cli/internal/hostops"
	"github.com/amberpixels/f10/cli/internal/ledger"
	"github.com/amberpixels/f10/cli/internal/ref"
	"github.com/amberpixels/f10/cli/internal/stack"
)

// A bundle at finish. Its members are read again from the host before the
// riders question, so a task whose request merged into the branch closes
// with it. A sign-off somebody still owes refuses the merge. A task whose own
// request merged into a branch that has not landed is not finished: it joins
// that branch's bundle, and the bundle's merge finishes it.

// An OwedSignOff is one task somebody still has to accept.
type OwedSignOff struct {
	Task, Who string
}

// A SignOffError is a refusal: a task this finish would land still waits
// for a person's acceptance. Nothing changed. The sign-off, or
// --ignore-signoffs, answers it; a drive holds the task until then.
type SignOffError struct {
	Task string
	Owed []OwedSignOff
}

func (e SignOffError) Error() string {
	names := make([]string, 0, len(e.Owed))
	for _, o := range e.Owed {
		names = append(names, o.Task+" ("+o.Who+")")
	}

	what := "a sign-off"
	if len(e.Owed) > 1 {
		what = fmt.Sprintf("%d sign-offs", len(e.Owed))
	}

	return fmt.Sprintf("%s waits for %s: %s; record each once it is given, or pass --ignore-signoffs to merge without",
		e.Task, what, strings.Join(names, ", "))
}

// Note is the refusal as a run's state note words it.
func (e SignOffError) Note() string {
	names := make([]string, 0, len(e.Owed))
	for _, o := range e.Owed {
		names = append(names, o.Task+" ("+o.Who+")")
	}

	return "waiting for a sign-off: " + strings.Join(names, ", ")
}

// owedSignOffs reads the sign-offs still owed among ids, in their order,
// from the ledger of dir's project; a test swaps it. A failed read owes
// nothing, since a ledger that cannot be read must not hold a merge.
var owedSignOffs = func(ctx context.Context, dir string, ids []string) []OwedSignOff {
	events, err := ledger.ReadEvents(ctx, ledger.Path(ctx), ledger.Filter{Kind: ledger.TaskSignoff, Tasks: ids})
	if err != nil || len(events) == 0 {
		return nil
	}

	// the project is read only once a row names one of the tasks, so a
	// finish with no sign-off on record asks git nothing more
	project := ledger.Where(ctx, dir).Project
	events = slices.DeleteFunc(events, func(e ledger.Event) bool { return e.Project != project })

	all := bundle.SignOffs(events)

	var out []OwedSignOff

	for _, id := range ids {
		if s, ok := all[bundle.Key(id)]; ok && s.Owed() {
			out = append(out, OwedSignOff{Task: id, Who: s.Who})
		}
	}

	return out
}

// SignOffsOwed is the sign-offs still owed among ids, for a drive that
// holds a finish until they are given.
func SignOffsOwed(ctx context.Context, dir string, ids []string) []OwedSignOff {
	return owedSignOffs(ctx, dir, ids)
}

// prefixOf is the task id prefix the host renders titles with, else the
// lead's own.
func prefixOf(in FinishInput) string {
	id := in.Task.ID
	if i := strings.LastIndexByte(id, '-'); i > 0 {
		id = id[:i]
	}

	return cmp.Or(in.Host.Prefix, id)
}

// syncBundle reads the tasks of the requests merged into the branch, and
// returns the task with every member, each absorbed member's own request and
// the members the record lacks. It writes nothing, since it runs before the
// refusals: recordMembers does, once the finish goes on. A host that does
// not answer leaves the bundle as recorded, with a note: the merge is not
// held for a list it can do without.
func syncBundle(
	ctx context.Context,
	in FinishInput,
	def, name string,
) (ref.Ref, map[string]forge.PR, []string, string) {
	task := in.Task
	prefix := prefixOf(in)

	_, prs, err := bundle.Absorbed(ctx, in.Host.Host, prefix, def, name)
	if err != nil {
		return task, nil, nil, "the requests merged into " + name + " were not read: " + err.Error()
	}

	own := map[string]forge.PR{}

	for _, p := range prs {
		for _, id := range bundle.TasksOf(prefix, []forge.PR{p}) {
			if _, seen := own[id]; !seen {
				own[id] = p
			}
		}
	}

	members := task.Members()

	var added []string

	for _, id := range bundle.TasksOf(prefix, prs) {
		if !slices.ContainsFunc(members, func(m string) bool { return strings.EqualFold(m, id) }) {
			members = append(members, id)
			added = append(added, id)
		}
	}

	if len(added) == 0 {
		return task, own, nil, ""
	}

	task.Bundle = members

	return task, own, added, "ships with " + strings.Join(added, ", ") + ", merged into " + name
}

// recordMembers writes the members a sync found into the branch's record,
// so the state block finish rewrites and a rerun both name them. A failed
// write is a note: the merge closes them all the same.
func recordMembers(ctx context.Context, in FinishInput, d finishDecision) string {
	for _, id := range d.added {
		if _, err := bundle.Add(ctx, in.Main, prefixOf(in), d.name, id); err != nil {
			return "recording " + id + " in the bundle: " + err.Error()
		}
	}

	return ""
}

// absorbedInto is the branch that ships p's work: the one p merged into,
// when it is not the default branch and has not landed, followed through a
// branch that itself merged into another. It is "" for a request that landed.
func absorbedInto(ctx context.Context, h hostops.Host, main, prefix, def string, p forge.PR) (string, error) {
	base := p.Base

	for range 5 {
		if p.Status != forge.Merged || base == "" || base == def {
			return "", nil
		}

		prs, err := h.PullsByHead(ctx, base)
		if err != nil {
			return "", err
		}

		// only a task's branch ships what merged into it: a release branch,
		// with a request of its own or not, absorbs nothing
		owned := bundle.Owns(prefix, base) || branchmeta.Out(ctx, main, base, branchmeta.Task) != ""

		bases := bundle.Bases{Default: def, Open: map[string]bool{}, Live: map[string]bool{}, Landed: map[string]bool{}}
		next := ""

		for _, b := range prs {
			switch {
			case b.Status == forge.Open:
				bases.Open[base] = owned || len(bundle.Delivers(prefix, b)) > 0
			case b.Status == forge.Merged && (b.Base == "" || b.Base == def):
				bases.Landed[base] = true
			case b.Status == forge.Merged && next == "":
				next = b.Base
			}
		}

		if len(prs) == 0 && owned {
			onOrigin, _ := gitx.RemoteBranchExists(ctx, main, base)
			bases.Live[base] = onOrigin || stack.RefSHA(ctx, main, "refs/heads/"+base) != ""
		}

		switch {
		case bases.Absorbed(forge.PR{Status: forge.Merged, Base: base}):
			return base, nil
		case bases.Landed[base] || next == "":
			return "", nil
		}

		// the base merged into another branch, which ships it now
		base = next
	}

	return "", nil
}

// joinBase records the task's members in the bundle of the branch that
// absorbed it, where that branch is on this machine, and names the bundle.
func joinBase(ctx context.Context, main, prefix, base string, ids []string) string {
	if stack.RefSHA(ctx, main, "refs/heads/"+base) == "" {
		return base
	}

	owner := base

	for _, id := range ids {
		members, err := bundle.Add(ctx, main, prefix, base, id)
		if err != nil {
			return base
		}

		owner = members[0]
	}

	return owner
}

// closedByMerge is the tasks a merged request of a bundle closes: the lead,
// each rider its body closes, and each member merged into the branch whose
// own request closes it where the body names it in no line. A body with no
// closing line at all, as on a tracker that is not the host, closes the lead.
func closedByMerge(members []string, body string, own map[string]forge.PR) []string {
	refs := ref.Ref{ID: members[0], Bundle: members}.MemberRefs()
	out := []string{members[0]}

	for _, m := range refs[1:] {
		named := forge.Closes(body, m.Number) || forge.CloseAgain(body, m.Number) != body
		p, absorbed := own[m.ID]

		if forge.Closes(body, m.Number) || absorbed && !named && forge.Closes(p.Body, m.Number) {
			out = append(out, m.ID)
		}
	}

	return out
}

// absorbedNote says why a finish that only cleaned up left the task open.
func absorbedNote(in FinishInput, d finishDecision) string {
	return fmt.Sprintf(
		"%s merged into %s, which has not landed: %s stays open and ships with %s, whose merge finishes it",
		d.pull.URL,
		d.absorbed,
		strings.Join(in.Task.Members(), ", "),
		d.shipsWith,
	)
}

// absentLines is the closing line of each member the merge closes that the
// body names in no line, so a task absorbed after the description was last
// written still closes with the bundle.
func absentLines(body string, closing []ref.Ref) string {
	var lines []string

	for _, m := range closing {
		if forge.Closes(body, m.Number) || forge.CloseAgain(body, m.Number) != body {
			continue
		}

		lines = append(lines, forge.ClosingLine(m.Number))
	}

	if len(lines) == 0 {
		return body
	}

	return strings.TrimRight(body, "\n") + "\n\n" + strings.Join(lines, "\n") + "\n"
}
