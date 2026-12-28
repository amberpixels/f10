// Package daypick keeps the morning's pick: the question one standup run
// asks about what comes next, answered once from the dashboard's page or
// from the chat. A pick is a file: open while it waits, moved to closed/ by
// the first answer from any way in, as an inbox ask is.
package daypick

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/types/known/timestamppb"

	f10v1 "github.com/amberpixels/f10/cli/gen/f10/v1"
	"github.com/amberpixels/f10/cli/internal/edition"
	"github.com/amberpixels/f10/cli/internal/fsx"
)

const (
	dirEnv    = "F10_PICKS_DIR"
	ext       = ".json"
	closedDir = "closed"
	claimDir  = "claims"

	// NextMarker is the line of a report its Next section replaces.
	NextMarker = "<!-- next -->"

	// keepClosed is how long a closed pick stays, so a standup run again
	// the same week still finds its answer.
	keepClosed = 7 * 24 * time.Hour
	// keepOpen is how long an open pick waits: a morning's question is
	// stale by the next morning.
	keepOpen = 24 * time.Hour

	// WaitEvery is how often the waiting command reads the pick.
	WaitEvery = 2 * time.Second
	// waitingFor is how long after a waiting read a standup still counts
	// as waiting, several reads wide so a slow one does not flicker.
	waitingFor = 20 * time.Second
	// startingFor is how long a pick no command has read yet counts as
	// waited on: the standup prints the offer before it starts its wait.
	startingFor = 2 * time.Minute
)

// Sections of a pick's tasks.
const (
	Near  = "near"  // close to done
	Start = "start" // a candidate to start
)

// ErrNotFound is a pick no file holds.
var ErrNotFound = errors.New("no such pick")

// ClosedError is a pick no longer open: Pick is how it closed, with the
// answer that won when it was answered.
type ClosedError struct{ Pick *f10v1.Pick }

func (e ClosedError) Error() string {
	if e.Pick.GetState() == f10v1.PickState_PICK_STATE_CANCELLED {
		return "the pick was cancelled"
	}

	return "the pick was already answered " + Way(e.Pick.GetAnswer().GetWay())
}

// Way names a way in for a sentence.
func Way(w f10v1.PickWay) string {
	if w == f10v1.PickWay_PICK_WAY_CHAT {
		return "in the chat"
	}

	return "on the page"
}

// Dir is the picks of ctx's edition.
func Dir(ctx context.Context) string { return DirOf(edition.From(ctx)) }

// DirOf is e's picks: F10_PICKS_DIR for every edition, else beside the
// inbox. That is outside every project, because a pick spans projects.
func DirOf(e edition.Edition) string {
	if d := os.Getenv(dirEnv); d != "" {
		return d
	}

	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}

	return filepath.Join(e.StateHome(home), "picks")
}

// mu orders this process's writes. The renames below keep the first-answer
// rule true for a second process and across a restart.
var mu sync.Mutex

func openPath(dir, id string) string   { return filepath.Join(dir, id+ext) }
func closedPath(dir, id string) string { return filepath.Join(dir, closedDir, id+ext) }

// validID keeps an id from naming a file outside the store.
func validID(id string) bool {
	return id != "" && !strings.ContainsAny(id, `/\.`)
}

// Open saves p as a new open pick and returns it with its id. An older
// open pick from the same checkout is cancelled, so two pages never both
// look live, and old picks are pruned.
func Open(dir string, p *f10v1.Pick, now time.Time) (*f10v1.Pick, error) {
	mu.Lock()
	defer mu.Unlock()

	prune(dir, now)

	for _, old := range list(dir) {
		if old.GetCheckout() == p.GetCheckout() {
			_, _ = closeAs(dir, old.GetId(), func(x *f10v1.Pick) {
				x.State = f10v1.PickState_PICK_STATE_CANCELLED
			})
		}
	}

	var raw [4]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return nil, err
	}

	p.Id = now.UTC().Format("20060102T150405") + "-" + hex.EncodeToString(raw[:])
	p.State = f10v1.PickState_PICK_STATE_OPEN
	p.OpenedAt = timestamppb.New(now)
	p.Answer, p.WaitedAt, p.Waiting = nil, nil, false

	if err := write(openPath(dir, p.GetId()), p); err != nil {
		return nil, err
	}

	return p, nil
}

// Get is the pick id, open or closed, with whether a standup waits on it
// at now.
func Get(dir, id string, now time.Time) (*f10v1.Pick, error) {
	if !validID(id) {
		return nil, ErrNotFound
	}

	// a claim holds the open file for a moment: the closed copy follows it
	for range holdTries {
		for _, path := range []string{openPath(dir, id), closedPath(dir, id)} {
			if p, err := read(path); err == nil {
				return seen(p, now), nil
			}
		}

		if !heldElsewhere(dir, id) {
			break
		}

		time.Sleep(holdWait)
	}

	return nil, ErrNotFound
}

// Newest is the newest open pick, nil when none is open.
func Newest(dir string, now time.Time) *f10v1.Pick {
	open := list(dir)
	if len(open) == 0 {
		return nil
	}

	return seen(open[len(open)-1], now)
}

// Untaken is the newest pick from checkout that was answered on the page
// on date and that no waiting command has read since: an answer still owed
// to a standup. nil when there is none.
func Untaken(dir, checkout, date string, now time.Time) *f10v1.Pick {
	entries, _ := os.ReadDir(filepath.Join(dir, closedDir))

	var out *f10v1.Pick

	for _, e := range entries {
		p, err := read(filepath.Join(dir, closedDir, e.Name()))
		if err != nil || p.GetCheckout() != checkout || p.GetDate() != date {
			continue
		}

		if out == nil || p.GetOpenedAt().AsTime().After(out.GetOpenedAt().AsTime()) {
			out = p
		}
	}

	a := out.GetAnswer()
	if out == nil || out.GetState() != f10v1.PickState_PICK_STATE_ANSWERED ||
		a.GetWay() != f10v1.PickWay_PICK_WAY_PAGE {
		return nil
	}

	if taken(out) {
		return nil
	}

	return seen(out, now)
}

// Claim answers the open pick id. The first claim wins, and a later one
// gets ClosedError carrying the pick as it closed.
//
//nolint:lostfield // the stored pick takes the answer; nothing is converted
func Claim(dir, id string, a *f10v1.PickAnswer, now time.Time) (*f10v1.Pick, error) {
	mu.Lock()
	defer mu.Unlock()

	a.At = timestamppb.New(now)

	return closeAs(dir, id, func(p *f10v1.Pick) {
		p.State, p.Answer = f10v1.PickState_PICK_STATE_ANSWERED, a
	})
}

// Cancel closes the open pick id with no answer.
func Cancel(dir, id string) (*f10v1.Pick, error) {
	mu.Lock()
	defer mu.Unlock()

	return closeAs(dir, id, func(p *f10v1.Pick) { p.State = f10v1.PickState_PICK_STATE_CANCELLED })
}

// Waited marks id as read by the standup's waiting command at now, open or
// closed, and returns it.
func Waited(dir, id string, now time.Time) (*f10v1.Pick, error) {
	mu.Lock()
	defer mu.Unlock()

	if !validID(id) {
		return nil, ErrNotFound
	}

	mark := func(p *f10v1.Pick) { p.WaitedAt = timestamppb.New(now) }

	held, err := hold(dir, id)
	if err == nil {
		p, rerr := read(held)
		if rerr == nil {
			mark(p)
			_ = write(held, p)
		}

		if err := os.Rename(held, openPath(dir, id)); err != nil {
			return nil, err
		}

		if rerr != nil {
			return nil, rerr
		}

		return seen(p, now), nil
	}

	p, err := read(closedPath(dir, id))
	if err != nil {
		return nil, ErrNotFound
	}

	mark(p)

	if err := write(closedPath(dir, id), p); err != nil {
		return nil, err
	}

	return seen(p, now), nil
}

// Failed records the ticked tasks the Day did not take on the answered
// pick id.
func Failed(dir, id string, failed []string) {
	mu.Lock()
	defer mu.Unlock()

	if p, err := read(closedPath(dir, id)); err == nil && p.GetAnswer() != nil {
		p.Answer.Failed = failed
		_ = write(closedPath(dir, id), p)
	}
}

// closeAs moves the open pick id to closed/ once fn has set how it closed.
func closeAs(dir, id string, fn func(*f10v1.Pick)) (*f10v1.Pick, error) {
	if !validID(id) {
		return nil, ErrNotFound
	}

	held, err := hold(dir, id)
	if err != nil {
		if !errors.Is(err, fs.ErrNotExist) {
			return nil, err
		}

		for range holdTries {
			if p, err := read(closedPath(dir, id)); err == nil {
				return nil, ClosedError{Pick: p}
			}

			if !heldElsewhere(dir, id) {
				break
			}

			time.Sleep(holdWait)
		}

		if p, err := read(closedPath(dir, id)); err == nil {
			return nil, ClosedError{Pick: p}
		}

		return nil, ErrNotFound
	}

	p, err := read(held)
	if err != nil {
		// put it back: an unreadable claim must not swallow the pick
		_ = os.Rename(held, openPath(dir, id))

		return nil, err
	}

	fn(p)

	if err := write(closedPath(dir, id), p); err != nil {
		_ = os.Rename(held, openPath(dir, id))

		return nil, err
	}

	_ = os.Remove(held)

	return p, nil
}

// seen sets what a reader at now is told beside the stored pick: whether a
// standup acts on its answer. For an answered pick that is whether the
// standup has the answer, because its wait stops reading once it does.
func seen(p *f10v1.Pick, now time.Time) *f10v1.Pick {
	w, a := p.GetWaitedAt(), p.GetAnswer()

	switch {
	case a != nil && (a.GetWay() == f10v1.PickWay_PICK_WAY_CHAT || taken(p)):
		p.Waiting = true
	case w != nil:
		p.Waiting = now.Sub(w.AsTime()) < waitingFor
	default:
		p.Waiting = now.Sub(p.GetOpenedAt().AsTime()) < startingFor
	}

	return p
}

// taken reports an answer a waiting command read after it was given.
func taken(p *f10v1.Pick) bool {
	w, a := p.GetWaitedAt(), p.GetAnswer()

	return w != nil && a != nil && !w.AsTime().Before(a.GetAt().AsTime())
}

const (
	holdTries = 20
	holdWait  = 50 * time.Millisecond
)

var holds atomic.Int64

// hold renames the open pick into claims/, which only one caller can do.
func hold(dir, id string) (string, error) {
	claims := filepath.Join(dir, claimDir)
	if err := os.MkdirAll(claims, 0o700); err != nil {
		return "", err
	}

	held := filepath.Join(claims, id+"."+strconv.Itoa(os.Getpid())+"-"+strconv.FormatInt(holds.Add(1), 10))
	if err := os.Rename(openPath(dir, id), held); err != nil {
		return "", err
	}

	return held, nil
}

func heldElsewhere(dir, id string) bool {
	held, _ := filepath.Glob(filepath.Join(dir, claimDir, id+".*"))

	return len(held) > 0
}

// prune drops closed picks older than a week and open ones older than a day.
func prune(dir string, now time.Time) {
	for _, p := range list(dir) {
		if now.Sub(p.GetOpenedAt().AsTime()) > keepOpen {
			_ = os.Remove(openPath(dir, p.GetId()))
		}
	}

	entries, _ := os.ReadDir(filepath.Join(dir, closedDir))

	for _, e := range entries {
		path := filepath.Join(dir, closedDir, e.Name())
		if p, err := read(path); err == nil && now.Sub(p.GetOpenedAt().AsTime()) > keepClosed {
			_ = os.Remove(path)
		}
	}
}

// list is the open picks, oldest first.
func list(dir string) []*f10v1.Pick {
	entries, _ := os.ReadDir(dir)

	var out []*f10v1.Pick

	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ext) {
			continue
		}

		// a file mid-write or broken is skipped, not fatal to the list
		if p, err := read(filepath.Join(dir, e.Name())); err == nil {
			out = append(out, p)
		}
	}

	slices.SortStableFunc(out, func(a, b *f10v1.Pick) int {
		return a.GetOpenedAt().AsTime().Compare(b.GetOpenedAt().AsTime())
	})

	return out
}

func read(path string) (*f10v1.Pick, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}

	p := &f10v1.Pick{}
	if err := (protojson.UnmarshalOptions{DiscardUnknown: true}).Unmarshal(raw, p); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}

	return p, nil
}

// write replaces path through a rename, so a reader never sees half a file.
func write(path string, p *f10v1.Pick) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}

	raw, err := protojson.Marshal(p)
	if err != nil {
		return err
	}

	return fsx.WriteFile(path, raw, 0o600)
}
