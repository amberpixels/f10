package asks

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"go.yaml.in/yaml/v3"

	"github.com/amberpixels/f10/cli/internal/edition"
	"github.com/amberpixels/f10/cli/internal/fsx"
)

const (
	dirEnv      = "F10_INBOX_DIR"
	ext         = ".yaml"
	answeredDir = "answered"
	claimDir    = "claims"
	// keepAnswered is how long a task's newest answered ask stays, for every
	// other way in to show it closed. Its history stays for good
	keepAnswered = 7 * 24 * time.Hour
)

// ClosedError is an ask no longer open: another way in answered it first.
type ClosedError struct {
	By string
	At time.Time
}

func (e ClosedError) Error() string {
	if e.By == "" {
		return "no open ask"
	}

	return "already answered " + Way(e.By) + " at " + e.At.Local().Format("15:04")
}

// Way names a way in for a sentence: `in its pane`, `with f10 inbox`.
func Way(by string) string {
	switch by {
	case ByPane:
		return "in its pane"
	case ByAsks:
		return "with " + edition.CLI() + " inbox"
	case BySkill:
		return "with " + edition.SkillPrefix() + "inbox"
	case ByDrive:
		return "with " + edition.CLI() + " start --answer"
	case ByCancelled:
		return "by stopping its batch"
	case ByAPI:
		return "through the f10 API"
	case ByGone:
		return "by its agent going on or ending"
	}

	return "by " + by
}

// Dir is the inbox of ctx's edition.
func Dir(ctx context.Context) string { return DirOf(edition.From(ctx)) }

// DirOf is e's inbox: F10_INBOX_DIR for every edition, else
// ~/.claude/<edition>/inbox, beside the run state and outside every project.
func DirOf(e edition.Edition) string {
	if d := os.Getenv(dirEnv); d != "" {
		return d
	}

	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}

	return filepath.Join(e.StateHome(home), "inbox")
}

// editionOf is the edition whose inbox dir is, so its events go to that
// edition's ledger. An overridden or unknown dir is the process's.
func editionOf(dir string) edition.Edition {
	if e, err := edition.Parse(filepath.Base(filepath.Dir(dir))); err == nil && DirOf(e) == dir {
		return e
	}

	return edition.Process()
}

// ProjectHash names a project by its storage root: the prefix of every ask
// key under it, which the status line globs without opening a file.
func ProjectHash(root string) string {
	sum := sha256.Sum256([]byte(root))

	return hex.EncodeToString(sum[:4])
}

// Key names an ask by its project's hash and its subject. The hash keeps two
// projects' FT-1 apart.
func Key(root, task string) string {
	return ProjectHash(root) + "-" + strings.ToUpper(task)
}

// Key is the ask's own key.
func (a *Ask) Key() string { return Key(a.Root, a.Subject()) }

func openPath(dir, key string) string { return filepath.Join(dir, key+ext) }

func answeredPath(dir, key string) string { return filepath.Join(dir, answeredDir, key+ext) }

// Raise reports whether a is new. An open ask with the same text is the same
// ask, and so is an answered one no drive has taken yet: it keeps its time
// and answer and takes what a adds (the drive, the url), so the agent's ask
// and its drive's report tell the user once. An answer the agent already
// heard, with no drive to take it, is done: asking again is a new ask.
// The exception is a raise whose AskedAt (the run's ask time) predates it,
// or matches an answer a drive took.
func Raise(dir string, a Ask, now time.Time) (Ask, bool, error) {
	a.Text = strings.TrimSpace(a.Text)
	a.ParseText()
	key := a.Key()

	for range holdTries {
		if prev, err := read(answeredPath(dir, key)); err == nil && prev.Text == a.Text && prev.answers(a) {
			// a drive's echo of an answer the agent heard with no drive leaves
			// it for that drive to resume on
			heard := !prev.pending()
			changed := merge(prev, a)

			if heard && a.Drive > 0 {
				prev.TakenAt, changed = time.Time{}, true
			}

			if changed {
				if err := writeAnswered(dir, key, prev); err != nil {
					return Ask{}, false, err
				}
			}

			return *prev, false, nil
		}

		prev, err := read(openPath(dir, key))
		if errors.Is(err, fs.ErrNotExist) && heldElsewhere(dir, key) {
			// a claim or a raise holds it: wait for it to answer or put it back
			time.Sleep(holdWait)

			continue
		}

		// a claim may have answered it since the check above: a claim writes
		// the answer before it drops its hold, so it shows here
		if errors.Is(err, fs.ErrNotExist) {
			if ans, err := read(answeredPath(dir, key)); err == nil && ans.Text == a.Text && ans.pending() {
				continue
			}
		}

		if err != nil || prev.Text != a.Text {
			break
		}

		if !merge(prev, a) {
			return *prev, false, nil
		}

		// rewritten only while held, so a claim landing meanwhile is
		// never undone by the write
		held, err := hold(dir, key)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}

		if err != nil {
			return Ask{}, false, err
		}

		if cur, err := read(held); err == nil {
			merge(cur, a)
			prev = cur
			_ = write(held, cur)
		}

		if err := os.Rename(held, openPath(dir, key)); err != nil {
			return Ask{}, false, err
		}

		return *prev, false, nil
	}

	if a.AskedAt.IsZero() {
		a.AskedAt = now
	}

	if err := write(openPath(dir, key), &a); err != nil {
		return Ask{}, false, err
	}

	recordRaised(editionOf(dir), a)

	return a, true, nil
}

// pending reports an answer still on its way to acting: no drive took it,
// and either nobody delivered it or a drive will take it.
func (a *Ask) pending() bool {
	return a.TakenAt.IsZero() && (a.DeliveredAt.IsZero() || a.Drive > 0)
}

// answers reports a as the answer to next, a raise of the same text. A run
// that asked after the answer asks anew. Before it, a pending answer counts,
// and so does one the agent heard that no drive has acted on or cancelled.
func (a *Ask) answers(next Ask) bool {
	// The run's ask time names its ask, so the run raising it again is that
	// ask. A drive raising it again means the answer did not land. A
	// cancelled answer never reached the agent.
	if !next.AskedAt.IsZero() && next.AskedAt.Equal(a.AskedAt) && next.Drive == 0 && a.By != ByCancelled {
		return true
	}

	if next.AskedAt.IsZero() || a.pending() {
		return a.pending() && !next.AskedAt.After(a.AnsweredAt.Truncate(time.Second))
	}

	return a.Drive == 0 && !a.DeliveredAt.IsZero() && !next.AskedAt.After(a.AnsweredAt.Truncate(time.Second))
}

// Tell reports whether the user is still to be told of a's open ask, and
// marks it told. An ask answered meanwhile, or told before, is false. The
// mark is written while the ask is held, so two raises never both tell.
func Tell(dir string, a Ask, now time.Time) bool {
	key := a.Key()

	held, err := hold(dir, key)
	if err != nil {
		return false
	}

	cur, err := read(held)
	tell := err == nil && cur.ToldAt.IsZero()

	if tell {
		cur.ToldAt = now
		_ = write(held, cur)
	}

	_ = os.Rename(held, openPath(dir, key))

	return tell
}

// ParseText sets a's questions from its text, and adds any background written
// before question 1 to its context.
func (a *Ask) ParseText() {
	prose, qs := Split(a.Text)
	a.Questions = qs
	a.Context = strings.TrimSpace(strings.TrimSpace(a.Context) + " " + prose)
}

// merge fills prev's empty fields from a, reporting a change.
func merge(prev *Ask, a Ask) bool {
	changed := false

	for _, f := range []struct {
		dst *string
		src string
	}{
		{&prev.URL, a.URL},
		{&prev.Main, a.Main},
		{&prev.Project, a.Project},
		{&prev.Suffix, a.Suffix},
		{&prev.Skill, a.Skill},
		{&prev.Pane, a.Pane},
		{&prev.Context, a.Context},
	} {
		if *f.dst == "" && f.src != "" {
			*f.dst, changed = f.src, true
		}
	}

	// the pane is where the agent is now: a recovered agent asks from a new one
	if a.Pane != "" && a.Pane != prev.Pane {
		prev.Pane, changed = a.Pane, true
	}

	// and so is its session
	if a.Session != "" && a.Session != prev.Session {
		prev.Session, changed = a.Session, true
	}

	if prev.Drive == 0 && a.Drive != 0 {
		prev.Drive, changed = a.Drive, true
	}

	return changed
}

const (
	holdTries = 20
	holdWait  = 50 * time.Millisecond
)

var holds atomic.Int64

// hold renames the open ask into claims/, which only one caller can do; the
// ask reads as held, not gone, until it is put back or answered.
func hold(dir, key string) (string, error) {
	return holdFrom(dir, key, openPath(dir, key))
}

// holdFrom moves the ask file at from into claims/, where it reads as held.
func holdFrom(dir, key, from string) (string, error) {
	claims := filepath.Join(dir, claimDir)
	if err := os.MkdirAll(claims, 0o700); err != nil {
		return "", err
	}

	held := filepath.Join(claims, key+"."+strconv.Itoa(os.Getpid())+"-"+strconv.FormatInt(holds.Add(1), 10))
	if err := os.Rename(from, held); err != nil {
		return "", err
	}

	return held, nil
}

// heldElsewhere reports the ask key held by a claim or a raise.
func heldElsewhere(dir, key string) bool {
	held, _ := filepath.Glob(filepath.Join(dir, claimDir, key+".*"))

	return len(held) > 0
}

// Claim answers the open ask key; the first claim wins and a later one gets
// ClosedError naming the winner. delivered says the answer already reached
// the agent; delivered with no drive to take it, the ask is marked taken.
func Claim(dir, key, by, answer string, delivered bool, now time.Time) (Ask, error) {
	var held string

	for i := 0; ; i++ {
		h, err := hold(dir, key)
		if err == nil {
			held = h

			break
		}

		if !errors.Is(err, fs.ErrNotExist) {
			return Ask{}, err
		}

		// held by a raise or a claim: wait for it. The hold is checked before
		// the answer because a winner writes its answer, then drops its hold.
		if heldElsewhere(dir, key) && i < holdTries {
			time.Sleep(holdWait)

			continue
		}

		if a, err := read(answeredPath(dir, key)); err == nil {
			return Ask{}, ClosedError{By: a.By, At: a.AnsweredAt}
		}

		// a raise put it back: claim it again
		if _, err := os.Stat(openPath(dir, key)); err == nil && i < holdTries {
			continue
		}

		return Ask{}, ClosedError{}
	}

	a, err := read(held)
	if err != nil {
		// put it back: an unreadable claim must not swallow the ask
		_ = os.Rename(held, openPath(dir, key))

		return Ask{}, err
	}

	a.Answer, a.By, a.AnsweredAt = answer, by, now
	if delivered {
		a.DeliveredAt = now
		if a.Drive == 0 {
			a.TakenAt = now
		}
	}

	if err := writeAnswered(dir, key, a); err != nil {
		_ = os.Rename(held, openPath(dir, key))

		return Ask{}, err
	}

	_ = os.Remove(held)

	recordAnswered(editionOf(dir), *a)

	return *a, nil
}

// ErrAnswerMoving is a Reopen refused: a drive takes the answer, or it
// already reached the agent.
var ErrAnswerMoving = errors.New("the answer is already on its way")

// Reopen puts the answered ask key back as open, its answer dropped: the
// answer could not be sent, so the ask must not read as settled. It moves
// through claims/ as a claim does, so a raise meanwhile waits for it.
func Reopen(dir, key string) (Ask, error) {
	a, err := read(answeredPath(dir, key))
	if err != nil {
		return Ask{}, err
	}

	if a.Drive > 0 || !a.DeliveredAt.IsZero() {
		return Ask{}, ErrAnswerMoving
	}

	// a raise since the answer is a newer ask, which stands
	if _, err := os.Stat(openPath(dir, key)); err == nil || heldElsewhere(dir, key) {
		return Ask{}, fmt.Errorf("%s asked again since: %w", a.Subject(), fs.ErrExist)
	}

	held, err := holdFrom(dir, key, answeredPath(dir, key))
	if err != nil {
		return Ask{}, err
	}

	answered := *a
	a.Answer, a.By, a.AnsweredAt = "", "", time.Time{}

	err = write(held, a)
	if err == nil {
		err = os.Rename(held, openPath(dir, key))
	}

	if err != nil {
		// put the answer back: a failed reopen must not swallow the ask
		_ = write(held, &answered)
		_ = os.Rename(held, answeredPath(dir, key))

		return Ask{}, err
	}

	// that answer was never given, so it is no part of the history
	_ = os.Remove(historyPath(dir, &answered))

	recordRaised(editionOf(dir), *a)

	return *a, nil
}

// Update rewrites the answered ask key through fn.
func Update(dir, key string, fn func(a *Ask)) error {
	a, err := read(answeredPath(dir, key))
	if err != nil {
		return err
	}

	fn(a)

	return writeAnswered(dir, key, a)
}

// Get is the open ask key, else its answered one, with whether it is open.
func Get(dir, key string) (*Ask, bool, error) {
	if a, err := read(openPath(dir, key)); err == nil {
		return a, true, nil
	}

	a, err := read(answeredPath(dir, key))

	return a, false, err
}

// Open lists the open asks, oldest first.
func Open(dir string) ([]Ask, error) { return list(dir) }

// OpenIn lists the open asks of the project at root, every project's when
// root is empty.
func OpenIn(dir, root string) ([]Ask, error) {
	all, err := list(dir)

	return in(all, root), err
}

// in keeps the asks of the project at root, and empty keeps them all. It reads
// the field, not the file name, so a file under another name still counts.
func in(all []Ask, root string) []Ask {
	if root == "" {
		return all
	}

	var out []Ask

	for _, a := range all {
		if a.Root == root {
			out = append(out, a)
		}
	}

	return out
}

// Answered lists asks answered since, oldest answer first.
func Answered(dir string, since time.Time) ([]Ask, error) { return AnsweredIn(dir, "", since) }

// AnsweredIn is Answered for the project at root, every project when empty. It
// holds each task's newest answer alone, and History holds them all.
func AnsweredIn(dir, root string, since time.Time) ([]Ask, error) {
	all, err := list(filepath.Join(dir, answeredDir))

	var out []Ask

	for _, a := range in(all, root) {
		if !a.AnsweredAt.Before(since) {
			out = append(out, a)
		}
	}

	sort.SliceStable(out, func(i, j int) bool { return out[i].AnsweredAt.Before(out[j].AnsweredAt) })

	return out, err
}

// Untaken lists answered asks under root that no drive has acted on.
func Untaken(dir, root string) ([]Ask, error) {
	all, err := list(filepath.Join(dir, answeredDir))

	var out []Ask

	for _, a := range all {
		if a.Root == root && a.TakenAt.IsZero() && a.By != ByCancelled {
			out = append(out, a)
		}
	}

	return out, err
}

// Prune drops answered asks older than a week, and closes open ones whose
// worktree is gone: a task finished or removed has no agent left to ask. The
// history is never pruned.
func Prune(dir string, now time.Time) {
	open, _ := list(dir)
	for _, a := range open {
		if _, err := os.Stat(a.Worktree); a.Worktree != "" && errors.Is(err, fs.ErrNotExist) {
			CloseGone(dir, a, now)
		}
	}

	entries, _ := os.ReadDir(filepath.Join(dir, answeredDir))

	for _, e := range entries {
		path := filepath.Join(dir, answeredDir, e.Name())
		if a, err := read(path); err == nil && now.Sub(a.AnsweredAt) > keepAnswered {
			_ = os.Remove(path)
		}
	}
}

func list(dir string) ([]Ask, error) {
	entries, err := os.ReadDir(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}

	if err != nil {
		return nil, err
	}

	var out []Ask

	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ext) {
			continue
		}

		// a file mid-write or broken is skipped, not fatal to the list
		if a, err := read(filepath.Join(dir, e.Name())); err == nil {
			out = append(out, *a)
		}
	}

	sort.SliceStable(out, func(i, j int) bool { return out[i].AskedAt.Before(out[j].AskedAt) })

	return out, nil
}

func read(path string) (*Ask, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}

	var a Ask
	if err := yaml.Unmarshal(raw, &a); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}

	return &a, nil
}

// write replaces path through a rename, so a reader never sees half a file.
func write(path string, a *Ask) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}

	raw, err := yaml.Marshal(a)
	if err != nil {
		return err
	}

	return fsx.WriteFile(path, raw, 0o600)
}
