package tasksource

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"go.yaml.in/yaml/v3"

	"github.com/amberpixels/f10/cli/internal/archive"
	"github.com/amberpixels/f10/cli/internal/facts"
	"github.com/amberpixels/f10/cli/internal/flock"
	"github.com/amberpixels/f10/cli/internal/fsx"
	"github.com/amberpixels/f10/cli/internal/hostops"
	"github.com/amberpixels/f10/cli/internal/layout"
	"github.com/amberpixels/f10/cli/internal/ledger"
	"github.com/amberpixels/f10/cli/internal/ref"
	"github.com/amberpixels/f10/cli/internal/target"
	"github.com/amberpixels/f10/cli/internal/taskid"
	"github.com/amberpixels/f10/cli/internal/textx"
	"github.com/amberpixels/f10/cli/internal/trackerdriver"
	"github.com/amberpixels/f10/cli/internal/transient"
)

// FilesSource keeps each task as `<number>-<slug>.md` in one directory. A
// file holds optional YAML frontmatter for its properties, then `# <title>`
// and the body with its Parent: and After: lines, then `## Comments`.
type FilesSource struct {
	t        *target.Target
	dir      string
	lockPath string // the file its writes are serialised on
	// mark is the letter before the number in an id, "T" for the transient
	// store. With it, no transient id reads as a tracker's.
	mark string
	// archive is a second directory a lookup by id reads, and a new number
	// counts past, so an archived task still answers and its id is never
	// reused. It is "" for the files tracker.
	archive string
}

// NewFilesSource is the files tracker of t, its directory resolved by facts.
func NewFilesSource(t *target.Target) FilesSource {
	return FilesSource{t: t, dir: t.Effective.TasksDir, lockPath: t.Layout.StorageRoot.TasksLock()}
}

// transientMark is the letter a transient id carries before its counter.
const transientMark = "T"

// TransientSource is the store of tasks no tracker knows, under the
// storage root of t.
func TransientSource(t *target.Target) FilesSource {
	root := t.Layout.StorageRoot

	return FilesSource{
		t: t, dir: transient.Dir(root), lockPath: root.TransientLock(),
		mark: transientMark, archive: transient.Archive(root),
	}
}

// CommentsHead is the line a task file's comments start at.
const CommentsHead = "## Comments"

const (
	filesOpen     = "open"
	parentKey     = "Parent"
	kindKey       = "Kind"
	filesLockWait = 10 * time.Second
	filesSlugMax  = 40
	filesDigits   = 3 // a file name's number width when no file sets a wider one
)

var taskFileRE = regexp.MustCompile(`^(\d+)(?:-[^/]*)?\.md$`)

// A taskFile is one task's file, split into its frontmatter and body.
type taskFile struct {
	path   string
	number string     // the file name's leading digits, as written
	err    error      // why the file did not parse, so listings skip it
	meta   *yaml.Node // the frontmatter's mapping; nil when the file has none
	body   string     // everything below the frontmatter, `# <title>` first
}

func splitLabels(s string) []string {
	var out []string

	for part := range strings.SplitSeq(s, ",") {
		if part = strings.TrimSpace(part); part != "" {
			out = append(out, part)
		}
	}

	return out
}

// numberValue compares numbers by value, so `3`, `003` and `ABC-3` name one
// file. Its ok is false for a token with no digits.
func numberValue(number string) (int, bool) {
	number = strings.TrimPrefix(number[strings.LastIndexByte(number, '-')+1:], "#")
	// a transient's number carries its mark, which no file name does
	number = strings.TrimPrefix(strings.TrimPrefix(number, transientMark), "t")

	n, err := strconv.Atoi(number)

	return n, err == nil && n >= 0
}

func readTaskFile(path, number string) (taskFile, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return taskFile{}, fmt.Errorf("reading task: %w", err)
	}

	f := taskFile{path: path, number: number}

	block, body, ok := layout.SplitFrontmatter(data)
	if !ok {
		f.body = string(data)

		return f, nil
	}

	f.body = string(body)

	var doc yaml.Node
	if err := yaml.Unmarshal(block, &doc); err != nil {
		return taskFile{}, fmt.Errorf("%s: frontmatter: %w", path, err)
	}

	switch {
	case len(doc.Content) == 0:
		f.meta = &yaml.Node{Kind: yaml.MappingNode}
	case doc.Content[0].Kind == yaml.MappingNode:
		f.meta = doc.Content[0]
	default:
		return taskFile{}, fmt.Errorf("%s: frontmatter is not a map of properties", path)
	}

	return f, nil
}

func metaValue(meta *yaml.Node, key string) *yaml.Node {
	if meta == nil {
		return nil
	}

	for i := 0; i+1 < len(meta.Content); i += 2 {
		if meta.Content[i].Value == key {
			return meta.Content[i+1]
		}
	}

	return nil
}

func scalar(v string) *yaml.Node { return &yaml.Node{Kind: yaml.ScalarNode, Value: v} }

func list(items []string) *yaml.Node {
	n := &yaml.Node{Kind: yaml.SequenceNode, Style: yaml.FlowStyle}
	for _, it := range items {
		n.Content = append(n.Content, scalar(it))
	}

	return n
}

//nolint:lostfield // a lookup by id, not a conversion
func (s FilesSource) Read(_ context.Context, r ref.Ref) (string, ledger.TaskRef, error) {
	f, err := s.find(r)
	if err != nil {
		return "", ledger.TaskRef{}, err
	}

	id := s.idOf(f.number)

	var created string
	if at := f.created(); !at.IsZero() {
		created = "created " + at.UTC().Format(time.DateOnly)
		if hostops.StaleAt(at, s.t.Effective.StaleAfter, time.Now()) {
			created += " (stale: older than " + s.t.Effective.StaleAfter.String() + ")"
		}
	}

	kind := hostops.KindShown(s.t.Effective.KindOf, "", f.labels())
	if k := f.kind(); k != "" {
		kind = "kind: " + k
	}

	var milestone string
	if m := f.get("milestone"); m != "" {
		milestone = "milestone: " + m
	}

	meta := slices.DeleteFunc(
		[]string{
			strings.ToUpper(f.status()),
			strings.Join(f.labels(), ", "),
			kind,
			milestone,
			hostops.PriorityShown(f.get("priority")),
			hostops.SizeShown(f.size()),
			created,
			f.url(),
		},
		func(v string) bool { return v == "" },
	)

	doc := fmt.Sprintf("# %s: %s\n\n%s\n\n%s\n", id, f.title(), strings.Join(meta, " · "), f.text())

	return doc, ledger.TaskRef{ID: id, Title: f.title()}, nil
}

//nolint:lostfield // a lookup by id, not a conversion
func (s FilesSource) Ref(_ context.Context, r ref.Ref) (ledger.TaskRef, error) {
	f, err := s.find(r)
	if err != nil {
		return ledger.TaskRef{}, err
	}

	if f.title() == "" {
		return ledger.TaskRef{}, fmt.Errorf("%s has no `# <title>` line", f.path)
	}

	return ledger.TaskRef{ID: s.idOf(f.number), Title: f.title(), Closed: s.closed(f)}, nil
}

func (s FilesSource) Info(_ context.Context, r ref.Ref) (TaskInfo, error) {
	f, err := s.find(r)
	if err != nil {
		return TaskInfo{}, err
	}

	return TaskInfo{
		Body:   f.text(),
		Closed: s.closed(f),
		Stated: true,
		Labels: f.labels(),
		Kind:   f.kind(),
		Size:   f.size(),
	}, nil
}

func (s FilesSource) URL(_ context.Context, r ref.Ref) (string, error) {
	f, err := s.find(r)

	return f.url(), err
}

func (s FilesSource) Index(context.Context) (string, error) { return "file://" + s.dir, nil }

// List is the open tasks in number order, at most limit when it is positive.
func (s FilesSource) List(_ context.Context, limit int) ([]hostops.Row, error) {
	return s.rows(limit, func(taskFile) bool { return true })
}

// Search is List's rows whose title or body holds query, in any case.
func (s FilesSource) Search(_ context.Context, query string) ([]hostops.Row, error) {
	q := strings.ToLower(strings.TrimSpace(query))

	return s.rows(hostops.IssuePage, func(f taskFile) bool {
		return strings.Contains(strings.ToLower(f.body), q)
	})
}

func (s FilesSource) Children(_ context.Context, r ref.Ref) ([]RawChild, error) {
	want, ok := numberValue(r.Number)
	if !ok || !s.owns(r.ID) {
		return nil, fmt.Errorf("%s is not a task number of the files tracker", r.ID)
	}

	files, err := s.all()
	if err != nil {
		return nil, err
	}

	raw := []RawChild{}

	for _, f := range files {
		parent := hostops.KeyIn(f.fields(), parentKey)
		if n, ok := numberValue(parent); f.err != nil || !ok || parent == "" || n != want || !s.owns(parent) {
			continue
		}

		raw = append(raw, RawChild{
			ID:     s.idOf(f.number),
			Title:  f.title(),
			State:  s.state(f),
			Labels: f.labels(),
			Kind:   f.kind(),
			After:  hostops.AfterIn(f.fields()),
			Body:   f.text(),
			Stated: true,
		})
	}

	return raw, nil
}

func (s FilesSource) Parent(_ context.Context, r ref.Ref) (string, error) {
	f, err := s.find(r)
	if err != nil {
		return "", err
	}

	return hostops.KeyIn(f.fields(), parentKey), nil
}

func (s FilesSource) Created(_ context.Context, r ref.Ref) (time.Time, error) {
	f, err := s.find(r)

	return f.created(), err
}

func (s FilesSource) Title(_ context.Context, r ref.Ref) (string, error) {
	f, err := s.find(r)

	return f.title(), err
}

// Comment appends under `## Comments`, opening the section when the file
// has none, each comment headed by when it was written.
func (s FilesSource) Comment(_ context.Context, _ io.Writer, r ref.Ref, body string) (string, error) {
	f, err := s.edit(r, func(f *taskFile) error {
		text := strings.TrimRight(f.body, "\n")
		if !slices.Contains(strings.Split(text, "\n"), CommentsHead) {
			text += "\n\n" + CommentsHead
		}

		f.body = text + "\n\n### " + time.Now().UTC().Format(time.RFC3339) + "\n\n" + strings.TrimSpace(body) + "\n"

		return nil
	})

	return f.url(), err
}

// Update writes a kind alone too: Props.Empty leaves the kind out, and here
// it is a key of its own.
func (s FilesSource) Update(_ context.Context, _ io.Writer, r ref.Ref, p hostops.Props) error {
	if p.Empty() && p.Kind == "" {
		return nil
	}

	_, err := s.edit(r, func(f *taskFile) error { return f.apply(p) })

	return err
}

// Relink names the parent number on the Parent: line. An empty one drops it.
func (s FilesSource) Relink(_ context.Context, _ io.Writer, r ref.Ref, parent, _ string) error {
	id := ""
	if parent != "" {
		id = s.idOf(parent)
	}

	_, err := s.edit(r, func(f *taskFile) error {
		f.setLine(parentKey, id)

		return nil
	})

	return err
}

func (s FilesSource) SetAfter(_ context.Context, _ io.Writer, r, base ref.Ref) error {
	_, err := s.edit(r, func(f *taskFile) error {
		f.setLine("After", base.ID)

		return nil
	})

	return err
}

func (s FilesSource) Body(_ context.Context, r ref.Ref) (TaskBody, error) {
	f, err := s.find(r)

	return TaskBody{Text: f.description(), Plain: true, Local: s.mark != ""}, err
}

func (s FilesSource) SetBody(_ context.Context, r ref.Ref, was, body string) error {
	_, err := s.edit(r, func(f *taskFile) error {
		if f.description() != was {
			return ErrBodyChanged
		}

		title, _, _ := strings.Cut(f.body, "\n")
		_, tail := f.split()

		f.body = title + "\n\n" + strings.TrimSpace(body) + "\n"
		if tail != "" {
			f.body += "\n" + tail
		}

		return nil
	})

	return err
}

// Create takes the next number under the lock. The file name pads it to the
// widest existing name, at least three digits. The id is never padded.
func (s FilesSource) Create(ctx context.Context, _ io.Writer, nt NewTask) (ref.Ref, string, error) {
	title := hostops.TaskTitle(nt.Doc)
	if title == "" {
		return ref.Ref{}, "", errors.New("a task starts with `# <title>`; nothing was created")
	}

	f := taskFile{body: strings.TrimRight(nt.Doc, "\n") + "\n"}
	if err := f.apply(nt.Props); err != nil {
		return ref.Ref{}, "", err
	}

	if f.get("status") == "" {
		f.set("status", scalar(filesOpen))
	}

	f.set("created", scalar(time.Now().UTC().Format(time.RFC3339)))

	if nt.Parent.Number != "" {
		f.body = hostops.WithKey(f.body, parentKey, s.idOf(nt.Parent.Number))
	}

	s.exclude(ctx)

	if err := os.MkdirAll(s.dir, 0o750); err != nil {
		return ref.Ref{}, "", fmt.Errorf("creating the task directory: %w", err)
	}

	unlock, err := s.lock()
	if err != nil {
		return ref.Ref{}, "", err
	}
	defer unlock()

	files, err := s.all()
	if err != nil {
		return ref.Ref{}, "", err
	}

	archived, err := s.readDir(s.archive)
	if err != nil {
		return ref.Ref{}, "", err
	}

	last, width := 0, filesDigits
	for _, existing := range append(files, archived...) {
		n, _ := numberValue(existing.number)
		last = max(last, n)
		width = max(width, len(existing.number))
	}

	f.number = fmt.Sprintf("%0*d", width, last+1)

	name := f.number + ".md"
	if slug := textx.Slug(title, filesSlugMax); slug != "" {
		name = f.number + "-" + slug + ".md"
	}

	f.path = filepath.Join(s.dir, name)

	// O_EXCL: a writer that skipped the lock still never overwrites a task
	out, err := os.OpenFile(f.path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return ref.Ref{}, "", fmt.Errorf("creating task: %w", err)
	}

	if _, err := out.Write(f.render()); err != nil {
		_ = out.Close()

		return ref.Ref{}, "", fmt.Errorf("creating task: %w\n%s", err, MayExist)
	}

	if err := out.Close(); err != nil {
		return ref.Ref{}, "", fmt.Errorf("creating task: %w\n%s", err, MayExist)
	}

	id := s.idOf(f.number)

	return ref.Ref{ID: id, Number: s.numberOf(f.number), Origin: ref.OriginExplicit}, "", nil
}

// owns reports an id of this store's form, so a transient's number never
// names a files tracker's task, nor the other way round.
func (s FilesSource) owns(id string) bool { return taskid.IsTransient(id) == (s.mark != "") }

// numberOf is a file's number as a reference carries it: unpadded and
// marked for the transient store, as written for the files tracker.
func (s FilesSource) numberOf(number string) string {
	if s.mark == "" {
		return number
	}

	n, _ := numberValue(number)

	return s.mark + strconv.Itoa(n)
}

func (s FilesSource) closed(f taskFile) bool {
	st := f.status()

	return ClosedState(st) || st == transient.StatusExpired ||
		(s.finished() != "" && strings.EqualFold(st, s.finished()))
}

func (s FilesSource) finished() string { return s.t.Effective.TrackerStatus["finished"] }

func (s FilesSource) state(f taskFile) string {
	if s.closed(f) {
		return "closed"
	}

	return filesOpen
}

// idOf is a file's number in the project's id format, unpadded, because a
// typed `4` parses to `ABC-4`, and one task must have one id.
func (s FilesSource) idOf(number string) string {
	if n, ok := numberValue(number); ok {
		number = s.mark + strconv.Itoa(n)
	}

	if p := s.t.Effective.IDPrefix; p != "" {
		return p + "-" + number
	}

	return number
}

// all is every task file in number order. A missing directory has none.
func (s FilesSource) all() ([]taskFile, error) {
	if s.dir == "" {
		return nil, errors.New("the files tracker has no task directory")
	}

	return s.readDir(s.dir)
}

// readDir is every task file of dir in number order. An empty or missing
// directory has none.
func (s FilesSource) readDir(dir string) ([]taskFile, error) {
	if dir == "" {
		return nil, nil
	}

	entries, err := os.ReadDir(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}

	if err != nil {
		return nil, fmt.Errorf("reading tasks: %w", err)
	}

	var out []taskFile

	for _, e := range entries {
		m := taskFileRE.FindStringSubmatch(e.Name())
		if e.IsDir() || m == nil {
			continue
		}

		// a file that does not parse fails only a verb that names it
		f, err := readTaskFile(filepath.Join(dir, e.Name()), m[1])
		if err != nil {
			f = taskFile{path: filepath.Join(dir, e.Name()), number: m[1], err: err}
		}

		out = append(out, f)
	}

	slices.SortStableFunc(out, func(a, b taskFile) int {
		x, _ := numberValue(a.number)
		y, _ := numberValue(b.number)

		return cmp.Compare(x, y)
	})

	return out, nil
}

// find is the one file whose number equals r's.
func (s FilesSource) find(r ref.Ref) (taskFile, error) {
	want, ok := numberValue(r.Number)
	if !ok || !s.owns(cmp.Or(r.ID, r.Number)) {
		return taskFile{}, fmt.Errorf("%s is not a task number of the files tracker", r.ID)
	}

	files, err := s.all()
	if err != nil {
		return taskFile{}, err
	}

	var hits []taskFile

	for _, f := range files {
		if n, _ := numberValue(f.number); n == want {
			hits = append(hits, f)
		}
	}

	if len(hits) == 0 {
		archived, err := s.readDir(s.archive)
		if err != nil {
			return taskFile{}, err
		}

		for _, f := range archived {
			if n, _ := numberValue(f.number); n == want {
				hits = append(hits, f)
			}
		}
	}

	switch len(hits) {
	case 0:
		return taskFile{}, fmt.Errorf("%w %s in %s", ErrNoTask, r.ID, s.dir)
	case 1:
		return hits[0], hits[0].err
	default:
		return taskFile{}, fmt.Errorf("task %s is two files, %s and %s: renumber one",
			r.ID, filepath.Base(hits[0].path), filepath.Base(hits[1].path))
	}
}

// edit rewrites r's file under the directory's lock, so two writers never
// drop each other's change.
func (s FilesSource) edit(r ref.Ref, change func(*taskFile) error) (taskFile, error) {
	unlock, err := s.lock()
	if err != nil {
		return taskFile{}, err
	}
	defer unlock()

	f, err := s.find(r)
	if err != nil {
		return taskFile{}, err
	}

	if err := change(&f); err != nil {
		return taskFile{}, err
	}

	return f, fsx.WriteFile(f.path, f.render(), 0o600)
}

func (s FilesSource) lock() (func(), error) {
	return flock.Wait(s.lockPath, filesLockWait)
}

func (s FilesSource) row(f taskFile) hostops.Row {
	return hostops.Row{
		ID:       s.idOf(f.number),
		Title:    f.title(),
		Status:   f.status(),
		Priority: f.get("priority"),
		Size:     f.size(),
		After:    hostops.AfterIn(f.fields()),
		Body:     f.text(),
		Assignee: f.get("assignee"),
		Created:  f.created(),
	}
}

func (s FilesSource) rows(limit int, keep func(taskFile) bool) ([]hostops.Row, error) {
	files, err := s.all()
	if err != nil {
		return nil, err
	}

	rows := []hostops.Row{}

	for _, f := range files {
		if f.err != nil || s.closed(f) || !keep(f) {
			continue
		}

		if rows = append(rows, s.row(f)); limit > 0 && len(rows) == limit {
			break
		}
	}

	return rows, nil
}

// exclude keeps a default task directory under .f10/ out of git under
// stealth, since a create may be the first thing to make .f10/.
func (s FilesSource) exclude(ctx context.Context) {
	t := s.t
	if t.OutOfTree() || t.Effective.Visibility != "stealth" {
		return
	}

	if rel, err := filepath.Rel(t.Layout.StorageRoot.Path(), s.dir); err == nil && filepath.IsLocal(rel) {
		_, _ = archive.ExcludeF10(ctx, t.Layout.CheckoutRoot)
	}
}

func (f *taskFile) title() string { return hostops.TaskTitle(f.body) }

// url is the file's own link. Only the url verb and the local read give it.
// A task ref, a row or a new task carries none, because text that leaves
// the machine links ids from those, and a path would leak .f10/.
func (f *taskFile) url() string { return "file://" + f.path }

// fields is the text above `## Comments`. Parent: and After: are read only
// there, so a comment quoting one never relinks the task.
func (f *taskFile) fields() string {
	head, _ := f.split()

	return head
}

func (f *taskFile) split() (string, string) {
	lines := strings.SplitAfter(f.body, "\n")
	for i, line := range lines {
		if strings.TrimRight(line, "\r\n") == CommentsHead {
			return strings.Join(lines[:i], ""), strings.Join(lines[i:], "")
		}
	}

	return f.body, ""
}

// setLine writes the `<key>: <id>` line above the comments. An empty id
// drops it.
func (f *taskFile) setLine(key, id string) {
	head, tail := f.split()

	head = hostops.WithKey(head, key, id)
	if tail != "" {
		head = strings.TrimRight(head, "\n") + "\n\n"
	}

	f.body = head + tail
}

// dropKindLine drops the body's Kind: line. A line that stood as a paragraph
// of its own takes one of its blank lines with it, so no gap is left.
func (f *taskFile) dropKindLine() {
	was := f.body
	f.setLine(kindKey, "")

	at := 0
	for at < len(was) && at < len(f.body) && was[at] == f.body[at] {
		at++
	}

	if at < len(was) && strings.HasSuffix(f.body[:at], "\n\n") && strings.HasPrefix(f.body[at:], "\n") {
		f.body = f.body[:at] + f.body[at+1:]
	}
}

// text is the body below the title line.
func (f *taskFile) text() string {
	_, rest, _ := strings.Cut(f.body, "\n")

	return strings.TrimSpace(rest)
}

// description is text without the comments.
func (f *taskFile) description() string {
	_, rest, _ := strings.Cut(f.fields(), "\n")

	return strings.TrimSpace(rest)
}

func (f *taskFile) get(key string) string {
	if v := metaValue(f.meta, key); v != nil && v.Kind == yaml.ScalarNode {
		return strings.TrimSpace(v.Value)
	}

	return ""
}

// kind is the kind the file itself states: the frontmatter's key first, then
// a Kind: line above the comments. A word outside the four kinds states none.
func (f *taskFile) kind() string {
	for _, v := range []string{f.get("kind"), hostops.KeyIn(f.fields(), kindKey)} {
		if k := strings.ToLower(v); slices.Contains(facts.TaskKinds, k) {
			return k
		}
	}

	return ""
}

func (f *taskFile) labels() []string {
	v := metaValue(f.meta, "labels")
	if v == nil {
		return nil
	}

	if v.Kind == yaml.ScalarNode {
		return splitLabels(v.Value)
	}

	var out []string

	for _, item := range v.Content {
		if s := strings.TrimSpace(item.Value); s != "" {
			out = append(out, s)
		}
	}

	return out
}

func (f *taskFile) size() string { return trackerdriver.SizeWord(f.get("size")) }

func (f *taskFile) status() string { return cmp.Or(f.get("status"), filesOpen) }

// created reads a date or a full time. A file written by hand has none.
func (f *taskFile) created() time.Time {
	raw := f.get("created")
	for _, layout := range []string{time.RFC3339, time.DateOnly} {
		if at, err := time.Parse(layout, raw); err == nil {
			return at
		}
	}

	return time.Time{}
}

func (f *taskFile) render() []byte {
	if f.meta == nil || len(f.meta.Content) == 0 {
		return []byte(f.body)
	}

	var b bytes.Buffer

	enc := yaml.NewEncoder(&b)
	enc.SetIndent(2)
	_ = enc.Encode(f.meta) // a mapping of scalars and lists always encodes
	_ = enc.Close()

	return []byte("---\n" + b.String() + "---\n" + f.body)
}

// set writes key in place, or last when the file lacks it.
func (f *taskFile) set(key string, value *yaml.Node) {
	if f.meta == nil {
		f.meta = &yaml.Node{Kind: yaml.MappingNode}
	}

	for i := 0; i+1 < len(f.meta.Content); i += 2 {
		if f.meta.Content[i].Value == key {
			f.meta.Content[i+1] = value

			return
		}
	}

	f.meta.Content = append(f.meta.Content, &yaml.Node{Kind: yaml.ScalarNode, Value: key}, value)
}

// apply writes p into the frontmatter: labels add to the list, --set k=v
// writes key k. A kind it writes there drops the body's Kind: line, so the
// file never states two.
func (f *taskFile) apply(p hostops.Props) error {
	sets := make([][2]string, 0, len(p.Set))

	for _, kv := range p.Set {
		k, v, ok := strings.Cut(kv, "=")
		if k = strings.TrimSpace(k); !ok || k == "" {
			return fmt.Errorf("--set %q: want key=value; nothing was written", kv)
		}

		v = strings.TrimSpace(v)

		// the kind key takes what --kind takes, so no file states a kind nothing reads
		if k == "kind" && v != "" {
			v = strings.ToLower(v)
			if !slices.Contains(facts.TaskKinds, v) {
				return fmt.Errorf("--set kind=%s: a kind is one of %s; nothing was written",
					v, strings.Join(facts.TaskKinds, ", "))
			}

			if p.Kind != "" && p.Kind != v {
				return fmt.Errorf("--kind %s and --set kind=%s name two kinds; nothing was written", p.Kind, v)
			}
		}

		sets = append(sets, [2]string{k, v})
	}

	if p.Priority != "" {
		if _, ok := trackerdriver.PriorityRank(p.Priority); !ok {
			return fmt.Errorf("priority %q is not one of %s; nothing was written",
				p.Priority, strings.Join(trackerdriver.Priorities, ", "))
		}
	}

	props := [][2]string{
		{"status", p.Status},
		{"priority", p.Priority},
		{"assignee", p.Assignee},
		{"milestone", p.Milestone},
		{"kind", p.Kind},
	}
	for _, kv := range props {
		if kv[1] != "" {
			f.set(kv[0], scalar(kv[1]))
		}
	}

	if len(p.Labels) > 0 {
		labels := f.labels()
		for _, l := range p.Labels {
			if !slices.Contains(labels, l) {
				labels = append(labels, l)
			}
		}

		f.set("labels", list(labels))
	}

	wroteKind := p.Kind != ""

	for _, kv := range sets {
		f.set(kv[0], scalar(kv[1]))
		wroteKind = wroteKind || kv[0] == "kind"
	}

	if wroteKind && slices.Contains(facts.TaskKinds, strings.ToLower(f.get("kind"))) {
		f.dropKindLine()
	}

	return nil
}

// A Tx is the store held under its lock, for a change that reads a task and
// writes it back as one step, such as a promotion.
type Tx struct{ s FilesSource }

// Locked runs fn with s's lock held.
func Locked(s FilesSource, fn func(Tx) error) error {
	unlock, err := s.lock()
	if err != nil {
		return err
	}
	defer unlock()

	return fn(Tx{s: s})
}

// Doc is the task as markdown, `# <title>` first, and its file's path.
func (x Tx) Doc(r ref.Ref) (string, string, error) {
	f, err := x.s.find(r)
	if err != nil {
		return "", "", err
	}

	_, rest, _ := strings.Cut(f.fields(), "\n")

	return "# " + f.title() + "\n\n" + strings.TrimSpace(rest) + "\n", f.path, nil
}

// Meta is a frontmatter scalar of the task, "" when absent.
func (x Tx) Meta(r ref.Ref, key string) (string, error) {
	f, err := x.s.find(r)

	return f.get(key), err
}

// SetMeta writes frontmatter scalars, a key with an empty value dropped.
func (x Tx) SetMeta(r ref.Ref, kv map[string]string) error {
	f, err := x.s.find(r)
	if err != nil {
		return err
	}

	for k, v := range kv {
		if v == "" {
			f.drop(k)
		} else {
			f.set(k, scalar(v))
		}
	}

	return fsx.WriteFile(f.path, f.render(), 0o600)
}

// Archive moves the task's file to the store's archive, where a lookup by
// id still reads it. A file already there stays.
func (x Tx) Archive(r ref.Ref) error {
	f, err := x.s.find(r)
	if err != nil || x.s.archive == "" || filepath.Dir(f.path) == x.s.archive {
		return err
	}

	if err := os.MkdirAll(x.s.archive, 0o750); err != nil {
		return fmt.Errorf("archiving the task: %w", err)
	}

	if err := os.Rename(f.path, filepath.Join(x.s.archive, filepath.Base(f.path))); err != nil {
		return fmt.Errorf("archiving the task: %w", err)
	}

	return nil
}

func (f *taskFile) drop(key string) {
	if f.meta == nil {
		return
	}

	for i := 0; i+1 < len(f.meta.Content); i += 2 {
		if f.meta.Content[i].Value == key {
			f.meta.Content = slices.Delete(f.meta.Content, i, i+2)

			return
		}
	}
}
