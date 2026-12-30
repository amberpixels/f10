package explain

import (
	"cmp"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/amberpixels/f10/cli/internal/fsx"
	"github.com/amberpixels/f10/cli/internal/textx"
)

// keyMax bounds the subject's part of a record's name.
const keyMax = 60

// stamp is the time in a record's name, in UTC, so names sort by time
// wherever they were written.
const stamp = "20060102-150405"

// StaleDraft is how old a draft is before the next run takes it for
// abandoned: a reader's pane that died, or a chat read nobody ended.
const StaleDraft = 7 * 24 * time.Hour

var unsafeKey = regexp.MustCompile(`[^A-Za-z0-9_-]+`)

// Key is what a record is named by: its task, else a slug of its subject.
func (m Meta) Key() string {
	if key := strings.Trim(unsafeKey.ReplaceAllString(m.Task, "-"), "-"); key != "" {
		return key
	}

	return cmp.Or(textx.Slug(m.Subject, keyMax), "explain")
}

// Reserve writes d as a draft in dir under a name no other explain has. The
// draft holds the name until Finish turns it into the record.
func Reserve(dir string, d Draft) (string, error) {
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return "", fmt.Errorf("saving the explain: %w", err)
	}

	base := d.Meta.Key() + "." + d.Meta.Written.UTC().Format(stamp)

	for n := 1; ; n++ {
		name := numbered(base, n)
		draft := filepath.Join(dir, name+DraftSuffix)

		err := fsx.CreateFile(draft, []byte(d.Render()), 0o600)
		if errors.Is(err, fs.ErrExist) {
			continue
		}

		if err != nil {
			return "", err
		}

		// the record is looked for after the draft exists: a run that
		// finished in between has left its record by now
		if !fsx.Exists(filepath.Join(dir, name+".md")) {
			return draft, nil
		}

		if err := os.Remove(draft); err != nil {
			return "", fmt.Errorf("saving the explain: %w", err)
		}
	}
}

func numbered(base string, n int) string {
	if n == 1 {
		return base
	}

	return base + "-" + strconv.Itoa(n)
}

// Save writes d as a record in dir and returns its path.
func Save(dir string, d Draft) (string, error) {
	draft, err := Reserve(dir, d)
	if err != nil {
		return "", err
	}

	return Finish(draft, d)
}

// Finish writes d as the record of draft and deletes the draft, in that
// order, since the draft's removal is what Wait takes for the end. The name
// is the draft's own. Only a draft from before names were reserved can find
// it taken, and then takes the next free one.
func Finish(draft string, d Draft) (string, error) {
	name, err := KeyOf(draft)
	if err != nil {
		return "", err
	}

	var path string

	for n := 1; ; n++ {
		path = filepath.Join(filepath.Dir(draft), numbered(name, n)+".md")

		err := fsx.CreateFile(path, []byte(d.Render()), 0o600)
		if err == nil {
			break
		}

		if !errors.Is(err, fs.ErrExist) {
			return "", err
		}
	}

	if err := os.Remove(draft); err != nil && !os.IsNotExist(err) {
		return path, fmt.Errorf("removing the draft: %w", err)
	}

	return path, nil
}

// named is d with a header, which a draft from before headers lacks: without
// one its record would read as an old one, with no beats.
func (d Draft) named(draft string, at time.Time) Draft {
	if d.Meta.Subject == "" {
		name, _ := KeyOf(draft)
		d.Meta.Subject, d.Meta.Written, d.Meta.Mode = cmp.Or(d.Title, name), at, ModePaced
	}

	return d
}

// Sweep turns each draft in dir older than StaleDraft into its record, all
// its beats and questions kept and nothing said of how far the read got,
// which nobody knows. A draft with no beats holds nothing and is deleted.
func Sweep(dir string, now time.Time) error {
	drafts, _ := filepath.Glob(filepath.Join(dir, "*"+DraftSuffix))

	var errs []error

	for _, draft := range drafts {
		fi, err := os.Lstat(draft)
		if err != nil || !fi.Mode().IsRegular() || now.Sub(fi.ModTime()) < StaleDraft {
			continue
		}

		text, err := os.ReadFile(draft)
		if err != nil {
			errs = append(errs, err)

			continue
		}

		d := Parse(string(text))
		if len(d.Beats) == 0 {
			errs = append(errs, os.Remove(draft))

			continue
		}

		_, err = Finish(draft, d.named(draft, fi.ModTime()))
		errs = append(errs, err)
	}

	return errors.Join(errs...)
}
