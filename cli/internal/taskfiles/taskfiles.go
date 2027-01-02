// Package taskfiles is the registry of the files kept for a task. It alone
// says what kinds there are, where their files lie, their names and their
// order. The API, the task's card, f10 web and `task report` draw its list.
package taskfiles

import (
	"cmp"
	"maps"
	"mime"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/amberpixels/f10/cli/internal/archive"
	"github.com/amberpixels/f10/cli/internal/findings"
	"github.com/amberpixels/f10/cli/internal/storage"
)

// A Kind is one kind of file. Its entry in a Registry is all a new kind needs.
type Kind struct {
	// Word names the kind in the API, in f10 web's addresses and as `task
	// report`'s flag. Addresses are saved, so a word never changes.
	Word string
	// Dir is the kind's folder under the storage root.
	Dir string
	// Name is what a list calls the kind's file, and Earlier what it calls
	// one that a newer file replaced, empty for the same name.
	Name, Earlier string
	// AllCurrent says no file of the kind replaces another.
	AllCurrent bool
	// Stays says finish leaves the kind's files in place, so only their age
	// tells whether they belong to the task's open PR.
	Stays bool
	// OnePage says one page shows all the task's files of this kind, so a
	// list of the whole project has the first of them alone.
	OnePage bool
	// Find is the task's files of this kind, the current one first. It sets
	// what tells them apart: List fills in the rest and drops a path that
	// is not a regular file.
	Find func(in *Folders, task string) []*File
	// Read is what a file's text says, nil for a kind nothing is read from.
	Read func(text, path string) Facts
	// Titled says a file's title is its Facts.Subject, where it has one.
	Titled bool
}

// Facts are what a file's own text says about it.
type Facts struct {
	// Note is a few words to show beside the file's name, and Tone how they
	// read, empty for plain words.
	Note string
	Tone Tone
	// Subject is what a verdict judged.
	Subject string
	// Verdict and Findings are the parsed file, nil for another kind and
	// for a file that does not parse.
	Verdict  *archive.VerdictFile
	Findings *findings.File
}

// A Tone is how a note reads.
type Tone string

// The tones.
const (
	Good    Tone = "good"
	Careful Tone = "careful"
	Bad     Tone = "bad"
)

// A File is one file of a task.
type File struct {
	Kind string // its Kind's word
	// Key is what the file is kept under: a task's id, or the slug of a
	// report or the branch of a review that no task has.
	Key string
	// Name tells the files of one kind apart, and never holds a path.
	Name string
	// Title heads the file where it is opened, and Label names it in a list.
	Title, Label string
	Path         string
	// URL is where the file opens in place of its own text, for a published demo.
	URL         string
	Size        int64
	Modified    time.Time
	ContentType string
	Archived    bool
	// Series is the archived findings series a round belongs to.
	Series string
	// Earlier marks a file that a newer one of its kind replaced.
	Earlier bool
	// Supporting marks a file that only another one shows, such as a demo's
	// screenshot. It can be read, and no list shows it.
	Supporting bool

	kind  Kind
	once  sync.Once
	facts Facts
}

// Facts reads the file on the first call and keeps what it said, so a list
// and a view of its own share one read.
func (f *File) Facts() Facts {
	f.once.Do(func() {
		if f.kind.Read == nil {
			return
		}

		if raw, err := os.ReadFile(f.Path); err == nil {
			f.facts = f.kind.Read(string(raw), f.Path)
		}
	})

	return f.facts
}

// A Registry is the kinds in the order they are listed.
type Registry []Kind

// List is every file root keeps for task, supporting ones included: the
// kinds in the registry's order, each with its current file first.
func (r Registry) List(root storage.Root, task string) []*File {
	out := r.Of(root, task)

	for _, f := range out {
		if f.kind.Titled {
			f.Title = cmp.Or(f.Facts().Subject, f.Title)
		}
	}

	return out
}

// Of is every file root keeps under keys, as List has them for one task. It
// reads no file's text, so a title that a file gives itself is missing.
func (r Registry) Of(root storage.Root, keys ...string) []*File {
	if root == "" {
		return nil
	}

	in := foldersOf(root)

	var out []*File

	for _, key := range keys {
		key = asKept(r, in, key)

		for _, k := range r {
			if key != "" {
				out = append(out, k.list(in, key)...)
			}
		}
	}

	return out
}

// Everything is every file root keeps for any task, in no order, the
// supporting ones left out and, as with Of, no text read.
func (r Registry) Everything(root storage.Root) []*File {
	if root == "" {
		return nil
	}

	in, seen := foldersOf(root), map[string]bool{}

	var out []*File

	for _, key := range keysIn(r, in) {
		for _, k := range r {
			files := Shown(k.list(in, key))
			if k.OnePage {
				files = files[:min(1, len(files))]
			}

			for _, f := range files {
				if !seen[f.Path] {
					seen[f.Path] = true
					out = append(out, f)
				}
			}
		}
	}

	return out
}

var (
	keyRE = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.-]*$`)
	// numberRE is what an archive adds to a second file under one key
	numberRE = regexp.MustCompile(`\.\d+$`)
)

// IsKey reports a name safe to join into a storage path.
func IsKey(s string) bool { return keyRE.MatchString(s) }

// asKept is key in the case its files have, since a person may type an id in
// any. A key nothing is kept under stays as it is.
func asKept(r Registry, in *Folders, key string) string {
	kept := keysIn(r, in)
	if slices.Contains(kept, key) {
		return key
	}

	if i := slices.IndexFunc(kept, func(k string) bool { return strings.EqualFold(k, key) }); i >= 0 {
		return kept[i]
	}

	return key
}

// keysIn is every key a file may be kept under, shortest first. An archived
// name reads as more than one, since an id may hold a dot: the shorter key
// keeps the file, because numbered archives are common and such ids rare.
// The folders of all kinds are read, since one kind may archive in another's.
func keysIn(r Registry, in *Folders) []string {
	found := map[string]bool{}

	for _, k := range r {
		dir := filepath.Join(in.Path(), k.Dir)

		for _, d := range []string{dir, storage.ArchiveOf(dir)} {
			for name, e := range in.In(d) {
				name, isText := strings.CutSuffix(name, ".md")
				if !isText && !e.IsDir() || e.IsDir() && name == storage.ArchiveDir {
					continue
				}

				bare := numberRE.ReplaceAllString(name, "")
				found[name], found[bare], found[strings.TrimSuffix(bare, spikeSuffix)] = true, true, true
			}
		}
	}

	out := slices.DeleteFunc(slices.Collect(maps.Keys(found)), func(s string) bool { return !IsKey(s) })
	slices.SortFunc(out, func(a, b string) int { return cmp.Or(cmp.Compare(len(a), len(b)), cmp.Compare(a, b)) })

	return out
}

// list is the task's files of one kind, no text read.
func (k Kind) list(in *Folders, task string) []*File {
	var out []*File

	current := false

	for _, f := range k.Find(in, task) {
		// a link is not followed, so nothing outside the root is listed
		if in.linked(filepath.Dir(f.Path), k.Dir) {
			continue
		}

		fi, err := os.Lstat(f.Path)
		if err != nil || !fi.Mode().IsRegular() {
			continue
		}

		f.kind, f.Kind, f.Key = k, k.Word, task
		f.Size, f.Modified, f.ContentType = fi.Size(), fi.ModTime(), contentType(f.Path)

		if !f.Supporting {
			f.Earlier = current && !k.AllCurrent
			current = true
		}

		name := k.Name
		if f.Earlier {
			name = cmp.Or(k.Earlier, k.Name)
		}

		f.Label = cmp.Or(f.Label, name)
		f.Title = cmp.Or(f.Title, name)
		out = append(out, f)
	}

	return out
}

// Shown is files without the supporting ones, which is what a list shows.
func Shown(files []*File) []*File {
	var out []*File

	for _, f := range files {
		if !f.Supporting {
			out = append(out, f)
		}
	}

	return out
}

// Current is the file of each kind that the task's open PR stands on, by
// the kind's word. A file of a finished PR is left out: an archived one, or
// one finish left in place that is older than the last PR's end. Only an
// archived review series records that end, so after a PR with no review the
// files left in place still count as current.
func (r Registry) Current(root storage.Root, task string) map[string]*File {
	out := map[string]*File{}
	if root == "" || task == "" {
		return out
	}

	start := archive.SeriesStart(root.Reviews(task))

	for _, f := range Shown(r.List(root, task)) {
		if f.Archived || f.Earlier || out[f.Kind] != nil || f.kind.Stays && f.Modified.Before(start) {
			continue
		}

		out[f.Kind] = f
	}

	return out
}

func contentType(p string) string {
	const unknown = "application/octet-stream"

	switch ext := strings.ToLower(path.Ext(p)); ext {
	case ".md":
		return "text/markdown; charset=utf-8"
	case "":
		return unknown
	default:
		return cmp.Or(mime.TypeByExtension(ext), unknown)
	}
}
