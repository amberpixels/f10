package hostops

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/amberpixels/f10/cli/internal/facts"
	"github.com/amberpixels/f10/cli/internal/forge"
	"github.com/amberpixels/f10/cli/internal/target"
	"github.com/amberpixels/f10/cli/internal/tasktitle"
	"github.com/amberpixels/f10/cli/internal/trackerdriver"
	"github.com/amberpixels/f10/cli/internal/ui"
)

// A Host is the forge binding with the nouns only this command acts on; the
// reads standup and the board share live on forge.Host itself.
type Host struct {
	forge.Host

	Titles tasktitle.Template // tracker.title; zero leaves titles as the host holds them
	Prefix string             // the task id prefix titles are rendered and stripped with
	// Sizes are the labels that carry a size, lower-cased, each to its size.
	// OwnSizes says the project named them, so a missing one is not created
	Sizes    map[string]string
	OwnSizes bool
}

func NewHost(name, dir string) Host { return Host{Name: name, Dir: dir} }

// Relink puts child under parent, or with parent "" takes it out from under
// the parent it has.
func (h Host) Relink(ctx context.Context, parent, child string) error {
	if parent != "" {
		return h.LinkParent(ctx, parent, child)
	}

	return h.Unlink(ctx, child)
}

// SetAfter rewrites the issue body's After: line to name id, "" to drop it,
// and returns the id the line named before. A body that already says so is
// left alone.
func (h Host) SetAfter(ctx context.Context, number, id string) (string, error) {
	iss, err := h.Item(ctx, number)
	if err != nil {
		return "", err
	}

	was := AfterIn(iss.Body)

	body := WithAfter(iss.Body, id)
	if body == iss.Body {
		return was, nil
	}

	return was, h.EditIssue(ctx, number, forge.IssueEdit{Body: &body})
}

// FollowAfter makes GitHub's blocked-by link match the issue's After: line: it
// adds the link to base and takes off the one to old, the base the line
// named before. A link to any other issue is somebody's own and stays. The
// line is the record, so a failed link is a warning, and a host without
// such links warns nothing.
func (h Host) FollowAfter(ctx context.Context, warn io.Writer, number, base, old string) {
	if base == "" && old == "" {
		return
	}

	linked, err := h.BlockedBy(ctx, number)
	if errors.Is(err, forge.ErrUnsupported) {
		return
	}

	failed := func(what, to string, err error) {
		ui.Warnf(warn, "the After: line of %s was written, but %s %s failed: %v; set it by hand on the issue",
			h.taskID(number), what, h.taskID(to), err)
	}

	if err != nil {
		failed("reading its blocked-by links for", cmp.Or(base, old), err)

		return
	}

	if base != "" && !slices.Contains(linked, base) {
		if err := h.SetBlockedBy(ctx, number, base, true); err != nil {
			failed("marking it blocked by", base, err)
		}
	}

	if old != "" && old != base && slices.Contains(linked, old) {
		if err := h.SetBlockedBy(ctx, number, old, false); err != nil {
			failed("dropping its blocked-by link to", old, err)
		}
	}
}

func (h Host) In(dir string) Host {
	h.Host = h.At(dir)

	return h
}

// KindShown is the header item naming the kind a task's issue type or labels
// give. Fetch reads the kind from it, so no step keeps a list of its own.
// It is "" when they name none or kindOf is nil.
func KindShown(kindOf func(issueType string, labels []string) string, issueType string, labels []string) string {
	if kindOf == nil {
		return ""
	}

	if kind := kindOf(issueType, labels); kind != "" {
		return "kind: " + kind
	}

	return ""
}

func (h Host) IssueDoc(
	ctx context.Context,
	id, number string,
	staleAfter facts.StaleAfter,
	kindOf func(issueType string, labels []string) string,
) (string, forge.Issue, error) {
	// read beside the issue, so the fields add no time to a read. A failed
	// read leaves them out, since the task's text matters more
	type facts struct {
		fields string
		status forge.Issue
	}

	fields := make(chan facts, 1)

	go func() {
		var (
			values []forge.IssueFieldValue
			f      facts
		)

		if h.HasStatuses(ctx) {
			values, f.status, _ = h.IssueFacts(ctx, number)
		} else {
			values, _ = h.IssueFieldValues(ctx, number)
		}

		f.fields = fieldsLine(values)
		fields <- f
	}()

	iss, err := h.IssueWithComments(ctx, number)
	if err != nil {
		// the fields read ends before its caller does
		<-fields

		return "", forge.Issue{}, err
	}

	beside := <-fields
	iss.Status, iss.StatusKey, iss.StatusOpen = beside.status.Status, beside.status.StatusKey, beside.status.StatusOpen

	var b strings.Builder

	fmt.Fprintf(&b, "# %s: %s\n\n", id, h.Titles.Strip(iss.Title, id, number))

	// labels sit up top: fetch reads a task's kind from them, and its age
	// from the created date when stale_after is declared
	var created string
	if at := iss.CreatedAt; !at.IsZero() {
		created = "created " + at.UTC().Format(time.DateOnly)

		// the comparison is made here so fetch reads it, never works it out
		if StaleAt(at, staleAfter, time.Now()) {
			created += " (stale: older than " + staleAfter.String() + ")"
		}
	}

	meta := slices.DeleteFunc(
		[]string{
			iss.State, strings.Join(h.otherLabels(iss.Labels), ", "), KindShown(kindOf, iss.Type, iss.Labels),
			statusShown(iss), SizeShown(h.SizeOf(iss.Labels)), created, iss.URL,
		},
		func(s string) bool { return s == "" },
	)
	if len(meta) > 0 {
		fmt.Fprintf(&b, "%s\n\n", strings.Join(meta, " · "))
	}

	if beside.fields != "" {
		fmt.Fprintf(&b, "%s\n\n", beside.fields)
	}

	b.WriteString(strings.TrimSpace(iss.Body))
	b.WriteString("\n")

	for _, c := range iss.Comments {
		// an internal note is marked so its text is not repeated where the issue's public readers see it
		author := cmp.Or(c.Author, "comment")
		if c.Internal {
			author += " (internal)"
		}

		fmt.Fprintf(&b, "\n---\n\n**%s**\n\n%s\n", author, strings.TrimSpace(c.Body))
	}

	return b.String(), iss, nil
}

// IssueCreated is the issue's created date, zero when the host gives none.
func (h Host) IssueCreated(ctx context.Context, number string) (time.Time, error) {
	iss, err := h.Issue(ctx, number)

	return iss.CreatedAt, err
}

func (h Host) IssueURL(ctx context.Context, number string) (string, error) {
	iss, err := h.Issue(ctx, number)
	if err != nil {
		return "", err
	}

	if url := iss.URL; url != "" {
		return url, nil
	}

	return "", fmt.Errorf("%s returned no url for issue %s", h.Name, number)
}

// IssueTitle is the one field the default branch name carries.
func (h Host) IssueTitle(ctx context.Context, number string) (string, error) {
	iss, err := h.Issue(ctx, number)
	if err != nil {
		return "", err
	}

	if iss.Title == "" {
		return "", fmt.Errorf("%s returned no title for issue %s", h.Name, number)
	}

	return h.StripTitle(iss.Title, number), nil
}

func (h Host) ListIssues(
	ctx context.Context, query, prefix string, priorities map[string]string, limit int,
) ([]Row, error) {
	found, err := h.Issues(ctx, query, limit)
	if err != nil {
		return nil, err
	}

	return issueRows(h, found, prefix, priorities), nil
}

// ChangedIssues is the issues changed since a time, closed ones included,
// in ListIssues' rows. A repository with issue statuses is asked for each
// one's status, so a change reads in the words OpenIssues gives.
func (h Host) ChangedIssues(
	ctx context.Context, since time.Time, prefix string, priorities map[string]string, limit int,
) ([]Row, error) {
	if h.HasStatuses(ctx) {
		found, err := h.StatusedIssues(ctx, since, limit)
		if err == nil {
			return issueRows(h, found, prefix, priorities), nil
		}

		if !errors.Is(err, forge.ErrUnsupported) {
			return nil, err
		}
	}

	found, err := h.IssuesSince(ctx, since, limit)
	if err != nil {
		return nil, err
	}

	return issueRows(h, found, prefix, priorities), nil
}

// OpenIssues is every open issue, limit at most, in ListIssues' rows, each
// with its issue status and its parent where the host gives them. A host
// that gives neither answers its plain list.
func (h Host) OpenIssues(
	ctx context.Context, prefix string, priorities map[string]string, limit int,
) ([]Row, error) {
	found, err := h.StatusedIssues(ctx, time.Time{}, limit)
	if errors.Is(err, forge.ErrUnsupported) {
		found, err = h.Host.OpenIssues(ctx, limit)
	}

	if err != nil {
		return nil, err
	}

	return SettleLinks(issueRows(h, found, prefix, priorities), prefix, true), nil
}

// statusWord is the word a listed issue's status reads as. It is the issue
// status's name only for an open issue whose status is in an open category
// and cannot read as closed, and the state otherwise. So an open status a
// repository named "Resolved" never takes a task off the board.
func statusWord(iss forge.Issue) string {
	if iss.Status == "" || !iss.StatusOpen || forge.Status(iss.State) != forge.Open || forge.ClosedWord(iss.Status) {
		return iss.State
	}

	return iss.Status
}

// statusShown is the header item naming an issue's own status, "" where it
// has none or its state is the word to trust.
func statusShown(iss forge.Issue) string {
	if word := statusWord(iss); word != iss.State {
		return statusKey + ": " + word
	}

	return ""
}

func issueRows(h Host, found []forge.Issue, prefix string, priorities map[string]string) []Row {
	rows := make([]Row, 0, len(found))
	for _, iss := range found {
		id := iss.Number
		if prefix != "" {
			id = prefix + "-" + id
		}

		r := Row{
			ID:       id,
			Title:    h.Titles.Strip(iss.Title, id, iss.Number),
			Status:   statusWord(iss),
			URL:      iss.URL,
			Priority: priorityOf(iss.Labels, priorities),
			Size:     h.SizeOf(iss.Labels),
			After:    AfterIn(iss.Body),
			Created:  iss.CreatedAt,
			Parent:   iss.Parent,
		}

		if r.Status == iss.Status {
			r.StatusKey = iss.StatusKey
		}

		if len(iss.Assignees) > 0 {
			r.Assignee = iss.Assignees[0]
		}

		rows = append(rows, r)
	}

	return rows
}

// MergeMethod is the declared method, else the one the repo allows; a
// GitHub repo allowing several gets squash with a note, since a
// history-rewriting default is not silent.
func (h Host) MergeMethod(ctx context.Context, declared string) (string, string, error) {
	if declared != "" {
		return h.MethodFor(declared), "", nil
	}

	// no repo to ask: squash, the method a branch landed here takes by default
	if h.Local {
		return "--squash", "merged with --squash: project.md declares no merge method; " +
			"declare `merge method: squash` (or merge, rebase) under Hosting & PR to settle it", nil
	}

	allowed, err := h.MergeMethods(ctx)
	if err != nil {
		return "", "", err
	}

	if len(allowed) == 1 {
		return allowed[0], "", nil
	}

	return "--squash", "merged with --squash: project.md declares no merge method and the repo allows several; " +
		"declare `merge method: squash` (or merge, rebase) under Hosting & PR to settle it", nil
}

// PickupOf reads the request through f10 pr, which reads one in any state on
// either host, so the prompt is the same text on GitHub and GitLab.
func (h Host) PickupOf(number string, p forge.PR) *Pickup {
	pick := &Pickup{
		Number: number,
		URL:    p.URL,
		Branch: p.Head,
		View:   "pr view --comments " + number,
		Diff:   "pr diff " + number,
	}

	switch p.Status {
	case forge.Merged:
		pick.SHA, pick.State = p.Landed, landedState(p)
	case forge.Closed:
		pick.SHA, pick.State = p.HeadSHA, landedState(p)
		pick.HeadRef = h.HeadRef(number)
	}

	return pick
}

// PullRows is the first page of open requests, newest first.
func (h Host) PullRows(ctx context.Context) ([]Row, error) {
	found, err := h.OpenPRs(ctx, 30)
	if err != nil {
		return nil, err
	}

	rows := make([]Row, 0, len(found))
	for _, p := range found {
		rows = append(rows, Row{ID: h.Sigil() + strconv.Itoa(p.Number), Title: p.Title, Status: p.Status, URL: p.URL})
	}

	return rows, nil
}

func (h Host) PRURL(ctx context.Context, number string) (string, error) {
	p, err := h.PR(ctx, number)
	if err != nil {
		return "", err
	}

	if p.URL == "" {
		return "", fmt.Errorf("%s returned no url for %s%s", h.Name, h.Sigil(), number)
	}

	return p.URL, nil
}

// OpenPull opens the request and reads the url back from the host, since neither CLI prints it in
// a form worth parsing.
func (h Host) OpenPull(ctx context.Context, n forge.NewPull) (string, error) {
	if err := h.CreatePull(ctx, n); err != nil {
		return "", err
	}

	p, err := h.PR(ctx, n.Head)
	if err != nil {
		return "", fmt.Errorf("opened, but reading it back failed: %w", err)
	}

	return p.URL, nil
}

// Tracker names the host's issues in a dropped property's warning.
func (h Host) Tracker() string {
	if h.Name == "glab" {
		return "a GitLab issue"
	}

	return "a GitHub issue"
}

// Update: on GitHub a `--set` key names an issue field, which is resolved
// before anything is written and written last. On GitLab the keys
// GitLabFields maps go in the issue's one update. A key that names no field
// is dropped with a warning. So is an epic on GitLab, with a warning that
// names glab's update, which has no flag for it. An update of nothing else
// writes nothing. On GitHub a kind is filed as the issue type where the
// repository has one of its name, in place of its label. Filed as a label,
// it takes off a type that names another kind, which a read would put first.
// `--status` takes a GitHub repository's issue status name, looked up before
// anything is written, else open or closed. The labels of every other
// priority level come off, so the issue carries one. An assignee replaces
// the issue's, as glab's flag does. A title renamed by hand gets its prefix
// back. An update that carries only a status or `--set` is the exception:
// the status moments write nothing else, so they neither read the issue nor
// rename it.
func (h Host) Update(ctx context.Context, warn io.Writer, number string, p Props, priorities map[string]string) error {
	gl, set, err := h.GitLabFields(p)
	if err != nil {
		return err
	}

	epic := gl.Epic
	gl.Epic = ""

	var fields FieldWrites

	// read only for --set, so a status left alone still reads nothing
	if len(set) > 0 {
		list, err := h.Fields(ctx)
		if err != nil {
			return err
		}

		if fields, err = ResolveFields(set, list, false); err != nil {
			return err
		}
	}

	p.Set = nil

	// GitLab's milestone rides in gl, and gh's stays for the issue's edit
	if h.GitLab() {
		p.Milestone = ""
	}

	issueType := h.FileKind(ctx, &p)
	// a kind that became no type may still have another kind's type to take off
	retype := issueType == "" && p.Kind != "" && h.HasIssueTypes(ctx)

	// settled once the pairs are resolved: a known key is a write
	nothing := p.Empty() && len(fields.Writes) == 0 && gl.Empty() && issueType == "" && !retype

	still := "the task was still updated"
	if nothing {
		still = "the update set nothing else, so nothing was written"
	}

	// GitLab has the field, so the warning names what lacks it
	if epic != "" {
		WarnDropped(warn, "glab's issue update", "--set", "epic="+epic, still)
	}

	h.WarnFieldDrops(warn, fields, still)

	if nothing {
		return nil
	}

	state := ""

	var native *forge.PlanningStatus

	// a status the repository names wins over the open and closed aliases,
	// so Done moves the issue to Done rather than only closing it
	if p.Status != "" {
		s, err := h.Status(ctx, p.Status)

		switch {
		case err == nil:
			native = &s
		case slices.Contains([]string{"open", "opened", "reopen", "reopened"}, strings.ToLower(p.Status)):
			state = "reopen"
		case slices.Contains([]string{"closed", "close", "done"}, strings.ToLower(p.Status)):
			state = "close"
		case slices.Contains([]string{"not planned", "not_planned"}, strings.ToLower(p.Status)):
			state = stateNotPlanned
		default:
			return err
		}
	}

	if len(p.Labels) == 0 && p.Priority == "" && p.Assignee == "" && p.Milestone == "" && gl.Empty() &&
		issueType == "" && !retype {
		if err := h.setStatus(ctx, number, native, state); err != nil {
			return err
		}

		return h.setFields(ctx, number, fields)
	}

	iss, err := h.Issue(ctx, number)
	if err != nil {
		return err
	}

	title := h.retitled(iss.Title, number)

	add, remove := slices.Clone(p.Labels), []string(nil)

	if p.Priority != "" {
		label := PriorityLabel(p.Priority, priorities)
		if label == "" {
			return fmt.Errorf("priority %s: tracker.priority in project.md maps no label to it", p.Priority)
		}

		add = append(add, label)

		for _, name := range iss.Labels {
			if level, ok := priorities[strings.ToLower(name)]; ok && level != p.Priority {
				remove = append(remove, name)
			}
		}
	}

	edit := forge.IssueEdit{
		Title: title, AddLabels: add, RemoveLabels: remove, Assignee: p.Assignee, Current: iss.Assignees,
		Type: issueType, Milestone: p.Milestone,
		RemoveType: retype && facts.BuiltinKindOf(iss.Type, nil) != "",
		Fields:     gl,
	}
	if err := h.EditIssue(ctx, number, edit); err != nil {
		return err
	}

	h.WarnUntaken(ctx, warn, number, gl, still)

	if err := h.setStatus(ctx, number, native, state); err != nil {
		return err
	}

	return h.setFields(ctx, number, fields)
}

// FileKind is the issue type p's kind is filed as, "" for none. With a type
// the kind's built-in labels come out of p, since the type stands for them.
// A repository with no type of that name, a host without types and a lookup
// that failed all leave the labels in, as before types existed.
func (h Host) FileKind(ctx context.Context, p *Props) string {
	if p.Kind == "" {
		return ""
	}

	types, err := h.IssueTypes(ctx)
	if err != nil {
		return ""
	}

	i := slices.IndexFunc(types, func(name string) bool { return strings.EqualFold(name, p.Kind) })
	if i < 0 {
		return ""
	}

	p.Labels = slices.DeleteFunc(slices.Clone(p.Labels), func(l string) bool {
		return slices.Contains(p.KindLabels, l)
	})
	if len(p.Labels) == 0 {
		p.Labels = nil
	}

	return types[i]
}

// HasIssueTypes reports issue types on this host. A failed read counts as none.
func (h Host) HasIssueTypes(ctx context.Context) bool {
	_, err := h.IssueTypes(ctx)

	return err == nil
}

// typeCache holds each repository's issue types for statusTTL, as
// statusCache does its statuses.
var typeCache sync.Map // "name dir repo" -> typeList

type typeList struct {
	names []string
	err   error
	at    time.Time
}

// IssueTypes is the repository's enabled issue types, reused for statusTTL.
// It is ErrUnsupported where the host has none.
func (h Host) IssueTypes(ctx context.Context) ([]string, error) {
	key := h.Name + " " + h.Dir + " " + h.Repo
	if got, ok := typeCache.Load(key); ok {
		if cached, ok := got.(typeList); ok && time.Since(cached.at) < statusTTL {
			return cached.names, cached.err
		}
	}

	names, err := h.Host.IssueTypes(ctx)
	if err != nil && !errors.Is(err, forge.ErrUnsupported) {
		return nil, err // a failed read is not cached: the next call may get through
	}

	typeCache.Store(key, typeList{names, err, time.Now()})

	return names, err
}

// statusCache holds each repository's issue statuses for statusTTL, since
// one finish moves several members, while the daemon outlives any one list.
var statusCache sync.Map // "name dir repo" -> statusList

// statusTTL is how long a read list, or a host without statuses, is reused.
var statusTTL = 10 * time.Minute

// ForgetStatuses empties the status, type and gh version caches, so each
// test reads its own.
func ForgetStatuses() {
	statusCache.Clear()
	typeCache.Clear()
	forge.ForgetVersions()
}

type statusList struct {
	list []forge.PlanningStatus
	err  error
	at   time.Time
}

// Statuses is the repository's issue statuses, reused for statusTTL. It is
// ErrUnsupported where the host has none.
func (h Host) Statuses(ctx context.Context) ([]forge.PlanningStatus, error) {
	key := h.Name + " " + h.Dir + " " + h.Repo
	if got, ok := statusCache.Load(key); ok {
		if cached, ok := got.(statusList); ok && time.Since(cached.at) < statusTTL {
			return cached.list, cached.err
		}
	}

	list, err := h.PlanningStatuses(ctx)
	if err != nil && !errors.Is(err, forge.ErrUnsupported) {
		return nil, err // a failed read is not cached: the next call may get through
	}

	statusCache.Store(key, statusList{list, err, time.Now()})

	return list, err
}

// HasStatuses reports issue statuses on this host. A failed read counts as
// none. A caller that must tell the two apart reads Statuses itself.
func (h Host) HasStatuses(ctx context.Context) bool {
	_, err := h.Statuses(ctx)

	return err == nil
}

// Status finds the issue status named name, ignoring case.
func (h Host) Status(ctx context.Context, name string) (forge.PlanningStatus, error) {
	list, err := h.Statuses(ctx)
	if errors.Is(err, forge.ErrUnsupported) {
		return forge.PlanningStatus{}, fmt.Errorf("status %q: %s issues are open or closed", name, h.Name)
	}

	if err != nil {
		return forge.PlanningStatus{}, fmt.Errorf("reading the issue statuses: %w", err)
	}

	names := make([]string, 0, len(list))

	for _, s := range list {
		if strings.EqualFold(s.Name, strings.TrimSpace(name)) {
			return s, nil
		}

		names = append(names, s.Name)
	}

	return forge.PlanningStatus{}, fmt.Errorf("status %q: this repository's issue statuses are %s",
		name, strings.Join(names, ", "))
}

func (h Host) TitleChanges(ctx context.Context, number string) ([]titleChange, error) {
	var found []forge.Issue

	if number != "" {
		iss, err := h.Issue(ctx, number)
		if err != nil {
			return nil, err
		}

		found = []forge.Issue{iss}
	} else {
		all, err := h.AllIssues(ctx)
		if err != nil {
			return nil, err
		}

		found = all
	}

	var changes []titleChange

	for _, iss := range found {
		n := iss.Number
		if to := h.retitled(iss.Title, n); to != "" {
			changes = append(changes, titleChange{ID: h.taskID(n), Number: n, From: iss.Title, To: to})
		}
	}

	return changes, nil
}

func (h Host) SetTitle(ctx context.Context, number, title string) error {
	return h.EditIssue(ctx, number, forge.IssueEdit{Title: title})
}

// StripTitle is raw with the prefix the title template wrote taken off.
func (h Host) StripTitle(raw, number string) string {
	return h.Titles.Strip(raw, h.taskID(number), number)
}

func (h Host) taskID(number string) string {
	if h.Prefix == "" {
		return number
	}

	return h.Prefix + "-" + number
}

// setStatus writes the status Update resolved: the repository's own, else
// reopen or close, else nothing.
func (h Host) setStatus(ctx context.Context, number string, native *forge.PlanningStatus, state string) error {
	if native != nil {
		return h.SetIssueStatus(ctx, number, *native)
	}

	if state == stateNotPlanned {
		return h.CloseIssueNotPlanned(ctx, number)
	}

	if state != "" {
		return h.SetIssueOpen(ctx, number, state == "reopen")
	}

	return nil
}

// stateNotPlanned closes an issue with no status list as not planned, since a
// bare close reads as completed.
const stateNotPlanned = "not planned"

func (h Host) retitled(raw, number string) string {
	id := h.taskID(number)
	if raw == "" || h.Titles.Applied(raw, id, number) {
		return ""
	}

	return h.Titles.Render(id, number, h.Titles.Strip(raw, id, number))
}

// StaleAt is task read's stale mark and task stale's age check in one place,
// so the two never disagree; an undeclared or bad stale_after is never stale.
func StaleAt(created time.Time, staleAfter facts.StaleAfter, now time.Time) bool {
	return staleAfter.Stale(created, now)
}

// IssuePage is the first page `task open --print` and `task search` show.
const IssuePage = 30

// PriorityOf is a task's priority: the tracker's own word for it, in the
// contract's vocabulary where it is in it, else the one its labels map to.
func PriorityOf(h Header, priorities map[string]string) string {
	if rank, ok := trackerdriver.PriorityRank(h.Priority); ok {
		return trackerdriver.Priorities[rank]
	}

	return cmp.Or(h.Priority, priorityOf(h.Labels, priorities))
}

// priorityOf is the most urgent level the issue's labels map to, or "" when
// none does. Labels compare case-insensitively, as the hosts treat them.
func priorityOf(names []string, priorities map[string]string) string {
	best, level := len(trackerdriver.Priorities), ""

	for _, name := range names {
		if rank, ok := trackerdriver.PriorityRank(priorities[strings.ToLower(name)]); ok && rank < best {
			best, level = rank, trackerdriver.Priorities[rank]
		}
	}

	return level
}

// OptionalHostOf is the host, or nil for a checkout with no host CLI: a
// reader that works without one skips it rather than failing.
func OptionalHostOf(t *target.Target) *Host {
	h, err := HostOf(t)
	if err != nil {
		return nil
	}

	return &h
}

// HostOf is the CLI the probe settled on; a wrong guess opens the wrong site,
// so "unknown" refuses rather than picking.
func HostOf(t *target.Target) (Host, error) {
	switch t.Probes.CLI.Value {
	case "gh", "glab":
		h := NewHost(t.Probes.CLI.Value, t.Dir)
		if t.Effective != nil {
			h.Titles, h.Prefix = t.Effective.TitleTemplate, t.Effective.IDPrefix
			h.Sizes, h.OwnSizes = t.Effective.SizeLabels, t.Effective.SizeDeclared
		}

		return h, nil
	default:
		return Host{}, errors.New("no host CLI for this checkout: " + t.Probes.CLI.Evidence)
	}
}

// LandingHostOf is HostOf, or for a checkout with no origin remote a local
// host whose reads all answer not found, so finish lands every branch here.
// Only start and finish take it: the commands that act on the host's
// requests and issues keep HostOf's refusal.
func LandingHostOf(t *target.Target) (Host, error) {
	h, err := HostOf(t)
	if err == nil || !t.Probes.LocalOnly() {
		return h, err
	}

	h = NewHost("", t.Dir)
	h.Local = true

	if t.Effective != nil {
		h.Titles, h.Prefix = t.Effective.TitleTemplate, t.Effective.IDPrefix
	}

	return h, nil
}
