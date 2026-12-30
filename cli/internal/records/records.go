// Package records lists and opens what f10 saved about a project outside any
// one task's files: its explains and its audit reports. It says too how far
// the code has moved since each was written. Nothing here calls a model.
package records

import (
	"cmp"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/amberpixels/f10/cli/internal/explain"
	"github.com/amberpixels/f10/cli/internal/storage"
)

// A Kind is what a record is.
type Kind string

// The kinds of record.
const (
	Explain Kind = "explain"
	Audit   Kind = "audit"
)

// Kinds is every kind, in the order help names them.
var Kinds = []Kind{Explain, Audit}

// headSize is how much of a file a listing reads: the header and the title.
const headSize = 16 << 10

// MaxSize is the largest record Open reads, since a call carries it whole.
const MaxSize = 8 << 20

var (
	// ErrNotFound is a name no listed record has.
	ErrNotFound = errors.New("no such record")
	// ErrTooLarge is a record over MaxSize.
	ErrTooLarge = errors.New("the record is too large to open")
)

// A Record is one saved explain or audit report.
type Record struct {
	Kind Kind
	// Name opens the record. An explain archived under the old naming is
	// `archive/<name>`, since the first one archived has the live one's name.
	Name    string
	Subject string
	Title   string
	Written time.Time
	Size    int64
	Task    string
	Paths   []string
	Branch  string // "" for one that names none
	Commit  string
	// Explain is an explain's header, zero for an audit and an old explain
	Explain explain.Meta
	// Base and Reviewers are an audit's
	Base      string
	Reviewers string

	dir, file string // under the storage root
}

// A Filter narrows a listing, and an empty field narrows nothing.
type Filter struct {
	Kind    Kind
	Task    string
	Subject string // part of the subject, in any case
}

func (f Filter) keeps(r Record) bool {
	return (f.Task == "" || strings.EqualFold(r.Task, f.Task)) &&
		strings.Contains(strings.ToLower(r.Subject), strings.ToLower(strings.TrimSpace(f.Subject)))
}

// List is the records root holds that filter keeps, newest first. A file
// that cannot be read is left out, so one bad file never hides the rest.
func List(root storage.Root, filter Filter) ([]Record, error) {
	var (
		out  []Record
		errs []error
	)

	for _, kind := range Kinds {
		if filter.Kind != "" && filter.Kind != kind {
			continue
		}

		// an audit is about the whole project, so no task's list holds one
		if kind == Audit && filter.Task != "" {
			continue
		}

		for _, dir := range dirsOf(kind) {
			recs, err := listDir(root, kind, dir)
			errs = append(errs, err)
			out = append(out, slices.DeleteFunc(recs, func(r Record) bool { return !filter.keeps(r) })...)
		}
	}

	slices.SortStableFunc(out, func(a, b Record) int {
		return cmp.Or(b.Written.Compare(a.Written), cmp.Compare(b.Name, a.Name))
	})

	return out, errors.Join(errs...)
}

func dirsOf(kind Kind) []string {
	if kind == Audit {
		return []string{storage.AuditsDir}
	}

	return []string{storage.ExplainsDir, path.Join(storage.ExplainsDir, storage.ArchiveDir)}
}

// openDir opens a records folder as a root of its own, so nothing read
// through it lies outside, whatever a name or a link inside says. A folder
// that is itself a link is refused, and a missing one is nil.
func openDir(root storage.Root, dir string) (*os.Root, error) {
	top, err := os.OpenRoot(root.Path())
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil //nolint:nilnil // no storage root yet: no records
	}

	if err != nil {
		return nil, fmt.Errorf("opening the storage root: %w", err)
	}
	defer top.Close()

	// each folder on the way, since a link in the middle leads out as well
	at := ""
	for part := range strings.SplitSeq(dir, "/") {
		at = path.Join(at, part)

		fi, err := top.Lstat(at)
		if errors.Is(err, fs.ErrNotExist) {
			return nil, nil //nolint:nilnil // nothing of this kind saved yet
		}

		if err != nil {
			return nil, fmt.Errorf("opening %s: %w", at, err)
		}

		if !fi.IsDir() {
			return nil, fmt.Errorf("%s is not a folder: a link is not followed", root.Path()+"/"+at)
		}
	}

	return top.OpenRoot(dir)
}

func listDir(root storage.Root, kind Kind, dir string) ([]Record, error) {
	r, err := openDir(root, dir)
	if r == nil || err != nil {
		return nil, err
	}
	defer r.Close()

	entries, err := fs.ReadDir(r.FS(), ".")
	if err != nil {
		return nil, fmt.Errorf("listing %s: %w", dir, err)
	}

	var out []Record

	for _, e := range entries {
		file := e.Name()
		if !e.Type().IsRegular() || !strings.HasSuffix(file, ".md") || strings.HasPrefix(file, ".") ||
			strings.HasSuffix(file, explain.DraftSuffix) {
			continue
		}

		head, fi, err := readFile(r, file, headSize)
		if err != nil {
			continue
		}

		rec := parse(kind, strings.TrimSuffix(file, ".md"), head, fi.ModTime())
		rec.Size, rec.dir, rec.file = fi.Size(), dir, file

		if path.Base(dir) == storage.ArchiveDir {
			rec.Name = storage.ArchiveDir + "/" + rec.Name
		}

		out = append(out, rec)
	}

	return out, nil
}

// readFile reads up to limit bytes of a regular file in r.
func readFile(r *os.Root, file string, limit int64) (string, fs.FileInfo, error) {
	// asked before the open, which would wait on a pipe
	if fi, err := r.Lstat(file); err != nil {
		return "", nil, err
	} else if !fi.Mode().IsRegular() {
		return "", nil, fmt.Errorf("%s is not a regular file", file)
	}

	f, err := r.Open(file)
	if err != nil {
		return "", nil, err
	}
	defer f.Close()

	fi, err := f.Stat()
	if err != nil {
		return "", nil, err
	}

	data, err := io.ReadAll(io.LimitReader(f, limit))

	return string(data), fi, err
}

// Open is the record of kind named name, with its text. Only a listed name
// opens, so the name is looked up and never joined into a path.
func Open(root storage.Root, kind Kind, name string) (Record, string, error) {
	recs, err := List(root, Filter{Kind: kind})

	i := slices.IndexFunc(recs, func(r Record) bool { return r.Name == name })
	if i < 0 {
		return Record{}, "", errors.Join(fmt.Errorf("%w: no %s is named %q", ErrNotFound, kind, name), err)
	}

	rec := recs[i]
	if rec.Size > MaxSize {
		return Record{}, "", fmt.Errorf("%w: %s is %d bytes, over %d", ErrTooLarge, name, rec.Size, MaxSize)
	}

	dir, err := openDir(root, rec.dir)
	if err != nil {
		return Record{}, "", err
	}

	if dir == nil {
		return Record{}, "", fmt.Errorf("%w: %s is gone", ErrNotFound, name)
	}
	defer dir.Close()

	text, _, err := readFile(dir, rec.file, MaxSize)
	if err != nil {
		return Record{}, "", fmt.Errorf("%w: opening %s: %w", ErrNotFound, name, err)
	}

	return rec, text, nil
}

func parse(kind Kind, name, head string, modified time.Time) Record {
	if kind == Audit {
		return parseAudit(name, head, modified)
	}

	m, rest, _ := explain.ParseMeta(head)
	r := Record{
		Kind: Explain, Name: name, Title: titleOf(rest), Explain: m,
		Subject: m.Subject, Task: m.Task, Paths: m.Paths, Branch: m.Branch, Commit: m.Commit, Written: m.Written,
	}

	r.Subject = cmp.Or(r.Subject, r.Title, name)

	if r.Written.IsZero() {
		r.Written = modified
	}

	// an old record names its task only by its file, and a new one's has a time
	if key := archivedNumber.ReplaceAllString(name, ""); m.Task == "" && taskKey.MatchString(key) {
		r.Task = key
	}

	return r
}

var (
	taskKey = regexp.MustCompile(`^[A-Z][A-Z0-9]*-T?\d+$`)
	// archivedNumber is what the old naming added to a second archived record
	archivedNumber = regexp.MustCompile(`\.\d+$`)
	auditStamp     = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}-\d{4}`)
)

// parseAudit reads a report's header, whose lines may sit under a title: the
// step fixed the lines and never the title.
func parseAudit(name, head string, modified time.Time) Record {
	r := Record{Kind: Audit, Name: name, Title: titleOf(head), Written: modified}

	for line := range strings.SplitSeq(head, "\n") {
		if strings.HasPrefix(line, "## ") {
			break
		}

		key, value, _ := strings.Cut(line, ":")
		value = strings.TrimSpace(value)

		switch key {
		case "window":
			r.Subject = value
		case "base":
			r.Base = value
		case "head":
			r.Commit, _, _ = strings.Cut(value, " ")
		case "branch":
			r.Branch = value
		case "reviewers":
			r.Reviewers = value
		}
	}

	r.Subject = cmp.Or(r.Subject, r.Title, name)

	// the name's time is local, as the step writes it
	if at, err := time.ParseInLocation("2006-01-02-1504", auditStamp.FindString(name), time.Local); err == nil {
		r.Written = at
	}

	return r
}

// titleOf is the text's first `# ` line, "" when a section comes first.
func titleOf(text string) string {
	for line := range strings.SplitSeq(text, "\n") {
		if title, ok := strings.CutPrefix(line, "# "); ok {
			return strings.TrimSpace(title)
		}

		if strings.HasPrefix(line, "## ") {
			break
		}
	}

	return ""
}
