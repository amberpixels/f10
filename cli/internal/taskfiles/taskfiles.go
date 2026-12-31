// Package taskfiles is the registry of the files kept for a task: the one
// place that says what kinds there are, where each kind's files lie, what
// they are called and in what order they are listed. The API, the task's
// card, f10 web and `task report` all draw the list it gives.
package taskfiles

import (
	"cmp"
	"mime"
	"os"
	"path"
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
	// Find is the task's files of this kind, the current one first. It sets
	// what tells them apart: List fills in the rest and drops a path that
	// is not a regular file.
	Find func(root storage.Root, task string) []*File
	// Read is what a file's text says, nil for a kind nothing is read from.
	Read func(text, path string) Facts
	// Titled says a file's title is its Facts.Subject, where it has one.
	Titled bool
}

// Facts are what a file's own text says about it.
type Facts struct {
	// Note is a few words to show beside the file's name.
	Note string
	// Subject is what a verdict judged.
	Subject string
	// Verdict and Findings are the parsed file, nil for another kind and
	// for a file that does not parse.
	Verdict  *archive.VerdictFile
	Findings *findings.File
}

// A File is one file of a task.
type File struct {
	Kind string // its Kind's word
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
	if root == "" || task == "" {
		return nil
	}

	var out []*File

	for _, k := range r {
		current := false

		for _, f := range k.Find(root, task) {
			// a link is not followed, so nothing outside the root is listed
			fi, err := os.Lstat(f.Path)
			if err != nil || !fi.Mode().IsRegular() {
				continue
			}

			f.kind, f.Kind = k, k.Word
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

			if k.Titled {
				f.Title = cmp.Or(f.Facts().Subject, f.Title)
			}

			out = append(out, f)
		}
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
