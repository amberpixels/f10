package explainrun

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/amberpixels/f10/cli/internal/explain"
	"github.com/amberpixels/f10/cli/internal/gitx"
	"github.com/amberpixels/f10/cli/internal/ref"
	"github.com/amberpixels/f10/cli/internal/reviews"
	"github.com/amberpixels/f10/cli/internal/storage"
	"github.com/amberpixels/f10/cli/internal/target"
	"github.com/amberpixels/f10/cli/internal/taskwrite"
)

// A Subject is what to explain. Exactly one field is set.
type Subject struct {
	Text    string // read by classify
	Task    string
	Request int
	File    *File
}

// A File is one of a task's files, already read by the caller, which knows
// how such a file is named.
type File struct {
	Task, Kind, Name, Title string
	Content                 []byte
}

// An InvalidError is a subject that cannot be explained as given.
type InvalidError struct{ msg string }

func (e InvalidError) Error() string { return e.msg }

func invalid(format string, a ...any) error { return InvalidError{fmt.Sprintf(format, a...)} }

// maxText bounds a subject and the words around it, and maxQuestion a question.
const (
	maxText     = 500
	maxQuestion = 4000
)

// maxDiff is how much of a diff a run is given.
const maxDiff = 2 << 20

// A material is a subject with all a run is given to explain it.
type material struct {
	about   string // the same subject has the same one, whatever its title is now
	subject string // in words
	dir     string // the checkout to read
	meta    explain.Meta
	files   map[string]string // the inputs, by file name
	change  bool              // explained as what it was and what it is now
	notes   []string          // what the run must know of its inputs
	// given is a hash of the inputs, "" for a thing, which the code alone says
	given string
	// tree says uncommitted work in dir is part of what is explained
	tree bool
}

func classify(t *target.Target, text string) (Subject, error) {
	text = strings.Join(strings.Fields(text), " ")

	switch {
	case text == "":
		return Subject{}, invalid("name what to explain")
	case len(text) > maxText:
		return Subject{}, invalid("name what to explain in under %d characters", maxText)
	}

	if n := reviews.PullNumberOf(text); n > 0 {
		return Subject{Request: n}, nil
	}

	if !strings.Contains(text, " ") {
		id := ref.Matcher(t.Effective.IDPrefix)(text)
		if strings.EqualFold(id, text) || strings.Contains(text, "://") {
			return Subject{Task: text}, nil
		}
	}

	return Subject{Text: text}, nil
}

// pathOf is text as a path from the repository's root, "" for one that names
// none. One that leads out of the checkout is refused, through a link too.
func pathOf(ctx context.Context, t *target.Target, text string) (string, error) {
	if rel, ok := reviews.RepoPath(ctx, t.Dir, text); ok {
		return rel, nil
	}

	outside := filepath.IsAbs(text) || strings.HasPrefix(text, "~") ||
		slices.Contains(strings.Split(filepath.ToSlash(text), "/"), "..")

	if !outside {
		_, err := os.Lstat(filepath.Join(t.Dir, text))
		outside = err == nil
	}

	if outside {
		return "", invalid("%s is not in this project's checkout", text)
	}

	return "", nil
}

// gather reads what subject needs before a model sees it. The run has no
// shell and no network, so a diff, a task's text and a plan are read here.
func gather(ctx context.Context, t *target.Target, s Subject) (material, error) {
	if s.Text != "" {
		var err error
		if s, err = classify(t, s.Text); err != nil {
			return material{}, err
		}
	}

	switch {
	case s.File != nil:
		return gatherFile(ctx, t, *s.File)
	case s.Request > 0:
		return gatherRequest(ctx, t, s.Request)
	case s.Task != "":
		return gatherTask(ctx, t, s.Task)
	case s.Text != "":
		return gatherThing(ctx, t, s.Text)
	}

	return material{}, invalid("name what to explain")
}

func gatherThing(ctx context.Context, t *target.Target, text string) (material, error) {
	rel, err := pathOf(ctx, t, text)
	if err != nil {
		return material{}, err
	}

	m := material{about: "text " + strings.ToLower(text), subject: text, dir: t.Dir, tree: true}
	if rel != "" {
		m.about, m.subject, m.meta.Paths = "path "+rel, rel, []string{rel}
	}

	if err := reviews.LocateHere(ctx, t.Dir, &m.meta); err != nil {
		return m, err
	}

	m.meta.Uncommitted, err = dirty(ctx, t.Dir, nil)

	return m, err
}

// FileOf is the task's file an explain's about names, not read, and false for
// an about of anything else.
func FileOf(about string) (File, bool) {
	part := strings.SplitN(about, " ", 4)
	if len(part) != 4 || part[0] != "file" {
		return File{}, false
	}

	return File{Task: part[1], Kind: part[2], Name: part[3]}, true
}

func gatherFile(ctx context.Context, t *target.Target, f File) (material, error) {
	m := material{
		about:   strings.Join([]string{"file", f.Task, f.Kind, f.Name}, " "),
		subject: f.Task + ": " + f.Title,
		dir:     t.Dir,
		files:   map[string]string{"file.md": string(f.Content)},
	}
	if err := reviews.LocateHere(ctx, t.Dir, &m.meta); err != nil {
		return m, err
	}

	// the file is what is explained, and it is read whole
	m.meta.Task, m.meta.Uncommitted = f.Task, false
	m.given = hashOf("", m.files)

	return m, nil
}

func gatherTask(ctx context.Context, t *target.Target, typed string) (material, error) {
	r, err := t.Reference(ctx, typed)
	if err != nil {
		return material{}, invalid("%v", err)
	}

	r = r.Head()

	doc, err := taskwrite.Read(ctx, t, r)
	if err != nil {
		return material{}, err
	}

	m := material{
		about:   "task " + r.ID,
		subject: titleOf(doc, r.ID),
		change:  true,
		files:   map[string]string{"task.md": doc},
	}
	addPlan(&m, t.Layout.StorageRoot, r.ID)

	c, err := reviews.ReadChange(ctx, t, r.ID, io.Discard)
	if _, ok := errors.AsType[reviews.NotStartedError](err); ok {
		m.dir = t.Dir
		m.notes = append(
			m.notes,
			"Nothing of this task is built yet. Explain what it will change, from its text and its plan.",
		)

		if err := reviews.LocateHere(ctx, t.Dir, &m.meta); err != nil {
			return m, err
		}

		m.meta.Task, m.given = r.ID, hashOf("", m.files)

		return m, nil
	}

	if err != nil {
		return m, err
	}

	addChange(&m, c)
	m.meta.Task = r.ID

	return m, nil
}

func gatherRequest(ctx context.Context, t *target.Target, n int) (material, error) {
	c, err := reviews.ReadChange(ctx, t, "#"+strconv.Itoa(n), io.Discard)
	if err != nil {
		return material{}, err
	}

	m := material{
		about: "request " + strconv.Itoa(n), subject: fmt.Sprintf("PR #%d: %s", n, c.Title), change: true,
		files: map[string]string{"request.md": "# " + c.Title + "\n\n" + c.Body + "\n"},
	}

	if id := c.At.Task; id != "" {
		// the request says enough where its task cannot be read
		if r, err := t.Reference(ctx, id); err == nil {
			if doc, err := taskwrite.Read(ctx, t, r); err == nil {
				m.files["task.md"] = doc
			}
		}

		addPlan(&m, t.Layout.StorageRoot, id)
	}

	addChange(&m, c)

	return m, nil
}

// addPlan adds a task's plan, the archived one once the task finished.
func addPlan(m *material, root storage.Root, id string) {
	for _, p := range []string{root.Plan(id), filepath.Join(root.Archive(), id+".md")} {
		if text, err := os.ReadFile(p); err == nil {
			m.files["plan.md"] = string(text)

			return
		}
	}
}

func addChange(m *material, c reviews.Change) {
	m.dir, m.meta, m.tree = c.Dir, c.At, c.Local

	// named in a file of their own, so a file's name is material and not prompt
	if len(c.New) > 0 {
		m.files["new-files.txt"] = strings.Join(c.New, "\n") + "\n"
		m.notes = append(
			m.notes,
			"new-files.txt names files of this change that no diff shows, as git does not track them yet. "+
				"Read the ones that matter in the checkout: they are part of the change.",
		)
	}

	diff := c.Diff
	m.given = hashOf(c.Head, m.files, map[string]string{"change.diff": diff})

	switch {
	case diff == "" && len(c.New) > 0:
		return
	case diff == "":
		m.notes = append(m.notes, "The change is empty: it has no diff against its base. Say so.")

		return
	case len(diff) > maxDiff:
		diff = strings.ToValidUTF8(diff[:maxDiff], "")
		m.notes = append(
			m.notes,
			"change.diff is cut: the change is larger than what is given. Say that it was not read whole.",
		)
	}

	m.files["change.diff"] = diff

	if !c.Local {
		m.notes = append(
			m.notes,
			"The checkout may not hold this change. Trust change.diff over the files where they differ.",
		)
	}
}

func hashOf(head string, sets ...map[string]string) string {
	h := sha256.New()
	fmt.Fprintf(h, "%s\n", head)

	for _, files := range sets {
		for _, name := range slices.Sorted(maps.Keys(files)) {
			fmt.Fprintf(h, "%s %d\n%s\n", name, len(files[name]), files[name])
		}
	}

	return hex.EncodeToString(h.Sum(nil))[:32]
}

// titleOf is a task's `id: title`, from the heading its text opens with.
func titleOf(doc, id string) string {
	first, _, _ := strings.Cut(strings.TrimSpace(doc), "\n")

	title, ok := strings.CutPrefix(first, "# ")
	if !ok || strings.TrimSpace(title) == "" {
		return id
	}

	if title = strings.TrimSpace(title); strings.HasPrefix(strings.ToLower(title), strings.ToLower(id)) {
		return title
	}

	return id + ": " + title
}

// dirty reports uncommitted work in dir, under paths when it names any. The
// project's own records are not work: a public project's newest one waits for
// a commit, and it says nothing of the code.
func dirty(ctx context.Context, dir string, paths []string) (bool, error) {
	if len(paths) == 0 {
		paths = []string{"."}
	}

	lines, err := gitx.StatusPaths(ctx, dir, append(slices.Clone(paths), ":(exclude)"+storage.DirName)...)

	return len(lines) > 0, err
}
