package settings

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"go.yaml.in/yaml/v3"

	"github.com/amberpixels/f10/cli/internal/atlas"
	"github.com/amberpixels/f10/cli/internal/edition"
	"github.com/amberpixels/f10/cli/internal/facts"
	"github.com/amberpixels/f10/cli/internal/flock"
	"github.com/amberpixels/f10/cli/internal/fsx"
	"github.com/amberpixels/f10/cli/internal/layout"
	"github.com/amberpixels/f10/cli/internal/probe"
	"github.com/amberpixels/f10/cli/internal/remote"
	"github.com/amberpixels/f10/cli/internal/scope"
	"github.com/amberpixels/f10/cli/internal/storage"
	"github.com/amberpixels/f10/cli/internal/target"
	"github.com/amberpixels/f10/cli/internal/yamledit"
)

// A Change is one setting to write or to take out.
type Change struct {
	Name  string
	Value string
	Unset bool
	User  bool // in the user's own file, not in the project's
	Yes   bool // the question the change asks was answered
	// Mark is the file's mark when the caller read it. Nothing is written when
	// the file has another one by now. A caller that reads and writes at once
	// leaves it empty
	Mark string
	// Rename is the new name of a flow, and Value then its steps, "" for the
	// ones it has. What names the flow follows.
	Rename string

	try bool // stop before the write
}

// Changed is what a change did.
type Changed struct {
	Name string `json:"name"`
	File string `json:"file"`
	// Old and New are what the file says, "" for nothing. Either can be
	// given to a change again.
	Old string `json:"old"`
	New string `json:"new"`
	// Written is false when the file said so already.
	Written bool `json:"written"`
	// Now is what is in force after it, which another file may still decide.
	Now   Value    `json:"now"`
	Notes []string `json:"notes,omitempty"`
	// Mark is the mark of the file as this left it, never of an edit after it
	Mark string `json:"-"`
}

// A StaleError is a change made for a file that changed since the caller
// read it.
type StaleError struct {
	Now  Entry // the setting as it stands
	File FileMark
}

func (e *StaleError) Error() string {
	return filepath.Base(e.File.File) + " changed since it was read, so nothing was written"
}

// An AskError is a change that somebody has to agree to first.
type AskError struct {
	Words []string

	notes []string
}

func (e *AskError) Error() string { return strings.Join(e.Words, " ") }

// lockWait is how long a change waits for another one.
const lockWait = 5 * time.Second

// errMoved is a file somebody saved between the read and the write.
var errMoved = errors.New("the file changed while this was being written; try again")

// Apply makes the change for the project in dir. A project's settings go to
// its main checkout, from any of its worktrees. A file with a mistake in it
// is left alone, and so is one the change would put a mistake in.
//
//nolint:lostfield // makes a change and reports it, and converts nothing
func Apply(ctx context.Context, dir string, c Change) (Changed, error) {
	p, err := facts.Find(c.Name, c.User)
	if mistake := errors.Unwrap(err); mistake != nil {
		// a map refused the last part of the name, such as a new flow's
		return Changed{}, wrongName(c.Name, mistake, err)
	} else if err != nil {
		return Changed{}, err
	}

	here, err := target.At(ctx, dir, false, "config")
	if err != nil {
		return Changed{}, err
	}

	w := writer{ctx: ctx, change: c, place: p}

	// the check is the main checkout's, because a worktree's own layer could
	// hide what the change does everywhere else
	if w.main, err = mainOf(ctx, here); err != nil {
		return Changed{}, err
	}

	if w.userDir, err = storage.UserFilesDir(); err != nil && p.File != "" {
		return Changed{}, err
	}

	if err := w.renamable(); err != nil {
		return Changed{}, err
	}

	out, err := w.write()

	if stale, ok := errors.AsType[*StaleError](err); ok {
		stale.Now = EntryOf(ctx, here.Reread(ctx), c.Name, c.User)
	}

	if err != nil {
		return Changed{}, err
	}

	if c.try {
		return out, nil
	}

	after, err := target.At(ctx, dir, false, "config")
	if err != nil {
		return Changed{}, err
	}

	// what is in force in the project, also for a write to the user's file
	if out.Now, err = Get(ctx, after, c.now(), c.User && !p.Project); err != nil {
		return Changed{}, err
	}

	if by := out.Now.Origin; out.Written && !c.Unset && by.Declared() && out.Now.File != out.File {
		out.Notes = append(out.Notes, notInForce(by, out.Now.File))
	}

	return out, nil
}

// now is the setting's name once the change is made.
func (c Change) now() string {
	if c.Rename != "" {
		return keyFlows + "." + c.Rename
	}

	return c.Name
}

// notInForce says whose value wins over the one just written.
func notInForce(by facts.Origin, file string) string {
	switch {
	case by.Layer == edition.BakedLayer:
		return "the edition sets it, and that value applies here"
	case by.ByUser():
		return "your own " + file + " still applies here"
	}

	return file + " sets it too, and that value applies here"
}

type writer struct {
	ctx     context.Context //nolint:containedctx // one call's worth of state
	change  Change
	place   facts.Place
	main    *target.Target
	userDir string
	value   *yaml.Node
	users   []flowUser // the branches that name a renamed flow
}

// path is the file the setting is written in.
func (w *writer) path() string {
	if w.place.File != "" {
		return userPath(w.userDir, w.place.File)
	}

	return projectPath(w.main)
}

// ready is why no value at all can be written, before the file is read.
func (w *writer) ready() error {
	switch p := w.place; {
	case p.ByHand != "":
		return fmt.Errorf("%s is changed by hand, because %s: edit %s", p.Named, p.ByHand, w.path())
	case p.File == "" && !fsx.IsFile(w.path()):
		return fmt.Errorf("this project has no project.md yet: run `%s init` first", edition.CLI())
	}

	return nil
}

func (w *writer) write() (Changed, error) {
	p, path := w.place, w.path()

	lock := w.main.Layout.StorageRoot.SettingsLock()
	if p.File != "" {
		lock = filepath.Join(w.userDir, "settings.lock")
	}

	if err := w.ready(); err != nil {
		return Changed{}, err
	}

	if !w.change.Unset && (w.change.Rename == "" || w.change.Value != "") {
		value, err := p.Kind.Parse(w.change.Value)
		if err != nil {
			return Changed{}, wrongValue(p.Named, err, fmt.Errorf("%s: %w", p.Named, err))
		}

		w.value = value
	}

	if p.File == facts.UserRemoteFile {
		return w.writeRemote(path)
	}

	if w.change.try {
		return w.once(path)
	}

	release, err := flock.Wait(lock, lockWait)
	if err != nil {
		return Changed{}, err
	}
	defer release()

	out, err := w.once(path)
	if errors.Is(err, errMoved) {
		out, err = w.once(path)
	}

	return out, err
}

// once reads the file, changes it and puts it back, all of it or nothing.
func (w *writer) once(path string) (Changed, error) {
	p := w.place
	out := Changed{Name: p.Named, File: path}

	data, err := os.ReadFile(path)
	missing := errors.Is(err, fs.ErrNotExist)

	if err != nil && !missing {
		return out, err
	}

	if err := w.stale(path, data, missing); err != nil {
		return out, err
	}

	out.Mark = markOf(data, missing)

	before, err := w.check(path, data, missing)
	if err != nil {
		return out, brokenError(path, err.Error())
	}

	head, block, tail, err := splitFile(path, data)
	if err != nil {
		return out, brokenError(path, err.Error())
	}

	root, err := yamledit.Parse(block)
	if err != nil {
		return out, brokenError(path, err.Error())
	}

	at := p.PathIn(root)
	old := yamledit.Lookup(root, at)
	if old != nil {
		out.Old = p.Kind.Format(old)
	}

	if err := w.refuseMoment(root); err != nil {
		return out, err
	}

	edited := block

	switch {
	case w.change.Unset:
		edited, err = yamledit.Unset(block, at)
	case w.value == nil: // it keeps its steps and takes a new name
		out.New = out.Old
	default:
		value := facts.Like(p.Kind, w.value, old)
		out.New = p.Kind.Format(value)

		if note, same := w.baked(before.project, old); same {
			out.New = out.Old
			out.Notes = append(out.Notes, note)

			return out, nil
		}

		edited, err = yamledit.Set(block, at, value)
	}

	if err == nil && w.change.Rename != "" {
		edited, err = w.rename(edited)
	}

	if err != nil {
		if errors.Is(err, yamledit.ErrLayout) {
			return out, fmt.Errorf("%s is %w: edit it by hand in %s", p.Named, yamledit.ErrLayout, path)
		}

		return out, fmt.Errorf("%s: %w", p.Named, err)
	}

	if bytes.Equal(edited, block) {
		return out, nil
	}

	// under a new name the flow still has its comment
	if w.change.Rename == "" {
		out.Notes = append(out.Notes, commentsLeft(block, edited, at)...)
	}

	text := slices.Concat(head, edited, tail)

	after, err := w.check(path, text, false)
	if err != nil {
		return out, wrongFile(edited, strings.Split(err.Error(), "\n"),
			fmt.Errorf("nothing was written, because %s would then be wrong:\n%w", filepath.Base(path), err))
	}

	for _, problem := range after.elsewhere {
		if !slices.Contains(before.elsewhere, problem) {
			return out, wrongFile(edited, []string{problem},
				fmt.Errorf("nothing was written, because this project would then be wrong:\n%s", problem))
		}
	}

	for _, problem := range after.problems {
		if slices.Contains(before.problems, problem) {
			continue
		}

		if p.File != "" && !p.Project {
			return out, fmt.Errorf(
				"nothing was written, because %s would then be wrong:\n%s",
				filepath.Base(path),
				problem,
			)
		}

		out.Notes = append(out.Notes, problem)
	}

	leaving, err := w.leaveFlows(before, after)
	if err != nil {
		return out, err
	}

	if words := slices.Concat(leaving, w.asks(before, after)); len(words) > 0 && !w.change.Yes {
		return out, &AskError{Words: words, notes: out.Notes}
	}

	if w.change.try {
		return out, nil
	}

	out.Written, out.Mark = true, markOf(text, false)

	if err := replaceFile(path, data, missing, text); err != nil {
		return out, err
	}

	if w.change.Rename != "" {
		out.Notes = append(out.Notes, w.carry()...)
	}

	return out, nil
}

// commentsLeft names each comment that stood above a key the change took
// out. It stays, because nobody but its writer knows whose it is.
func commentsLeft(block, edited []byte, at []string) []string {
	was, err := yamledit.Parse(block)
	if err != nil {
		return nil
	}

	is, err := yamledit.Parse(edited)
	if err != nil {
		return nil
	}

	gone := [][]string{}

	switch old := yamledit.Lookup(was, at); {
	case old == nil:
	case yamledit.Lookup(is, at) == nil:
		gone = append(gone, at)
	default:
		for _, key := range keysOf(old) {
			if path := append(slices.Clone(at), key); yamledit.Lookup(is, path) == nil {
				gone = append(gone, path)
			}
		}
	}

	var notes []string

	for _, path := range gone {
		lines := yamledit.CommentAbove(block, path)
		// a map left empty goes with all that was in it
		if len(lines) == 0 || !bytes.Contains(edited, []byte(lines[len(lines)-1])) {
			continue
		}

		notes = append(notes, fmt.Sprintf(
			"the comment above %s stays in the file: %s", path[len(path)-1], strings.Join(lines, " "),
		))
	}

	return notes
}

// stale refuses the change when the caller read another text than data. It
// runs under the lock, on the very text the change is made to.
func (w *writer) stale(path string, data []byte, missing bool) error {
	if now := markOf(data, missing); w.change.Mark != "" && w.change.Mark != now {
		return &StaleError{File: FileMark{File: path, Mark: now}}
	}

	return nil
}

// refuseMoment stops one moment's status from turning every status write
// back on.
func (w *writer) refuseMoment(root *yaml.Node) error {
	if len(w.place.Path) < 3 || w.change.Unset {
		return nil
	}

	above := w.place.Path[:len(w.place.Path)-1]
	if n := yamledit.Lookup(root, above); n != nil && n.Kind == yaml.ScalarNode && n.Value == "off" {
		key := strings.Join(above, ".")

		return fmt.Errorf("%s is off, so it holds no %s: run `%s config unset %s` first",
			key, w.place.Path[len(w.place.Path)-1], edition.CLI(), key)
	}

	return nil
}

// baked says the edition sets the same value already. A copy of it would
// turn into a contradiction the day the edition changes it.
func (w *writer) baked(eff *facts.Effective, old *yaml.Node) (string, bool) {
	if w.place.File != "" || old != nil {
		return "", false
	}

	n, origin := eff.Written(w.place)
	if n == nil || origin.Layer != edition.BakedLayer || w.place.Kind.Format(n) != w.place.Kind.Format(w.value) {
		return "", false
	}

	return "the edition sets this value already, so nothing was written", true
}

// checked is what a file's text makes of the settings.
type checked struct {
	project *facts.Effective // the project as it would read
	alone   *facts.Effective // the user's files with no project over them
	// problems are what is wrong and still lets the file be used
	problems []string
	// elsewhere are errors in another file, such as a project that names a
	// pace of the user's
	elsewhere []string
}

// check loads the settings with the file read as text. The error is what
// keeps this file from being used.
func (w *writer) check(path string, text []byte, missing bool) (checked, error) {
	files := facts.Files{path: text}
	if missing {
		files = nil
	}

	var out checked

	if w.place.File != "" && !w.place.Project {
		problems, err := w.checkUser(path, text)
		out.problems = problems

		return out, err
	}

	lay := w.main.Layout
	out.project = facts.BuildWith(lay, w.main.Probes, w.userDir, files)
	out.project.CheckEdition(edition.From(w.ctx))

	if w.place.File != "" {
		out.alone = facts.BuildWith(
			&layout.Layout{Project: "none", StorageRoot: storage.Root(w.userDir), Layering: layout.LayeringExtends},
			&probe.Probes{CLI: probe.Signal{Value: "gh"}}, w.userDir, files,
		)
	}

	var bad []string

	for _, problem := range out.project.Problems {
		// what the merged layers show names no path
		own := problem.File == path || problem.Project == path || w.place.File == "" && problem.Project == "project.md"

		switch {
		case problem.Error && own && !problem.Edition:
			bad = append(bad, problem.Message)
		case problem.Error:
			out.elsewhere = append(out.elsewhere, problem.Message)
		default:
			out.problems = append(out.problems, problem.Message)
		}
	}

	if len(bad) > 0 {
		return out, errors.New(strings.Join(bad, "\n"))
	}

	return out, nil
}

// checkUser checks a file that only the user has. A wrong group stands
// beside the file's other settings, which are in use.
func (w *writer) checkUser(path string, text []byte) ([]string, error) {
	switch w.place.File {
	case facts.UserAtlasFile:
		var decl atlas.Declared
		if _, err := facts.DecodeUserFile(path, text, &decl); err != nil {
			return nil, err
		}

		return nil, decl.Check()
	case facts.UserInboxFile:
		// its reports key is the project's to override, and checked with it
		files := facts.Files{path: text}
		for _, problem := range facts.BuildWith(w.main.Layout, w.main.Probes, w.userDir, files).Problems {
			if problem.File == path {
				return nil, errors.New(problem.Message)
			}
		}

		return nil, nil
	default:
		return scope.CheckUserFile(path, text)
	}
}

// asks is what to say before the change. The setting has words for the value
// that comes into force. One more line says that a run can now end in a merge
// and could not before.
func (w *writer) asks(before, after checked) []string {
	if before.project == nil {
		return nil
	}

	var words []string

	was, _ := before.project.InForce(w.place)
	is, _ := after.project.InForce(w.place)

	if ask := w.place.Asks[is]; ask != "" && was != is {
		words = append(words, ask)
	}

	merges := newly(before.project.Finishes(), after.project.Finishes())
	if before.alone != nil {
		merges = append(merges, newly(before.alone.Finishes(), after.alone.Finishes())...)
	}

	// a flow that merges at the pace in use needs no line for each other pace
	whole := slices.Clone(merges)
	merges = slices.DeleteFunc(merges, func(m string) bool {
		name, _, paced := strings.Cut(m, " at pace ")

		return paced && slices.Contains(whole, name)
	})

	if len(merges) > 0 {
		slices.Sort(merges)
		merges = slices.Compact(merges)
		words = append(
			words,
			"A run will now merge its PR by itself, with nobody asked: "+strings.Join(merges, ", ")+".",
		)
	}

	return words
}

func newly(before, after map[string]bool) []string {
	var out []string

	for name := range after {
		if !before[name] {
			out = append(out, name)
		}
	}

	return out
}

// writeRemote changes the listener's setting, which is JSON and which
// `f10 remote` writes too.
func (w *writer) writeRemote(path string) (Changed, error) {
	key := w.place.Path[0]
	out := Changed{Name: w.place.Named, File: path}

	if err := remoteBroken(path); err != nil {
		return out, brokenError(path, err.Error())
	}

	if w.change.try {
		keys, err := remote.ReadKeys(filepath.Dir(path))
		if err == nil {
			_, err = w.editRemote(&out, key, keys)
		}

		return out, err
	}

	text, err := remote.Edit(filepath.Dir(path), func(raw []byte, keys map[string]json.RawMessage) (bool, error) {
		if err := w.stale(path, raw, raw == nil); err != nil {
			return false, err
		}

		out.Mark = markOf(raw, raw == nil)

		return w.editRemote(&out, key, keys)
	})
	if err != nil {
		return out, err
	}

	if text == nil {
		return out, nil
	}

	out.Written, out.Mark = true, markOf(text, false)

	note := "a running daemon takes it within a minute"
	if key == "local_port" {
		note = edition.CLI() + " web keeps its port until the daemon starts again"
	}

	out.Notes = append(out.Notes, note)

	return out, nil
}

// editRemote makes the change in keys, and answers false where they say so
// already.
func (w *writer) editRemote(out *Changed, key string, keys map[string]json.RawMessage) (bool, error) {
	was, is := w.place.Default, w.place.Default

	raw, had := keys[key]
	if had {
		out.Old = remoteText(raw)
		was = out.Old
	}

	if w.change.Unset {
		delete(keys, key)
	} else {
		out.New = w.value.Value
		is = out.New

		// a number, else on or off
		keys[key] = json.RawMessage(strconv.FormatBool(out.New == "on"))
		if n, err := strconv.Atoi(out.New); err == nil {
			keys[key] = json.RawMessage(strconv.Itoa(n))
		}
	}

	if had == !w.change.Unset && out.Old == out.New {
		return false, nil
	}

	if ask := w.place.Asks[is]; ask != "" && was != is && !w.change.Yes {
		return false, &AskError{Words: []string{ask}}
	}

	return true, nil
}

// remoteBroken is what keeps the listener's setting from being read.
func remoteBroken(path string) error {
	_, err := remote.ReadConfig(filepath.Dir(path))

	return err
}

// splitFile is a settings file as the text before its YAML, the YAML and
// the text after it. A file without the block gets one on top.
func splitFile(path string, data []byte) ([]byte, []byte, []byte, error) {
	block, body, ok := layout.SplitFrontmatter(data)
	if ok {
		start := bytes.IndexByte(data, '\n') + 1

		return data[:start:start], block, data[start+len(block):], nil
	}

	if first, _, _ := bytes.Cut(data, []byte("\n")); strings.TrimSpace(string(first)) == "---" {
		return nil, nil, nil, fmt.Errorf("%s opens a block of settings with --- and never closes it", path)
	}

	return []byte("---\n"), nil, append([]byte("---\n"), body...), nil
}

// replaceFile puts text in the file's place in one step, unless it no longer
// holds what was read. A link stays one, and the file keeps its mode.
func replaceFile(path string, read []byte, missing bool, text []byte) error {
	mode := os.FileMode(0o600)

	if linked, err := filepath.EvalSymlinks(path); err == nil {
		path = linked
	}

	if fi, err := os.Stat(path); err == nil {
		mode = fi.Mode().Perm()
	}

	now, err := os.ReadFile(path)
	if missing != errors.Is(err, fs.ErrNotExist) || err == nil && !bytes.Equal(now, read) {
		return errMoved
	}

	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		return err
	}

	return fsx.WriteFile(path, text, mode)
}
