package tasksource

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/amberpixels/f10/cli/internal/edition"
	"github.com/amberpixels/f10/cli/internal/forge"
	"github.com/amberpixels/f10/cli/internal/hostops"
	"github.com/amberpixels/f10/cli/internal/ledger"
	"github.com/amberpixels/f10/cli/internal/ref"
	"github.com/amberpixels/f10/cli/internal/target"
	"github.com/amberpixels/f10/cli/internal/tasktitle"
	"github.com/amberpixels/f10/cli/internal/trackerdriver"
	"github.com/amberpixels/f10/cli/internal/ui"
)

// A taskSource answers every task verb from one tracker. tasks() picks it,
// so no command decides between the driver and the host's issues.
type taskSource interface {
	// Read is the task as markdown, with the title and url the ledger keeps.
	Read(ctx context.Context, r ref.Ref) (string, ledger.TaskRef, error)
	Ref(ctx context.Context, r ref.Ref) (ledger.TaskRef, error)
	Info(ctx context.Context, r ref.Ref) (TaskInfo, error)
	URL(ctx context.Context, r ref.Ref) (string, error)
	Index(ctx context.Context) (string, error)
	List(ctx context.Context, limit int) ([]hostops.Row, error)
	Search(ctx context.Context, query string) ([]hostops.Row, error)
	Children(ctx context.Context, r ref.Ref) ([]RawChild, error)
	// Parent is the id of the task r is a subtask of, "" for none. It is
	// ErrNoParentLink where the tracker keeps no such link
	Parent(ctx context.Context, r ref.Ref) (string, error)
	// Created is zero when the tracker keeps no date f10 can read.
	Created(ctx context.Context, r ref.Ref) (time.Time, error)
	// Title is the title alone, for a branch slug and a finished child's row.
	// A driver declines it, so only the host's issues answer.
	Title(ctx context.Context, r ref.Ref) (string, error)

	Comment(ctx context.Context, warnTo io.Writer, r ref.Ref, body string) (string, error)
	Update(ctx context.Context, warnTo io.Writer, r ref.Ref, p hostops.Props) error
	// Relink's unwritten is the refusal's last clause: only the caller knows
	// whether properties were written before the link.
	Relink(ctx context.Context, warnTo io.Writer, r ref.Ref, parent, unwritten string) error
	// SetAfter rewrites the body's After: line to name base, "" to drop it.
	SetAfter(ctx context.Context, warnTo io.Writer, r, base ref.Ref) error
	Body(ctx context.Context, r ref.Ref) (TaskBody, error)
	// SetBody replaces the body, or is ErrBodyChanged when it is no longer was.
	SetBody(ctx context.Context, r ref.Ref, was, body string) error
	Create(ctx context.Context, warnTo io.Writer, nt NewTask) (ref.Ref, string, error)
}

// TaskBody is a task's text without its title, properties and comments.
type TaskBody struct {
	Text string
	// Plain is text people read unrendered, in a file.
	Plain bool
	// Local is a transient task's text, which only this machine holds.
	Local bool
}

// ErrBodyChanged is a SetBody whose task was edited since the caller read it.
var ErrBodyChanged = errors.New("the task's text changed since it was read")

// ErrNoTask is a tracker of files, or the transient store, without the task.
var ErrNoTask = errors.New("no task")

// Missing reports a read that failed because the tracker has no such task. A
// driver's failure is never one: the contract gives it no way to say so.
func Missing(err error) bool {
	return errors.Is(err, ErrNoTask) || errors.Is(err, forge.ErrNotFound) || errors.Is(err, forge.ErrNotIssue)
}

// NewTask is task create's input, read and resolved once whichever source
// takes it; parent and after are zero when not given.
type NewTask struct {
	Doc           string
	Props         hostops.Props
	Parent, After ref.Ref
	// Transient keeps the task on this machine, with nothing sent to the tracker.
	Transient bool
}

// TasksFor is every task of t's project: the tracker's, and the transient
// ones no tracker knows, an id routed to its source by its form.
func TasksFor(t *target.Target) taskSource {
	// a target with no storage root, in tests, has no transient store
	if t.Layout == nil || t.Layout.StorageRoot == "" {
		return TrackerFor(t)
	}

	return RoutedSource{Tracker: TrackerFor(t), transient: TransientSource(t), t: t}
}

// ErrNoChanges is a tracker that cannot list what changed since a time.
// That is tasks kept as files, or a driver without the `changes` verb on a
// tracker other than the host's issues. Its whole list is read instead.
var ErrNoChanges = errors.New("the tracker cannot list changes")

// changer is a source that can list the tasks changed since a time.
type changer interface {
	Changed(ctx context.Context, since time.Time) ([]hostops.Row, error)
}

func changedIn(ctx context.Context, src taskSource, since time.Time) ([]hostops.Row, error) {
	c, ok := src.(changer)
	if !ok {
		return nil, ErrNoChanges
	}

	rows, err := c.Changed(ctx, since)
	if declined(err) {
		return nil, ErrNoChanges
	}

	return rows, err
}

// Changed is the tracker's tasks changed at or after since, closed ones
// included, or ErrNoChanges. The transient tasks are left out: the tracker
// never hears of them.
func Changed(ctx context.Context, t *target.Target, since time.Time) ([]hostops.Row, error) {
	return changedIn(ctx, TrackerFor(t), since)
}

// Info is what the tracker says about the task r beyond its branch.
func Info(ctx context.Context, t *target.Target, r ref.Ref) (TaskInfo, error) {
	return TrackerFor(t).Info(ctx, r)
}

// TrackerFor is the driver with the host's issues behind it, the host alone, or
// a refusal; only a driver's exit 3 reaches the second. Built per call, so
// a target whose facts change never answers from a stale choice.
func TrackerFor(t *target.Target) taskSource {
	if t.Files() {
		return NewFilesSource(t)
	}

	d := t.Driver()

	var rest taskSource = RefusedSource{Target: t, Driver: d}

	if t.HostIssues() {
		if h, err := hostops.HostOf(t); err != nil {
			rest = RefusedSource{Target: t, Driver: d, noCLI: err}
		} else {
			rest = HostSource{t: t, h: h}
		}
	}

	if d == nil {
		return rest
	}

	return FallbackSource{first: driverSource{t: t, d: d}, Rest: rest}
}

// FallbackSource asks the driver, and the rest only for a verb it declines.
type FallbackSource struct {
	first driverSource
	Rest  taskSource
}

func (s FallbackSource) Read(ctx context.Context, r ref.Ref) (string, ledger.TaskRef, error) {
	doc, k, err := s.first.Read(ctx, r)
	if declined(err) {
		return s.Rest.Read(ctx, r)
	}

	return doc, k, err
}

func (s FallbackSource) Ref(ctx context.Context, r ref.Ref) (ledger.TaskRef, error) {
	k, err := s.first.Ref(ctx, r)
	if declined(err) {
		return s.Rest.Ref(ctx, r)
	}

	return k, err
}

func (s FallbackSource) Info(ctx context.Context, r ref.Ref) (TaskInfo, error) {
	info, err := s.first.Info(ctx, r)
	if declined(err) {
		return s.Rest.Info(ctx, r)
	}

	return info, err
}

func (s FallbackSource) URL(ctx context.Context, r ref.Ref) (string, error) {
	url, err := s.first.URL(ctx, r)
	if declined(err) {
		return s.Rest.URL(ctx, r)
	}

	return url, err
}

func (s FallbackSource) Index(ctx context.Context) (string, error) {
	url, err := s.first.Index(ctx)
	if declined(err) {
		return s.Rest.Index(ctx)
	}

	return url, err
}

func (s FallbackSource) List(ctx context.Context, limit int) ([]hostops.Row, error) {
	rows, err := s.first.List(ctx, limit)
	if declined(err) {
		return s.Rest.List(ctx, limit)
	}

	return rows, err
}

func (s FallbackSource) Changed(ctx context.Context, since time.Time) ([]hostops.Row, error) {
	rows, err := s.first.Changed(ctx, since)
	if declined(err) {
		return changedIn(ctx, s.Rest, since)
	}

	return rows, err
}

func (s FallbackSource) Search(ctx context.Context, query string) ([]hostops.Row, error) {
	rows, err := s.first.Search(ctx, query)
	if declined(err) {
		return s.Rest.Search(ctx, query)
	}

	return rows, err
}

func (s FallbackSource) Children(ctx context.Context, r ref.Ref) ([]RawChild, error) {
	raw, err := s.first.Children(ctx, r)
	if declined(err) {
		return s.Rest.Children(ctx, r)
	}

	return raw, err
}

func (s FallbackSource) Parent(ctx context.Context, r ref.Ref) (string, error) {
	id, err := s.first.Parent(ctx, r)
	if declined(err) {
		return s.Rest.Parent(ctx, r)
	}

	return id, err
}

func (s FallbackSource) Created(ctx context.Context, r ref.Ref) (time.Time, error) {
	at, err := s.first.Created(ctx, r)
	if declined(err) {
		return s.Rest.Created(ctx, r)
	}

	return at, err
}

func (s FallbackSource) Title(ctx context.Context, r ref.Ref) (string, error) {
	title, err := s.first.Title(ctx, r)
	if declined(err) {
		return s.Rest.Title(ctx, r)
	}

	return title, err
}

func (s FallbackSource) Comment(ctx context.Context, warnTo io.Writer, r ref.Ref, body string) (string, error) {
	url, err := s.first.Comment(ctx, warnTo, r, body)
	if declined(err) {
		return s.Rest.Comment(ctx, warnTo, r, body)
	}

	return url, err
}

func (s FallbackSource) Update(ctx context.Context, warnTo io.Writer, r ref.Ref, p hostops.Props) error {
	// a kind alone gives a driver nothing to write, so it cannot decline,
	// yet the host's issues may file the kind as an issue type
	if host, ok := s.Rest.(HostSource); ok && p.Empty() && p.Kind != "" {
		return host.Update(ctx, warnTo, r, p)
	}

	err := s.first.Update(ctx, warnTo, r, p)
	if declined(err) {
		return s.Rest.Update(ctx, warnTo, r, p)
	}

	return err
}

func (s FallbackSource) Relink(ctx context.Context, warnTo io.Writer, r ref.Ref, parent, unwritten string) error {
	err := s.first.Relink(ctx, warnTo, r, parent, unwritten)
	if declined(err) {
		return s.Rest.Relink(ctx, warnTo, r, parent, unwritten)
	}

	return err
}

func (s FallbackSource) SetAfter(ctx context.Context, warnTo io.Writer, r, base ref.Ref) error {
	err := s.first.SetAfter(ctx, warnTo, r, base)
	if declined(err) {
		return s.Rest.SetAfter(ctx, warnTo, r, base)
	}

	return err
}

func (s FallbackSource) Body(ctx context.Context, r ref.Ref) (TaskBody, error) {
	b, err := s.first.Body(ctx, r)
	if declined(err) {
		return s.Rest.Body(ctx, r)
	}

	return b, err
}

func (s FallbackSource) SetBody(ctx context.Context, r ref.Ref, was, body string) error {
	err := s.first.SetBody(ctx, r, was, body)
	if declined(err) {
		return s.Rest.SetBody(ctx, r, was, body)
	}

	return err
}

func (s FallbackSource) Create(ctx context.Context, warnTo io.Writer, nt NewTask) (ref.Ref, string, error) {
	r, url, err := s.first.Create(ctx, warnTo, nt)
	if declined(err) {
		return s.Rest.Create(ctx, warnTo, nt)
	}

	return r, url, err
}

func declined(err error) bool { return errors.Is(err, trackerdriver.ErrUnsupported) }

// driverSource runs the project's driver. A declined verb comes back as
// driver.ErrUnsupported, unwrapped, for FallbackSource to read.
type driverSource struct {
	t *target.Target
	d *trackerdriver.Driver
}

//nolint:lostfield // a lookup by id, not a conversion
func (s driverSource) Read(ctx context.Context, r ref.Ref) (string, ledger.TaskRef, error) {
	doc, err := s.d.Run(ctx, trackerdriver.VerbRead, r.Number)
	if err != nil {
		return "", ledger.TaskRef{}, err
	}

	doc = hostops.OneIDHeading(doc, r, s.t.Effective.TitleTemplate)
	k := ledger.TaskRef{ID: r.ID, Title: driverTitleFor(s.t, r, doc)}

	// the task's own url goes under its heading, as a host read gives it, so
	// a link to another task is never the only url a reader sees. A recorded
	// url spares the driver a second call.
	recorded := ledger.LookupRefs(ctx, s.t.RefProject(ctx), []string{r.ID})[r.ID]

	url := recorded.URL
	if url == "" {
		url, _ = s.URL(ctx, r)
	}

	k.APIURL = recorded.APIURL
	if k.APIURL == "" {
		k.APIURL = driverAPIURL(ctx, s.d, r)
	}

	if url != "" {
		k.URL = url
		doc = withURLLine(doc, url)
	}

	return doc, k, nil
}

// withURLLine puts url on its own line after the doc's `# ` heading. A doc
// with no heading is left as it is.
func withURLLine(doc, url string) string {
	first, rest, _ := strings.Cut(doc, "\n")
	if !strings.HasPrefix(first, "# ") {
		return doc
	}

	return first + "\n\n" + url + "\n\n" + strings.TrimLeft(rest, "\n")
}

//nolint:lostfield // a lookup by id, not a conversion
func (s driverSource) Ref(ctx context.Context, r ref.Ref) (ledger.TaskRef, error) {
	doc, err := s.d.Run(ctx, trackerdriver.VerbRead, r.Number)
	if err != nil {
		return ledger.TaskRef{}, err
	}

	k := ledger.TaskRef{ID: r.ID, Title: driverTitleFor(s.t, r, doc), APIURL: driverAPIURL(ctx, s.d, r)}
	if url, err := s.d.Run(ctx, trackerdriver.VerbURL, r.Number); err == nil {
		k.URL = strings.TrimSpace(url)
	}

	if k.Title == "" {
		return k, errors.New("the driver's read has no `# <title>` line")
	}

	return k, nil
}

func (s driverSource) Info(ctx context.Context, r ref.Ref) (TaskInfo, error) {
	body, err := s.d.Run(ctx, trackerdriver.VerbRead, r.Number)

	return TaskInfo{Body: body, Size: hostops.ReadHeader(body, true).Size}, err
}

func (s driverSource) URL(ctx context.Context, r ref.Ref) (string, error) {
	url, err := s.d.Run(ctx, trackerdriver.VerbURL, r.Number)

	return strings.TrimSpace(url), err
}

// APIURL is the address the tracker's API takes for r, from the project's
// driver; "" for a transient task, a project with no driver, or a driver
// that gives none, so a caller prints only the url.
func APIURL(ctx context.Context, t *target.Target, r ref.Ref) string {
	if r.Transient() || t.Files() {
		return ""
	}

	return driverAPIURL(ctx, t.Driver(), r)
}

// driverAPIURL treats every failure as no address: the verb is optional, and
// a task without one still reads.
func driverAPIURL(ctx context.Context, d *trackerdriver.Driver, r ref.Ref) string {
	if d == nil {
		return ""
	}

	out, err := d.Run(ctx, trackerdriver.VerbAPIURL, r.Number)
	if err != nil {
		return ""
	}

	return strings.TrimSpace(out)
}

func (s driverSource) Index(ctx context.Context) (string, error) {
	url, err := s.d.Run(ctx, trackerdriver.VerbIndex)

	return strings.TrimSpace(url), err
}

// List ignores limit: the contract's list is the driver's first page.
func (s driverSource) List(ctx context.Context, _ int) ([]hostops.Row, error) {
	return s.rows(ctx, "list", trackerdriver.VerbList)
}

// Changed is the tasks changed since a time. A driver without the verb
// declines it, and the host's issues answer in its place.
func (s driverSource) Changed(ctx context.Context, since time.Time) ([]hostops.Row, error) {
	return s.rows(ctx, "changes", trackerdriver.VerbChanges, since.UTC().Format(time.RFC3339))
}

func (s driverSource) Search(ctx context.Context, query string) ([]hostops.Row, error) {
	return s.rows(ctx, "search", trackerdriver.VerbSearch, query)
}

func (s driverSource) Children(ctx context.Context, r ref.Ref) ([]RawChild, error) {
	out, err := s.d.Run(ctx, trackerdriver.VerbChildren, r.Number)
	if err != nil {
		return nil, err
	}

	var raw []RawChild
	if err := json.Unmarshal([]byte(out), &raw); err != nil {
		return nil, fmt.Errorf("parsing driver children rows: %w", err)
	}

	return raw, nil
}

func (s driverSource) Parent(ctx context.Context, r ref.Ref) (string, error) {
	out, err := s.d.Run(ctx, trackerdriver.VerbParent, r.Number)

	return strings.TrimSpace(out), err
}

// Created has no driver verb; the contract's read carries no date f10 parses.
func (driverSource) Created(context.Context, ref.Ref) (time.Time, error) {
	return time.Time{}, trackerdriver.ErrUnsupported
}

// Title has no driver verb: a driver names the branch itself, and a slug
// from its read would rename every branch on its tracker.
func (driverSource) Title(context.Context, ref.Ref) (string, error) {
	return "", trackerdriver.ErrUnsupported
}

func (s driverSource) Comment(ctx context.Context, warnTo io.Writer, r ref.Ref, body string) (string, error) {
	out, err := s.write(ctx, warnTo, body, trackerdriver.VerbComment, r.Number)
	if err != nil && !declined(err) {
		return "", fmt.Errorf("%w\n%s", err, MayPosted)
	}

	return strings.TrimSpace(out), err
}

// Update sends the milestone in an update of its own, after the others: a
// driver that predates the flag then refuses only the milestone.
func (s driverSource) Update(ctx context.Context, warnTo io.Writer, r ref.Ref, p hostops.Props) error {
	// a kind with no label is no write here, so the driver is not called
	if p.Empty() {
		return nil
	}

	milestone := p.Milestone
	p.Milestone = ""

	if !p.Empty() {
		if _, err := s.write(
			ctx,
			warnTo,
			"",
			trackerdriver.VerbUpdate,
			append([]string{r.Number}, p.Args()...)...); err != nil {
			return err
		}
	}

	if milestone != "" {
		_, err := s.write(ctx, warnTo, "", trackerdriver.VerbUpdate, r.Number, "--milestone", milestone)
		if err != nil && !p.Empty() {
			return fmt.Errorf("%w\nthe other properties were written, the milestone was not", err)
		}

		if err != nil {
			return err
		}
	}

	hostops.RetitleAfter(ctx, warnTo, s.t, r, "updated")

	return nil
}

func (s driverSource) Relink(ctx context.Context, warnTo io.Writer, r ref.Ref, parent, unwritten string) error {
	_, err := s.write(ctx, warnTo, "", trackerdriver.VerbUpdate, r.Number, "--parent", parent)
	if err != nil && !declined(err) && unwritten != UnwrittenNothing {
		return fmt.Errorf("%w\n%s", err, unwritten)
	}

	return err
}

// SetAfter goes in an update of its own, the base as a number like
// create's, "" to drop it.
func (s driverSource) SetAfter(ctx context.Context, warnTo io.Writer, r, base ref.Ref) error {
	_, err := s.write(ctx, warnTo, "", trackerdriver.VerbUpdate, r.Number, "--after", base.Number)

	return err
}

// Body has no driver verb: a driver's read mixes the body with the comments,
// and it may leave out a part the tracker could not export.
func (driverSource) Body(context.Context, ref.Ref) (TaskBody, error) {
	return TaskBody{}, trackerdriver.ErrUnsupported
}

func (driverSource) SetBody(context.Context, ref.Ref, string, string) error {
	return trackerdriver.ErrUnsupported
}

// Create passes the parent and the body's After: base as numbers, as every
// driver verb's argument is.
func (s driverSource) Create(ctx context.Context, warnTo io.Writer, nt NewTask) (ref.Ref, string, error) {
	args := nt.Props.Args()

	for _, link := range []struct {
		flag string
		r    ref.Ref
	}{{"--parent", nt.Parent}, {"--after", nt.After}} {
		if link.r.Number != "" {
			args = append(args, link.flag, link.r.Number)
		}
	}

	return driverCreate(ctx, warnTo, s.t, s.d, nt.Doc, args)
}

func (s driverSource) rows(ctx context.Context, what, verb string, args ...string) ([]hostops.Row, error) {
	out, err := s.d.Run(ctx, verb, args...)
	if err != nil {
		return nil, err
	}

	var rows []hostops.Row
	if err := json.Unmarshal([]byte(out), &rows); err != nil {
		return nil, fmt.Errorf("parsing driver %s rows: %w", what, err)
	}

	return hostops.StripTitles(rows, s.t.Effective.TitleTemplate), nil
}

// write runs a verb taking stdin and passes its warning on; a declined
// verb wrote nothing, so it has no warning to pass.
func (s driverSource) write(ctx context.Context, warnTo io.Writer, in, verb string, args ...string) (string, error) {
	out, warn, err := s.d.RunInput(ctx, in, verb, args...)
	if err == nil && warn != "" {
		fmt.Fprintln(warnTo, warn)
	}

	return out, err
}

// HostSource is the host's issues as the tracker.
type HostSource struct {
	t *target.Target
	h hostops.Host
}

//nolint:lostfield // a lookup by id, not a conversion
func (s HostSource) Read(ctx context.Context, r ref.Ref) (string, ledger.TaskRef, error) {
	doc, iss, err := s.h.IssueDoc(ctx, r.ID, r.Number, s.t.Effective.StaleAfter, s.t.Effective.KindOf)
	if err != nil {
		return "", ledger.TaskRef{}, err
	}

	return doc, ledger.TaskRef{
		ID:    r.ID,
		Title: tasktitle.Clean(s.h.StripTitle(iss.Title, r.Number), r.ID),
		URL:   iss.URL,
	}, nil
}

//nolint:lostfield // a lookup by id, not a conversion
func (s HostSource) Ref(ctx context.Context, r ref.Ref) (ledger.TaskRef, error) {
	iss, err := s.h.Issue(ctx, r.Number)
	if err != nil {
		return ledger.TaskRef{}, err
	}

	if iss.Title == "" {
		return ledger.TaskRef{}, fmt.Errorf("%s returned no title for issue %s", s.h.Name, r.Number)
	}

	return ledger.TaskRef{
		ID:     r.ID,
		Title:  tasktitle.Clean(s.h.StripTitle(iss.Title, r.Number), r.ID),
		URL:    iss.URL,
		Closed: ClosedState(iss.State),
	}, nil
}

// Info reads the item whatever it is, since start refuses a PR by its own
// words rather than by the issue read's.
func (s HostSource) Info(ctx context.Context, r ref.Ref) (TaskInfo, error) {
	iss, err := s.h.Item(ctx, r.Number)
	if err != nil {
		return TaskInfo{}, err
	}

	return TaskInfo{
		Body:   iss.Body,
		Closed: ClosedState(iss.State),
		Stated: true,
		Pull:   iss.Pull,
		Labels: iss.Labels,
		Type:   iss.Type,
		Size:   s.h.SizeOf(iss.Labels),
	}, nil
}

// URL goes through the issue, never `issue view --web`, which opens a pull
// request that shares the number.
func (s HostSource) URL(ctx context.Context, r ref.Ref) (string, error) {
	return s.h.IssueURL(ctx, r.Number)
}

func (s HostSource) Index(ctx context.Context) (string, error) { return s.h.IssuesURL(ctx) }

func (s HostSource) List(ctx context.Context, limit int) ([]hostops.Row, error) {
	return s.h.ListIssues(ctx, "", s.t.Effective.IDPrefix, s.t.Effective.PriorityLabels, limit)
}

func (s HostSource) Changed(ctx context.Context, since time.Time) ([]hostops.Row, error) {
	return s.h.ChangedIssues(ctx, since, s.t.Effective.IDPrefix, s.t.Effective.PriorityLabels, hostops.IssuePage)
}

func (s HostSource) Search(ctx context.Context, query string) ([]hostops.Row, error) {
	return s.h.ListIssues(ctx, query, s.t.Effective.IDPrefix, s.t.Effective.PriorityLabels, hostops.IssuePage)
}

func (s HostSource) Children(ctx context.Context, r ref.Ref) ([]RawChild, error) {
	kids, err := s.h.Children(ctx, r.Number)
	if errors.Is(err, forge.ErrUnsupported) {
		return nil, ErrNoParentLink
	}

	if err != nil {
		return nil, err
	}

	raw := make([]RawChild, 0, len(kids))
	for _, k := range kids {
		raw = append(
			raw,
			RawChild{
				ID: k.Number, Title: k.Title, URL: k.URL, State: k.State, Body: k.Body, Labels: k.Labels,
				Type: k.Type, Stated: true, Dropped: k.Dropped,
			},
		)
	}

	return raw, nil
}

func (s HostSource) Parent(ctx context.Context, r ref.Ref) (string, error) {
	n, err := s.h.Parent(ctx, r.Number)
	if errors.Is(err, forge.ErrNoIssueParent) {
		return "", ErrNoParentLink
	}

	return n, err
}

func (s HostSource) Created(ctx context.Context, r ref.Ref) (time.Time, error) {
	return s.h.IssueCreated(ctx, r.Number)
}

func (s HostSource) Title(ctx context.Context, r ref.Ref) (string, error) {
	return s.h.IssueTitle(ctx, r.Number)
}

func (s HostSource) Comment(ctx context.Context, _ io.Writer, r ref.Ref, body string) (string, error) {
	url, err := s.h.CommentIssue(ctx, r.Number, body)
	if err != nil {
		return "", fmt.Errorf("%w\n%s", err, MayPosted)
	}

	return url, nil
}

func (s HostSource) Update(ctx context.Context, warnTo io.Writer, r ref.Ref, p hostops.Props) error {
	return s.h.Update(ctx, warnTo, r.Number, p, s.t.Effective.PriorityLabels)
}

func (s HostSource) Relink(ctx context.Context, _ io.Writer, r ref.Ref, parent, unwritten string) error {
	err := s.h.Relink(ctx, parent, r.Number)
	if errors.Is(err, forge.ErrNoIssueParent) {
		return ui.Refuse(ui.ExitDeclined,
			"link the subtask through the tracker's own parent adapter, or list it in the parent's body",
			"%v; %s", err, unwritten)
	}

	return err
}

// SetAfter also moves the host's link from the base the line named to
// base: a GitLab issue's link, and on GitHub the blocked-by link. The line
// is what every reader follows, so a link that fails is a warning, and a
// base that is no issue of this project gets no link.
func (s HostSource) SetAfter(ctx context.Context, warnTo io.Writer, r, base ref.Ref) error {
	was, err := s.h.SetAfter(ctx, r.Number, base.ID)
	if err != nil {
		return err
	}

	if !s.h.GitLab() {
		// checked even when the line did not change, so a rerun adds a link
		// an earlier failure left out
		link, old := "", ""
		if linkable(base) {
			link = base.Number
		}

		if was != "" {
			// a hand-typed line may name no task at all, which unlinks nothing
			if former, err := s.t.Reference(ctx, was); err == nil && linkable(former) {
				old = former.Number
			}
		}

		s.h.FollowAfter(ctx, warnTo, r.Number, link, old)

		return nil
	}

	if was == base.ID {
		return nil
	}

	if was != "" {
		// a hand-typed line may name no task at all, which unlinks nothing
		if former, err := s.t.Reference(ctx, was); err == nil && linkable(former) {
			if err := s.h.UnlinkIssue(ctx, r.Number, former.Number); err != nil {
				// a warning on stderr, so the ids stay plain
				ui.Warnf(warnTo, "%s is still linked to %s: %v; remove the link by hand",
					r.ID, former.ID, err)
			}
		}
	}

	if linkable(base) {
		if err := s.h.LinkIssue(ctx, r.Number, base.Number); err != nil {
			ui.Warnf(warnTo, "%s was not linked to %s: %v; its After: line names %s",
				r.ID, base.ID, err, base.ID)
		}
	}

	return nil
}

func linkable(r ref.Ref) bool { return !r.Transient() && hostops.Linkable(r.Number) }

func (s HostSource) Body(ctx context.Context, r ref.Ref) (TaskBody, error) {
	iss, err := s.h.Issue(ctx, r.Number)

	return TaskBody{Text: iss.Body}, err
}

// SetBody reads again right before the write, since neither host's CLI can
// make an edit depend on the text it replaces.
func (s HostSource) SetBody(ctx context.Context, r ref.Ref, was, body string) error {
	iss, err := s.h.Issue(ctx, r.Number)
	if err != nil {
		return err
	}

	if iss.Body != was {
		return ErrBodyChanged
	}

	return s.h.EditIssue(ctx, r.Number, forge.IssueEdit{Body: &body})
}

func (s HostSource) Create(ctx context.Context, warnTo io.Writer, nt NewTask) (ref.Ref, string, error) {
	return hostCreate(ctx, warnTo, s.t, s.h, nt)
}

// RefusedSource is a tracker f10 cannot reach: not the host's issues and no
// driver taking the verb, or the host's issues with no host CLI. Reads fail
// plainly. Writes exit 3 so capture falls back to its adapters, except that
// comment and update with no host CLI fail plainly (RefuseWrite).
type RefusedSource struct {
	Target *target.Target
	Driver *trackerdriver.Driver // the driver that declined, nil when none was found
	noCLI  error                 // set when the tracker is the host's issues and no CLI reaches it
}

func (s RefusedSource) Read(context.Context, ref.Ref) (string, ledger.TaskRef, error) {
	return "", ledger.TaskRef{}, s.Refuse(trackerdriver.VerbRead)
}

func (s RefusedSource) Ref(context.Context, ref.Ref) (ledger.TaskRef, error) {
	return ledger.TaskRef{}, s.Refuse(trackerdriver.VerbRead)
}

func (s RefusedSource) Info(context.Context, ref.Ref) (TaskInfo, error) {
	return TaskInfo{}, s.Refuse(trackerdriver.VerbRead)
}

func (s RefusedSource) URL(context.Context, ref.Ref) (string, error) {
	return "", s.Refuse(trackerdriver.VerbURL)
}

func (s RefusedSource) Index(context.Context) (string, error) {
	return "", s.Refuse(trackerdriver.VerbIndex)
}

func (s RefusedSource) List(context.Context, int) ([]hostops.Row, error) {
	return nil, s.Refuse(trackerdriver.VerbList)
}

func (s RefusedSource) Search(context.Context, string) ([]hostops.Row, error) {
	return nil, s.Refuse(trackerdriver.VerbSearch)
}

// Children: a driver declining it on a tracker that is not the host's
// issues leaves no parent link to read, which status, drive and finish expect.
func (s RefusedSource) Children(context.Context, ref.Ref) ([]RawChild, error) {
	if s.Driver != nil && s.noCLI == nil {
		return nil, ErrNoParentLink
	}

	return nil, s.Refuse(trackerdriver.VerbChildren)
}

// Parent mirrors Children: a driver that declined it leaves no parent link.
func (s RefusedSource) Parent(context.Context, ref.Ref) (string, error) {
	if s.Driver != nil && s.noCLI == nil {
		return "", ErrNoParentLink
	}

	return "", s.Refuse(trackerdriver.VerbParent)
}

// Created is undated for a tracker that is not the host's issues; the
// host's issues with no CLI fail, since that tracker does carry a date.
func (s RefusedSource) Created(context.Context, ref.Ref) (time.Time, error) {
	return time.Time{}, s.noCLI
}

func (s RefusedSource) Title(context.Context, ref.Ref) (string, error) {
	return "", s.Refuse(trackerdriver.VerbBranch)
}

func (s RefusedSource) Comment(context.Context, io.Writer, ref.Ref, string) (string, error) {
	return "", s.RefuseWrite(trackerdriver.VerbComment, UnwrittenNothing)
}

func (s RefusedSource) Update(context.Context, io.Writer, ref.Ref, hostops.Props) error {
	return s.RefuseWrite(trackerdriver.VerbUpdate, UnwrittenNothing)
}

func (s RefusedSource) Relink(_ context.Context, _ io.Writer, _ ref.Ref, _, unwritten string) error {
	return s.RefuseWrite(trackerdriver.VerbUpdate+" --parent", unwritten)
}

func (s RefusedSource) SetAfter(context.Context, io.Writer, ref.Ref, ref.Ref) error {
	return s.RefuseWrite(trackerdriver.VerbUpdate+" --after", UnwrittenNothing)
}

func (s RefusedSource) Body(context.Context, ref.Ref) (TaskBody, error) {
	return TaskBody{}, s.refuseRewrite()
}

func (s RefusedSource) SetBody(context.Context, ref.Ref, string, string) error {
	return s.refuseRewrite()
}

func (s RefusedSource) Create(context.Context, io.Writer, NewTask) (ref.Ref, string, error) {
	return ref.Ref{}, "", s.RefuseCreate()
}

func (s RefusedSource) Refuse(verb string) error {
	if s.noCLI != nil {
		return s.noCLI
	}

	return errors.New(s.why(verb) + "; see docs/driver-contract.md")
}

// RefuseWrite keeps a missing host CLI a plain error: the checkout is
// misconfigured, not a tracker capture should route around.
func (s RefusedSource) RefuseWrite(verb, unwritten string) error {
	if s.noCLI != nil {
		return fmt.Errorf("%w; %s", s.noCLI, unwritten)
	}

	return ui.Refuse(
		ui.ExitDeclined,
		"write it through the tracker's own adapter (project.md, Tracker)",
		"%s; %s",
		s.why(verb),
		unwritten,
	)
}

// RefuseCreate is exit 3 in every case, so capture creates the task through
// its own adapter.
func (s RefusedSource) RefuseCreate() error {
	return ui.Refuse(ui.ExitDeclined, "create it through the project's Create adapter (project.md, Tracker)",
		"%s", s.why(trackerdriver.VerbCreate))
}

// refuseRewrite never points at the tracker's own adapter, as RefuseWrite
// does: a write there would skip the preview and the callout.
func (s RefusedSource) refuseRewrite() error {
	if s.noCLI != nil {
		return fmt.Errorf("%w; %s", s.noCLI, UnwrittenNothing)
	}

	return ui.Refuse(ui.ExitDeclined, "post the text as a comment instead, with `"+edition.CLI()+" task comment`",
		"a %s tracker takes no rewrite of a task's text; %s", s.Target.Effective.TrackerKind, UnwrittenNothing)
}

// why is the refusal's one sentence for verb.
func (s RefusedSource) why(verb string) string {
	if s.noCLI != nil {
		return s.noCLI.Error()
	}

	head := "project.md declares a " + s.Target.Effective.TrackerKind.String() + " tracker, which has no host-issues fallback, and "
	if s.Driver == nil {
		return head + "no driver was found (looked for " + strings.Join(s.Target.DriverPaths(), ", ") + ")"
	}

	need := ""
	if n, ok := VerbNeeds[verb]; ok {
		need = ", which " + n
	}

	return head + "the driver at " + s.Driver.Path + " declines `" + verb + "`" + need
}

// VerbNeeds names what needs each verb, for the refusal when a driver
// declines it.
var VerbNeeds = map[string]string{
	trackerdriver.VerbRead:   "`f10 task read`, `f10 start` needs",
	trackerdriver.VerbBranch: "`f10 start` needs for a branch name past the bare id",
	trackerdriver.VerbURL:    "`f10 task open <id>` needs",
	trackerdriver.VerbIndex:  "`f10 task open` with no id needs",
	trackerdriver.VerbList:   "`f10 task open --print` and the board's next rows need",
	trackerdriver.VerbSearch: "`f10 task search` needs",
}

// UnwrittenNothing is a write's refusal when no write came before it.
const UnwrittenNothing = "nothing was written"

// ClosedState reads a tracker's state word as closed, in any case, the one
// place the word is compared.
func ClosedState(state string) bool { return strings.EqualFold(state, "closed") }
