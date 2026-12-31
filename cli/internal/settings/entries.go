package settings

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"slices"
	"strings"

	"github.com/amberpixels/f10/cli/internal/edition"
	"github.com/amberpixels/f10/cli/internal/facts"
	"github.com/amberpixels/f10/cli/internal/remote"
	"github.com/amberpixels/f10/cli/internal/storage"
	"github.com/amberpixels/f10/cli/internal/target"
	"github.com/amberpixels/f10/cli/internal/yamledit"
)

// An Entry is one setting of the schema in one place it can be written in,
// set or not, with what a page needs to offer a change of it.
type Entry struct {
	Value

	Group string
	// Part is a title within the group, and Words the values of a choice in
	// words
	Part  string
	Words map[string]facts.Word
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
	// NoControl says one control cannot hold it, or none is offered yet
	NoControl bool
	// Idle is why the setting changes nothing now, "" when it does
	Idle string
	// Fallback is what applies once the file a change goes to no longer sets
	// it, nil where that file does not
	Fallback *Value
	// Parts is the value in parts, as JSON that a change takes too, "" for a
	// value that has none
	Parts string
	// Steps are what a flow can be made of, and Keys what the models map can
	// name, on the entry of the whole map
	Steps []facts.Step
	Keys  []facts.AgentKey

	// where the setting is in the lists of the view, and whether the schema
	// shares its value
	key, file string
	shared    bool
	needs     *facts.Need
}

// ForAPI is the view with every setting of the schema and the marks of the
// files. The marks are taken before the settings are read. An edit in between
// then leaves a mark too old, which refuses a save. A mark too new would let
// the save undo that edit.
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

const keyAgents = "agents"

type describer struct {
	ctx     context.Context //nolint:containedctx // one read's worth of state
	t, main *target.Target
	userDir string
	checked map[string]string
	files   map[string][]byte
}

func newDescriber(ctx context.Context, t *target.Target) *describer {
	d := &describer{ctx: ctx, t: t, main: t, checked: map[string]string{}, files: map[string][]byte{}}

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

	e := d.entry(p, v, user)
	e.Idle = d.idle(p, user)

	switch p.Dotted() {
	case keyFlows:
		e.Steps = d.t.Effective.StepsFor(d.t.Layout.ProjectLayers(), edition.From(d.ctx))
	case keyAgents:
		var set []string
		for _, one := range v.Entries {
			set = append(set, strings.TrimPrefix(one.Name, p.Named+"."))
		}

		e.Keys = facts.AgentKeys(set)
	}

	if !e.NoControl {
		e.Fallback = d.fallback(p, v)
	}

	return e
}

// idle is what the setting waits for, "" where it counts.
func (d *describer) idle(p facts.Place, user bool) string {
	if p.Needs == nil {
		return ""
	}

	v, err := Get(d.ctx, d.t, p.Needs.Name, user)
	if err != nil || p.Needs.Met(v.Text) {
		return ""
	}

	return p.Needs.Words
}

// fallback is what applies with the setting taken out of the file a change
// goes to. The edition, the person or a check of the project may then decide
// it, so the settings are built again without it.
func (d *describer) fallback(p facts.Place, now Value) *Value {
	w := writer{ctx: d.ctx, place: p, main: d.main, userDir: d.userDir}
	path := w.path()
	back := valueOf(p)

	if p.File != "" {
		if !now.Origin.Declared() {
			return nil
		}

		if back.Text = p.Default; back.Text == "" {
			back.Note = noteOf(p)
		}

		return &back
	}

	data, ok := d.files[path]
	if !ok {
		data, _ = os.ReadFile(path)
		d.files[path] = data
	}

	head, block, tail, err := splitFile(path, data)
	if err != nil {
		return nil
	}

	root, err := yamledit.Parse(block)
	if err != nil || yamledit.Lookup(root, p.PathIn(root)) == nil {
		return nil
	}

	edited, err := yamledit.Unset(block, p.PathIn(root))
	if err != nil {
		return nil
	}

	eff := facts.BuildWith(
		d.main.Layout, d.main.Probes, d.userDir, facts.Files{path: slices.Concat(head, edited, tail)},
	)
	back.Text, back.Origin = inForce(d.ctx, d.main, eff, p)
	back.File = fileOf(back.Origin, layersOf(d.main.Layout))

	if back.Text == "" {
		back.Note = noteOf(p)
	}

	return &back
}

func (d *describer) entry(p facts.Place, v Value, user bool) Entry {
	w := writer{ctx: d.ctx, place: p, main: d.main, userDir: d.userDir}
	e := Entry{
		Value: v, Group: p.Section(p.File != ""), Part: p.Part, Words: p.Words, NoControl: !p.HasControl(),
		Asks: p.Asks, Person: p.File != "", Writes: w.path(), Cannot: d.cannot(w),
		Parts: facts.PartsOf(p.Kind, v.Text),
		key:   p.Dotted(), file: p.File, shared: p.Shared, needs: p.Needs,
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

// listed is where shown lists the settings of e's place.
func listed(e Entry, shown *View) []Setting {
	if !e.Person {
		return shown.Facts
	}

	for _, f := range shown.Machine {
		if f.Name == e.file {
			return f.Settings
		}
	}

	return nil
}

// sharedIdle is e.Idle for another device. Whether a setting counts tells
// the value of another one, so it is said only where that one is told.
func sharedIdle(e Entry, shown *View) string {
	if e.needs == nil {
		return ""
	}

	p, err := facts.Find(e.needs.Name, e.Person)
	if err != nil {
		return ""
	}

	list := listed(e, shown)
	if i := slices.IndexFunc(list, func(s Setting) bool { return s.Key == p.Dotted() }); i >= 0 {
		if list[i].Withheld {
			return ""
		}

		return e.Idle
	}

	// a file with a mistake in it can hide what it sets
	if slices.ContainsFunc(shown.Problems, func(p facts.Problem) bool { return p.Error }) {
		return ""
	}

	for _, f := range shown.Machine {
		if f.Name == e.file && len(f.Problems) > 0 {
			return ""
		}
	}

	return e.Idle
}

// forDevice is list as another device reads it. The schema's words are the
// same on every machine. A value comes only where the lists of shown, which
// are cut already, tell it too. A map has none, because its text can hold
// what those lists leave out, such as a service's env.
func forDevice(list []Entry, shown *View) []Entry {
	told := func(e Entry) bool {
		if !e.Kind.Single() {
			return false
		}

		list := listed(e, shown)
		i := slices.IndexFunc(list, func(s Setting) bool { return s.Key == e.key })
		if i < 0 {
			return e.shared && e.Origin.Kind == facts.OriginDefault
		}

		return !list[i].Withheld
	}

	out := make([]Entry, 0, len(list))

	for _, e := range list {
		cut := Entry{
			Name:        e.Name,
			Label:       e.Label,
			About:       e.About,
			Kind:        e.Kind,
			Default:     e.Default,
			DefaultNote: e.DefaultNote,
			Places:      e.Places,
			ByHand:      e.ByHand,
			Origin:      sharedOrigin(e.Origin),
			File:        baseOf(e.File),
			Group:       e.Group,
			Part:        e.Part,
			Words:       e.Words,
			NoControl:   e.NoControl,
			Idle:        sharedIdle(e, shown),
			Asks:        e.Asks,
			Person:      e.Person,
			Cannot:      remote.OnlyHere(),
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
