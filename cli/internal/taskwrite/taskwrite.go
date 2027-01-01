// Package taskwrite creates and reads tracker tasks for a project: what f10
// task create and task read do, for the command and the daemon alike.
package taskwrite

import (
	"context"
	"errors"
	"fmt"
	"io"
	"regexp"
	"slices"
	"strings"

	"github.com/amberpixels/f10/cli/internal/facts"
	"github.com/amberpixels/f10/cli/internal/forge"
	"github.com/amberpixels/f10/cli/internal/hostops"
	"github.com/amberpixels/f10/cli/internal/ledger"
	"github.com/amberpixels/f10/cli/internal/ref"
	"github.com/amberpixels/f10/cli/internal/reflink"
	"github.com/amberpixels/f10/cli/internal/stack"
	"github.com/amberpixels/f10/cli/internal/statusview"
	"github.com/amberpixels/f10/cli/internal/target"
	"github.com/amberpixels/f10/cli/internal/tasksource"
	"github.com/amberpixels/f10/cli/internal/tasktitle"
	"github.com/amberpixels/f10/cli/internal/trackerdriver"
	"github.com/amberpixels/f10/cli/internal/ui"
)

// A New is a task to create: its markdown, `# <title>` first, the
// properties to set, and the parent it is a subtask of.
type New struct {
	Doc    string
	Props  hostops.Props
	Parent string
	// After is the task --after names, carried by the body's After: line.
	After string
	// KindFallback are the built-in kind labels among Props.Labels, which the
	// project never chose, so a tracker that refuses one creates without it.
	KindFallback []string
	// Unassigned leaves out tracker.create's assignee.
	Unassigned bool
	// Size is written once the task exists, zero for none.
	Size Sizing
}

// ApplyKind adds the labels a task of kind gets, so no caller repeats the
// project's labelling rules. With created it adds tracker.create's status
// and labels too. An explicit status wins, and no label is doubled.
// An empty kind adds no kind labels. A kind tracker.kinds does not declare
// keeps its word in p.Kind and its added labels in p.KindLabels.
// It returns the built-in kind labels it added, the ones tracker.kinds did
// not declare.
func ApplyKind(e *facts.Effective, p *hostops.Props, kind string, created bool) ([]string, error) {
	if e == nil {
		e = &facts.Effective{}
	}

	var add, fallback []string

	if strings.TrimSpace(kind) != "" {
		labels, declared, err := e.KindLabels(kind)
		if err != nil {
			return nil, err
		}

		add = append(add, labels...)
		if !declared {
			fallback = labels
			p.Kind = strings.ToLower(strings.TrimSpace(kind))
		}
	}

	if created {
		add = append(add, e.CreateLabels...)

		// tracker.status: off hands every status write to the project
		if p.Status == "" && !e.TrackerStatusOff {
			p.Status = e.CreateStatus
		}
	}

	var added []string

	for _, l := range add {
		if !slices.ContainsFunc(p.Labels, func(x string) bool { return strings.EqualFold(x, l) }) {
			p.Labels = append(p.Labels, l)
			added = append(added, l)
		}
	}

	// a label the caller passed itself is theirs, never a fallback to drop
	fallback = slices.DeleteFunc(slices.Clone(fallback), func(l string) bool { return !slices.Contains(added, l) })
	if p.Kind != "" {
		p.KindLabels = fallback
	}

	return fallback, nil
}

// RefusedUpFront is the source that creates nothing in t's project, which
// answers before anything is read, so capture falls back.
func RefusedUpFront(t *target.Target) (tasksource.RefusedSource, bool) {
	s, ok := tasksource.TrackerFor(t).(tasksource.RefusedSource)

	return s, ok
}

// Create sends the task to the driver's create, else makes it an issue on
// the host, and returns it with the title, url and api url f10 records. It
// is retried only when a refused built-in kind label wrote nothing.
func Create(ctx context.Context, warn io.Writer, t *target.Target, n New) (ref.Ref, ledger.TaskRef, error) {
	if rs, ok := RefusedUpFront(t); ok {
		return ref.Ref{}, ledger.TaskRef{}, rs.RefuseCreate()
	}

	// the contract puts the title on the first line, so leading blanks go
	doc := strings.TrimLeft(n.Doc, " \t\r\n")
	if hostops.TaskTitle(doc) == "" {
		return ref.Ref{}, ledger.TaskRef{},
			errors.New("task create reads the task as markdown, `# <title>` on its first line")
	}

	// before the guard, so a transient base is refused as one typed in the body is
	doc, err := withAfter(ctx, t, doc, n.After)
	if err != nil {
		return ref.Ref{}, ledger.TaskRef{}, err
	}

	if err := RefuseTransient(t, "the task's text", doc); err != nil {
		return ref.Ref{}, ledger.TaskRef{}, err
	}

	doc = LinkBodyAfter(ctx, t, doc, warn)

	// the title line renders nothing, so only the body below it is linked
	if title, body, ok := strings.Cut(doc, "\n"); ok {
		doc = title + "\n" + LinkMentions(ctx, t, body, warn)
	}

	nt := tasksource.NewTask{Doc: doc, Props: n.Props}

	for _, link := range []struct {
		flag, id string
		to       *ref.Ref
	}{
		{"--parent", n.Parent, &nt.Parent},
		{"--after", hostops.AfterIn(doc), &nt.After},
	} {
		if strings.TrimSpace(link.id) == "" {
			continue
		}

		r, err := t.Reference(ctx, link.id)
		if err != nil {
			return ref.Ref{}, ledger.TaskRef{}, fmt.Errorf("%s %s: %w", link.flag, link.id, err)
		}

		*link.to = r
	}

	r, url, err := tasksource.TasksFor(t).Create(ctx, warn, nt)
	if refused := refusedFallback(err, n.KindFallback); refused != "" {
		nt.Props.Labels = slices.DeleteFunc(slices.Clone(nt.Props.Labels), func(l string) bool {
			return slices.Contains(n.KindFallback, l)
		})
		// the warning below says the task has no kind, so none is carried
		nt.Props.Kind, nt.Props.KindLabels = "", nil

		// the refusal wrote nothing, so a second create cannot make the task twice
		if r, url, err = tasksource.TasksFor(t).Create(ctx, warn, nt); err == nil {
			ui.Warnf(warn, "the tracker has no %q label, so %s has no kind: "+
				"map the kind under tracker.kinds in project.md", refused, r.ID)
		}
	}

	if err != nil {
		return ref.Ref{}, ledger.TaskRef{}, err
	}

	// the number exists only now, so the template goes on in a second write
	hostops.RetitleAfter(ctx, warn, t, r, "created")

	// the url too, so naming the new task costs no tracker call
	k := ledger.TaskRef{ID: r.ID, Title: DocTitle(r.ID, doc), URL: url, APIURL: tasksource.APIURL(ctx, t, r)}
	stack.RememberRefsFor(ctx, t, k)

	if n.Props.Assignee == "" && !n.Unassigned {
		assignDefault(ctx, warn, t, r)
	}

	if err := SetSize(ctx, warn, t, r, n.Size); err != nil {
		sayOf(warn, r, "the task was created, but its size was not recorded: "+err.Error())
	}

	return r, k, nil
}

// withAfter writes --after into the body's After: line, where every tracker
// and every reader looks. A body that names another task is refused, since
// one of the two would be silently lost.
func withAfter(ctx context.Context, t *target.Target, doc, after string) (string, error) {
	if after = strings.TrimSpace(after); after == "" {
		return doc, nil
	}

	if strings.EqualFold(after, "none") {
		return "", errors.New("--after none: a new task has no After: line to drop; nothing was created")
	}

	base, err := t.Reference(ctx, after)
	if err != nil {
		return "", fmt.Errorf("--after %s: %w", after, err)
	}

	named := hostops.AfterIn(doc)
	if named == "" {
		return hostops.WithAfter(doc, base.ID), nil
	}

	if in, err := t.Reference(ctx, named); err != nil || in.Number != base.Number {
		return "", fmt.Errorf("--after %s, but the body's After: line names %s; nothing was created", base.ID, named)
	}

	return doc, nil
}

// Read is the task's text as f10 renders it, feeding the ledger's task
// refs so a later ref costs no tracker call.
func Read(ctx context.Context, t *target.Target, r ref.Ref) (string, error) {
	doc, k, err := tasksource.TasksFor(t).Read(ctx, r)
	if err == nil {
		stack.RememberRefsFor(ctx, t, k)

		doc = sized(ctx, t, r, doc)
	}

	return doc, err
}

// refusedFallback is the built-in kind label a create refused before writing,
// "" otherwise. The error must name it, since exit 4 also covers a rate limit
// or a missing title, and retrying those would drop a kind the tracker takes.
func refusedFallback(err error, fallback []string) string {
	// the host names the label it lacks, so it is compared whole
	if missing := forge.MissingLabel(err); missing != "" {
		if i := slices.IndexFunc(fallback, func(l string) bool { return strings.EqualFold(l, missing) }); i >= 0 {
			return fallback[i]
		}

		return ""
	}

	if !errors.Is(err, trackerdriver.ErrNotWritten) {
		return ""
	}

	for _, l := range fallback {
		// a whole word, so "debug" in a rate limit's text never names "bug"
		if regexp.MustCompile(`(?i)(^|\W)` + regexp.QuoteMeta(l) + `(\W|$)`).MatchString(err.Error()) {
			return l
		}
	}

	return ""
}

// DocTitle is the title a task's markdown opens with, cleaned of its id.
func DocTitle(id, doc string) string {
	return tasktitle.Clean(hostops.TaskTitle(strings.TrimLeft(doc, " \t\r\n")), id)
}

// MdLink is reflink.MarkdownLink.
func MdLink(id, title, url string) string { return reflink.MarkdownLink(id, title, url) }

// LinkMentions links the first bare mention of each task id in a markdown
// body that renders links, from the titles f10 already read.
func LinkMentions(ctx context.Context, t *target.Target, body string, warn io.Writer) string {
	out, _ := LinkWith(ctx, t, reflink.Markdown, body, warn)

	return out
}

// LinkWith scans once to find the bare ids and resolves them in one lookup.
// It scans again to link them, and names each linked id on warn. An id it
// cannot title stays bare.
func LinkWith(
	ctx context.Context,
	t *target.Target,
	scan reflink.Scan,
	text string,
	warn io.Writer,
) (string, []reflink.Mention) {
	prefix := t.Effective.IDPrefix

	_, bare := scan(text, prefix, reflink.None)
	if len(bare) == 0 {
		return text, nil
	}

	refs := make([]ref.Ref, 0, len(bare))

	for _, m := range bare {
		if r, err := t.Reference(ctx, m.ID); err == nil {
			refs = append(refs, r)
		}
	}

	known := statusview.TaskRefsFor(t, ctx, refs, true, false, warn)

	out, mentions := scan(text, prefix, func(id string) (string, string, bool) {
		k, ok := known[id]

		return k.Title, k.URL, ok
	})

	var ids []string

	for _, m := range mentions {
		if m.Linked {
			ids = append(ids, m.ID)
		}
	}

	if len(ids) > 0 {
		ui.Warnf(warn, "linked %s", strings.Join(ids, ", "))
	}

	return out, mentions
}

// LinkBodyAfter turns the body's `After: <id>` line into a link titled with
// the base task, when its title and url are known.
func LinkBodyAfter(ctx context.Context, t *target.Target, doc string, warn io.Writer) string {
	id := hostops.AfterIn(doc)
	if id == "" {
		return doc
	}

	r, err := t.Reference(ctx, id)
	if err != nil {
		return doc
	}

	k := statusview.TaskRefsFor(t, ctx, []ref.Ref{r}, true, false, warn)[r.ID]
	if k.Closed {
		ui.Warnf(warn, "the After: line names a closed task; build on it as shipped work, not as a dependency")
	}

	if k.Title == "" || k.URL == "" {
		return doc
	}

	return stack.LinkAfter(doc, MdLink(r.ID, k.Title, k.URL))
}
