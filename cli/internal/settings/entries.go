package settings

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"slices"

	"github.com/amberpixels/f10/cli/internal/facts"
	"github.com/amberpixels/f10/cli/internal/remote"
	"github.com/amberpixels/f10/cli/internal/storage"
	"github.com/amberpixels/f10/cli/internal/target"
)

// An Entry is one setting of the schema in one place it can be written in,
// set or not, with what a page needs to offer a change of it.
type Entry struct {
	Value

	Group string
	// Asks holds, by value, what to say before that value is set. A change
	// can ask for other reasons too, which only the change itself tells
	Asks map[string]string
	// Person is true for the person's own file, false for the project's
	Person bool
	Writes string // the file a change goes to
	// Cannot is why the caller cannot change it, "" when it can
	Cannot   string
	Withheld bool
	// Entries are the keys of a map, in place of the Value's own
	Entries []Entry

	// where the setting is in the lists of the view, and whether the schema
	// shares its value
	key, file string
	shared    bool
}

// ForAPI is the view with every setting of the schema and the marks of the
// files. The marks are taken before the settings are read: an edit in
// between makes a mark too old, which refuses a save, and never too new,
// which would lose the edit.
func ForAPI(ctx context.Context, t *target.Target) *View {
	marks := marksOf(Files(ctx, t))

	t = t.Reread(ctx)
	v := Of(ctx, t)
	v.Marks = marks

	d := newDescriber(ctx, t)

	for _, s := range facts.Settings {
		if s.Project {
			v.Entries = append(v.Entries, d.named(s.Name(), false))
		}

		if s.User != "" {
			v.Entries = append(v.Entries, d.named(s.Name(), true))
		}
	}

	return v
}

// EntryOf is one setting as it stands now, in the project t names or in the
// person's own file.
func EntryOf(ctx context.Context, t *target.Target, name string, user bool) Entry {
	return newDescriber(ctx, t).named(name, user)
}

type describer struct {
	ctx     context.Context //nolint:containedctx // one read's worth of state
	t, main *target.Target
	userDir string
	checked map[string]string
}

func newDescriber(ctx context.Context, t *target.Target) *describer {
	d := &describer{ctx: ctx, t: t, main: t, checked: map[string]string{}}

	if main, err := mainOf(ctx, t); err == nil {
		d.main = main
	}

	d.userDir, _ = storage.UserFilesDir()

	return d
}

// named reads one setting. A file that cannot be read leaves the setting
// without a value, and says so where it says why nobody can change it.
func (d *describer) named(name string, user bool) Entry {
	p, err := facts.Find(name, user)
	if err != nil {
		return Entry{Name: name, Person: user, Cannot: err.Error()}
	}

	v, err := Get(d.ctx, d.t, name, user)
	if err != nil {
		v = valueOf(p)
	}

	return d.entry(p, v, user)
}

func (d *describer) entry(p facts.Place, v Value, user bool) Entry {
	w := writer{ctx: d.ctx, place: p, main: d.main, userDir: d.userDir}
	e := Entry{
		Value: v, Group: p.Group, Asks: p.Asks, Person: p.File != "", Writes: w.path(), Cannot: d.cannot(w),
		key: p.Dotted(), file: p.File, shared: p.Shared,
	}
	e.Value.Entries = nil

	for _, one := range v.Entries {
		if q, err := facts.Find(one.Name, user); err == nil {
			e.Entries = append(e.Entries, d.entry(q, one, user))
		}
	}

	return e
}

// cannot asks the check a change makes, once per file and sort of place.
func (d *describer) cannot(w writer) string {
	if err := w.ready(); err != nil {
		return err.Error()
	}

	key := w.path()
	if w.place.Project {
		key += " of the project"
	}

	why, ok := d.checked[key]
	if !ok {
		if w.broken() {
			why = w.path() + " has a mistake in it: correct it by hand first"
		}

		d.checked[key] = why
	}

	return why
}

// broken says the file the setting is written in has a mistake that stops
// every change of it.
func (w *writer) broken() bool {
	path := w.path()

	if w.place.File == facts.UserRemoteFile {
		return remoteBroken(path) != nil
	}

	data, err := os.ReadFile(path)

	missing := errors.Is(err, fs.ErrNotExist)
	if err != nil && !missing {
		return true
	}

	if _, err := w.check(path, data, missing); err != nil {
		return true
	}

	_, _, _, err = splitFile(path, data)

	return err != nil
}

// forDevice is list as another device reads it. The schema's words are the
// same on every machine. A value comes only for a single value or a plain
// list, and only where the lists of shown, already cut, tell it too: the
// text of a map can hold what they leave out, such as a service's env.
func forDevice(list []Entry, shown *View) []Entry {
	told := func(e Entry) bool {
		if !e.Kind.Single() {
			return false
		}

		list := shown.Facts

		if e.Person {
			list = nil

			for _, f := range shown.Machine {
				if f.Name == e.file {
					list = f.Settings
				}
			}
		}

		i := slices.IndexFunc(list, func(s Setting) bool { return s.Key == e.key })
		if i < 0 {
			return e.shared && e.Origin.Kind == facts.OriginDefault
		}

		return !list[i].Withheld
	}

	out := make([]Entry, 0, len(list))

	for _, e := range list {
		cut := Entry{
			Name: e.Name, Label: e.Label, About: e.About, Kind: e.Kind, Default: e.Default,
			DefaultNote: e.DefaultNote, Places: e.Places, ByHand: e.ByHand,
			Origin: sharedOrigin(e.Origin), File: baseOf(e.File),
			Group: e.Group, Asks: e.Asks, Person: e.Person, Cannot: remote.OnlyHere(),
		}

		nothing := e.Text == "" && len(e.Entries) == 0 && !e.Origin.Declared()

		switch {
		case told(e):
			cut.Text, cut.Note = e.Text, e.Note
		case e.shared && nothing:
			cut.Note = e.Note
		default:
			cut.Withheld = true
		}

		out = append(out, cut)
	}

	return out
}
