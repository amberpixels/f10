package api

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/types/known/timestamppb"

	f10v1 "github.com/amberpixels/f10/cli/gen/f10/v1"
	"github.com/amberpixels/f10/cli/internal/hostops"
	"github.com/amberpixels/f10/cli/internal/ledger"
	"github.com/amberpixels/f10/cli/internal/notation"
	"github.com/amberpixels/f10/cli/internal/ref"
	"github.com/amberpixels/f10/cli/internal/stack"
	"github.com/amberpixels/f10/cli/internal/target"
	"github.com/amberpixels/f10/cli/internal/taskid"
	"github.com/amberpixels/f10/cli/internal/tasksource"
	"github.com/amberpixels/f10/cli/internal/taskwrite"
)

type taskService struct{ sup Supervisor }

func (s *taskService) CreateTask(
	ctx context.Context,
	req *connect.Request[f10v1.CreateTaskRequest],
) (*connect.Response[f10v1.CreateTaskResponse], error) {
	m := req.Msg
	ctx, c := withCaller(ctx, req, m.GetCaller())

	t, err := callerTarget(ctx, s.sup, m.GetProject(), c, "task")
	if err != nil {
		return nil, err
	}

	// nowhere to create answers exit 3 before any check, so capture falls back
	if rs, ok := taskwrite.RefusedUpFront(t); ok {
		return nil, rs.RefuseCreate()
	}

	if m.GetCheck() {
		return connect.NewResponse(&f10v1.CreateTaskResponse{}), nil
	}

	// a local f10 task create sends stdin whole, an empty one included
	whole := c != nil || m.GetMarkdown() != ""
	if !whole && strings.TrimSpace(m.GetTitle()) == "" {
		return nil, invalid("a task needs a title")
	}

	doc := "# " + strings.TrimSpace(m.GetTitle()) + "\n\n" + m.GetBody()

	// the contract puts the title on the first line, so leading blanks go
	if whole {
		doc = strings.TrimLeft(m.GetMarkdown(), " \t\r\n")
		if hostops.TaskTitle(doc) == "" {
			return nil, errors.New("task create reads the task as markdown on stdin, `# <title>` on its first line")
		}
	}

	p := hostops.Props{
		Status: m.GetStatus(), Priority: m.GetPriority(), Labels: m.GetLabels(),
		Assignee: m.GetAssignee(), Milestone: m.GetMilestone(),
	}
	fallback, err := taskwrite.ApplyKind(t.Effective, &p, m.GetKind(), true)
	if err != nil {
		return nil, invalid(err.Error())
	}

	for _, k := range slices.Sorted(maps.Keys(m.GetProperties())) {
		p.Set = append(p.Set, k+"="+m.GetProperties()[k])
	}

	o := output(c)

	r, k, err := taskwrite.Create(ctx, &o.Stderr, t, taskwrite.New{
		Doc:          doc,
		Props:        p,
		Parent:       m.GetParent(),
		After:        m.GetAfter(),
		KindFallback: fallback,
	})
	if err != nil {
		return nil, o.Wrap(err)
	}

	fmt.Fprintln(&o.Stdout, r.ID)

	return connect.NewResponse(&f10v1.CreateTaskResponse{
		Task:    &f10v1.TaskRef{Id: r.ID, Title: k.Title, Url: k.URL, ApiUrl: k.APIURL},
		Printed: printedOf(o),
	}), nil
}

func (s *taskService) GetTask(
	ctx context.Context,
	req *connect.Request[f10v1.GetTaskRequest],
) (*connect.Response[f10v1.GetTaskResponse], error) {
	m := req.Msg
	ctx, c := withCaller(ctx, req, m.GetCaller())

	t, err := callerTarget(ctx, s.sup, m.GetProject(), c, "task")
	if err != nil {
		return nil, err
	}

	// a local f10 task read: its words, its bundles and its images
	if c != nil {
		doc, err := taskwrite.Document(ctx, t, m.GetId(), !m.GetSkipImages() && !c.GetTerminal())
		if err != nil {
			return nil, err
		}

		r, err := t.Reference(ctx, m.GetId())
		if err != nil {
			return nil, err
		}

		return connect.NewResponse(&f10v1.GetTaskResponse{Task: taskOf(r, doc), Document: doc}), nil
	}

	r, err := t.Reference(ctx, m.GetId())
	if err != nil {
		return nil, connect.NewError(connect.CodeNotFound, err)
	}

	doc, err := taskwrite.Read(ctx, t, r)
	if err != nil {
		return nil, err
	}

	return connect.NewResponse(&f10v1.GetTaskResponse{Task: taskOf(r, doc), Document: doc}), nil
}

// The most FindTasks returns, and what it returns when the request names no limit.
const (
	findTasksMax     = 50
	findTasksDefault = 20
)

func (s *taskService) FindTasks(
	ctx context.Context,
	req *connect.Request[f10v1.FindTasksRequest],
) (*connect.Response[f10v1.FindTasksResponse], error) {
	m := req.Msg

	t, err := projectTarget(ctx, s.sup, m.GetProject(), "task")
	if err != nil {
		return nil, err
	}

	if strings.TrimSpace(m.GetQuery()) == "" {
		return connect.NewResponse(&f10v1.FindTasksResponse{}), nil
	}

	limit := int(m.GetLimit())
	if limit <= 0 {
		limit = findTasksDefault
	}

	found, unread := knownTasks(ctx, t, m.GetQuery(), min(limit, findTasksMax))

	if m.GetTracker() {
		if found, err = askTracker(ctx, t, m.GetQuery(), found, unread); err != nil {
			return nil, err
		}

		unread = ref.Ref{}
	}

	out := make([]*f10v1.TaskRef, len(found))
	for i, r := range found {
		out[i] = &f10v1.TaskRef{Id: r.ID, Title: r.Title, Url: r.URL, ApiUrl: r.APIURL}
	}

	return connect.NewResponse(&f10v1.FindTasksResponse{
		Tasks: out, Tracker: t.Effective.TrackerKind.Site(), Unread: unread.ID,
	}), nil
}

// knownTasks is what this machine holds for query, and the task query names by
// its full id when it was never read here.
func knownTasks(ctx context.Context, t *target.Target, query string, limit int) ([]ledger.TaskRef, ref.Ref) {
	main := cmp.Or(t.Layout.MainRoot, t.Layout.CheckoutRoot)
	project := ledger.Where(ctx, main).Project

	named, ok := t.Named(query)
	if !ok {
		return ledger.SearchRefs(ctx, project, query, limit), ref.Ref{}
	}

	if address := addressOf(query); address != "" {
		r, known := ledger.LookupRefs(ctx, project, []string{named.ID})[named.ID]
		if known && sameAddress(r.URL, address) {
			return []ledger.TaskRef{r}, ref.Ref{}
		}

		return nil, named
	}

	// `#12` is no word of a title, and a bare number may be one
	if !taskid.IsNumber(strings.TrimSpace(query)) {
		query = named.ID
	}

	found := ledger.SearchRefs(ctx, project, query, limit)
	if slices.ContainsFunc(found, func(r ledger.TaskRef) bool { return strings.EqualFold(r.ID, named.ID) }) {
		return found, ref.Ref{}
	}

	// a task only this machine has costs no call to read
	if named.Transient() {
		if r, err := tasksource.TasksFor(t).Ref(ctx, named); err == nil {
			found = append([]ledger.TaskRef{r}, found...)
		}

		return found, ref.Ref{}
	}

	return found, named
}

// askTracker adds what the tracker knows of query to found. A full id never
// read is read alone and comes first, with nothing added where the tracker has
// no such task. A bare number may be a word too, so any miss goes to the search.
func askTracker(
	ctx context.Context, t *target.Target, query string, found []ledger.TaskRef, unread ref.Ref,
) ([]ledger.TaskRef, error) {
	src := tasksource.TasksFor(t)

	if unread.ID != "" {
		r, err := src.Ref(ctx, unread)
		address := addressOf(query)

		switch {
		case err == nil && (address == "" || sameAddress(r.URL, address)):
			stack.RememberRefsFor(ctx, t, r)

			return append([]ledger.TaskRef{r}, found...), nil
		case taskid.IsNumber(strings.TrimSpace(query)):
		case err == nil || tasksource.Missing(err):
			return found, nil
		default:
			return nil, err
		}
	}

	rows, err := src.Search(ctx, query)
	if err != nil {
		return nil, err
	}

	refs := hostops.RowRefs(rows)
	stack.RememberRefsFor(ctx, t, refs...)

	for _, r := range refs {
		known := slices.ContainsFunc(found, func(f ledger.TaskRef) bool { return strings.EqualFold(f.ID, r.ID) })
		if !known && len(found) < findTasksMax {
			found = append(found, r)
		}
	}

	return found, nil
}

// addressOf is query when it is an address, else "".
func addressOf(query string) string {
	if q := strings.TrimSpace(query); notation.IsURL(q) {
		return q
	}

	return ""
}

// sameAddress compares two addresses of a task without what a copied link may
// carry: a query, a fragment, a last slash. GitLab opens one issue under
// /-/issues/ and /-/work_items/ alike.
func sameAddress(a, b string) bool {
	bare := func(s string) string {
		if i := strings.IndexAny(s, "?#"); i >= 0 {
			s = s[:i]
		}

		return strings.Replace(strings.TrimRight(s, "/"), "/-/work_items/", "/-/issues/", 1)
	}

	return strings.EqualFold(bare(a), bare(b))
}

// taskOf is the task as read: its ref, and the meta lines task read prints
// under the title (`OPEN · created 2026-11-15 · <url>`), parsed back.
func taskOf(r ref.Ref, doc string) *f10v1.Task {
	task := &f10v1.Task{Ref: &f10v1.TaskRef{Id: r.ID, Title: taskwrite.DocTitle(r.ID, doc)}, Markdown: doc}

	for line := range strings.SplitSeq(doc, "\n") {
		parts := strings.Split(line, " · ")
		if len(parts) < 2 {
			continue
		}

		task.State = strings.TrimSpace(parts[0])

		for _, p := range parts[1:] {
			p = strings.TrimSpace(p)

			switch {
			case strings.HasPrefix(p, "created "):
				if at, err := time.Parse(time.DateOnly, strings.TrimPrefix(p, "created ")); err == nil {
					task.Created = timestamppb.New(at)
				}
			case strings.HasPrefix(p, "http"):
				task.Ref.Url = p
			}
		}

		break
	}

	task.After = hostops.AfterIn(doc)

	return task
}
