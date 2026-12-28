package daypick

import (
	"errors"
	"os"
	"sync"
	"testing"
	"time"

	f10v1 "github.com/amberpixels/f10/cli/gen/f10/v1"
)

var morning = time.Date(2026, 12, 28, 9, 0, 0, 0, time.UTC)

func offer(checkout string) *f10v1.Pick {
	return &f10v1.Pick{
		Checkout: checkout, Date: "2026-12-28", Zone: "Europe/Berlin",
		Report: "# Standup\n\n" + NextMarker + "\n",
		Projects: []*f10v1.PickProject{{Name: "shop", Tasks: []*f10v1.PickTask{
			{Task: &f10v1.TaskRef{Id: "AB-1", Title: "First"}, Checkout: checkout, Section: Near},
		}}},
	}
}

func mustOpen(t *testing.T, dir, checkout string, now time.Time) *f10v1.Pick {
	t.Helper()

	p, err := Open(dir, offer(checkout), now)
	if err != nil {
		t.Fatal(err)
	}

	return p
}

func page() *f10v1.PickAnswer {
	return &f10v1.PickAnswer{
		Way: f10v1.PickWay_PICK_WAY_PAGE, Text: "done",
		Picked: []*f10v1.PickChoice{{Project: "shop", Tasks: []string{"AB-1"}}},
	}
}

func TestOpenThenRead(t *testing.T) {
	dir := t.TempDir()
	p := mustOpen(t, dir, "/w/shop", morning)

	got, err := Get(dir, p.GetId(), morning)
	if err != nil {
		t.Fatal(err)
	}

	if got.GetState() != f10v1.PickState_PICK_STATE_OPEN ||
		got.GetProjects()[0].GetTasks()[0].GetTask().GetId() != "AB-1" {
		t.Errorf("read back %v", got)
	}

	if n := Newest(dir, morning); n.GetId() != p.GetId() {
		t.Errorf("newest = %q, want %q", n.GetId(), p.GetId())
	}

	if _, err := Get(dir, "../"+p.GetId(), morning); !errors.Is(err, ErrNotFound) {
		t.Errorf("an id with a path in it: %v", err)
	}
}

// Two answers at once: one wins, and the other is told who won and what
// the answer was.
func TestTwoClaimsHaveOneWinner(t *testing.T) {
	dir := t.TempDir()
	p := mustOpen(t, dir, "/w/shop", morning)

	const ways = 8

	var (
		wg   sync.WaitGroup
		lock sync.Mutex
		won  int
		lost []ClosedError
	)

	for i := range ways {
		wg.Go(func() {
			a := page()
			if i%2 == 1 {
				a.Way, a.Text = f10v1.PickWay_PICK_WAY_CHAT, "chat"
			}

			_, err := Claim(dir, p.GetId(), a, morning.Add(time.Minute))

			lock.Lock()
			defer lock.Unlock()

			var closed ClosedError

			switch {
			case err == nil:
				won++
			case errors.As(err, &closed):
				lost = append(lost, closed)
			default:
				t.Errorf("claim: %v", err)
			}
		})
	}

	wg.Wait()

	if won != 1 || len(lost) != ways-1 {
		t.Fatalf("won %d, lost %d", won, len(lost))
	}

	final, err := Get(dir, p.GetId(), morning)
	if err != nil {
		t.Fatal(err)
	}

	for _, l := range lost {
		if l.Pick.GetAnswer().GetText() != final.GetAnswer().GetText() {
			t.Errorf(
				"a loser was told %q, the winner said %q",
				l.Pick.GetAnswer().GetText(),
				final.GetAnswer().GetText(),
			)
		}
	}
}

func TestClaimOnACancelledPick(t *testing.T) {
	dir := t.TempDir()
	p := mustOpen(t, dir, "/w/shop", morning)

	if _, err := Cancel(dir, p.GetId()); err != nil {
		t.Fatal(err)
	}

	_, err := Claim(dir, p.GetId(), page(), morning)

	var closed ClosedError
	if !errors.As(err, &closed) || closed.Pick.GetState() != f10v1.PickState_PICK_STATE_CANCELLED {
		t.Errorf("claim on a cancelled pick: %v", err)
	}

	if _, err := Claim(dir, "20260101T000000-none", page(), morning); !errors.Is(err, ErrNotFound) {
		t.Errorf("claim on no pick: %v", err)
	}
}

func TestASecondOpenFromTheCheckoutCancelsTheFirst(t *testing.T) {
	dir := t.TempDir()
	first := mustOpen(t, dir, "/w/shop", morning)
	other := mustOpen(t, dir, "/w/blog", morning.Add(time.Second))
	second := mustOpen(t, dir, "/w/shop", morning.Add(time.Minute))

	got, err := Get(dir, first.GetId(), morning)
	if err != nil || got.GetState() != f10v1.PickState_PICK_STATE_CANCELLED {
		t.Errorf("the first pick: %v, %v", got.GetState(), err)
	}

	for _, id := range []string{other.GetId(), second.GetId()} {
		if got, err := Get(dir, id, morning); err != nil || got.GetState() != f10v1.PickState_PICK_STATE_OPEN {
			t.Errorf("%s: %v, %v", id, got.GetState(), err)
		}
	}
}

func TestPruningByAge(t *testing.T) {
	dir := t.TempDir()
	stale := mustOpen(t, dir, "/w/a", morning)
	answered := mustOpen(t, dir, "/w/b", morning)

	if _, err := Claim(dir, answered.GetId(), page(), morning); err != nil {
		t.Fatal(err)
	}

	mustOpen(t, dir, "/w/c", morning.Add(25*time.Hour))

	if _, err := Get(dir, stale.GetId(), morning); !errors.Is(err, ErrNotFound) {
		t.Errorf("an open pick a day old: %v", err)
	}

	if _, err := Get(dir, answered.GetId(), morning); err != nil {
		t.Errorf("an answered pick a day old: %v", err)
	}

	mustOpen(t, dir, "/w/d", morning.Add(8*24*time.Hour))

	if _, err := Get(dir, answered.GetId(), morning); !errors.Is(err, ErrNotFound) {
		t.Errorf("an answered pick eight days old: %v", err)
	}
}

// The store holds nothing in memory: a pick is read back from its files.
func TestReadBackFromFiles(t *testing.T) {
	dir := t.TempDir()
	p := mustOpen(t, dir, "/w/shop", morning)

	if _, err := Claim(dir, p.GetId(), page(), morning); err != nil {
		t.Fatal(err)
	}

	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}

	for _, e := range entries {
		if !e.IsDir() {
			t.Errorf("an answered pick left %s open", e.Name())
		}
	}

	got, err := Get(dir, p.GetId(), morning)
	if err != nil || got.GetAnswer().GetText() != "done" {
		t.Errorf("read back %v, %v", got.GetAnswer(), err)
	}
}

func TestOnlyTheWaitingReadMovesTheLastRead(t *testing.T) {
	dir := t.TempDir()
	p := mustOpen(t, dir, "/w/shop", morning)

	// a pick just opened counts as waited on: its standup has not started its wait yet
	if got, _ := Get(dir, p.GetId(), morning.Add(time.Second)); got.GetWaitedAt() != nil || !got.GetWaiting() {
		t.Errorf("a plain read of a new pick: waited at %v, waiting %v", got.GetWaitedAt(), got.GetWaiting())
	}

	if got, _ := Get(dir, p.GetId(), morning.Add(5*time.Minute)); got.GetWaitedAt() != nil || got.GetWaiting() {
		t.Errorf("five minutes on with no waiting read: waited at %v, waiting %v", got.GetWaitedAt(), got.GetWaiting())
	}

	at := morning.Add(time.Minute)
	if got, err := Waited(dir, p.GetId(), at); err != nil || !got.GetWaiting() {
		t.Fatalf("a waiting read: %v, %v", got, err)
	}

	if got, _ := Get(
		dir,
		p.GetId(),
		at.Add(5*time.Second),
	); !got.GetWaitedAt().AsTime().Equal(at) ||
		!got.GetWaiting() {
		t.Errorf("five seconds on: waited at %v, waiting %v", got.GetWaitedAt().AsTime(), got.GetWaiting())
	}

	if got, _ := Get(dir, p.GetId(), at.Add(time.Minute)); got.GetWaiting() {
		t.Error("a minute after the last waiting read, a standup still counts as waiting")
	}
}

// An answer given on the page with nobody waiting is owed to the next
// standup, until a waiting read takes it.
func TestUntaken(t *testing.T) {
	dir := t.TempDir()
	p := mustOpen(t, dir, "/w/shop", morning)

	if Untaken(dir, "/w/shop", "2026-12-28", morning) != nil {
		t.Error("an open pick is owed to nobody")
	}

	if _, err := Claim(dir, p.GetId(), page(), morning.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}

	if got := Untaken(dir, "/w/shop", "2026-12-28", morning); got.GetId() != p.GetId() {
		t.Errorf("untaken = %q, want %q", got.GetId(), p.GetId())
	}

	if Untaken(dir, "/w/blog", "2026-12-28", morning) != nil || Untaken(dir, "/w/shop", "2026-12-29", morning) != nil {
		t.Error("another checkout or another date was offered the answer")
	}

	if _, err := Waited(dir, p.GetId(), morning.Add(2*time.Minute)); err != nil {
		t.Fatal(err)
	}

	if Untaken(dir, "/w/shop", "2026-12-28", morning) != nil {
		t.Error("an answer a waiting read took is still owed")
	}
}

// Once the standup has the page's answer its wait stops reading, and the
// pick still reads as waited on: the answer was taken, not left.
func TestAnAnswerTheStandupTookStaysWaitedOn(t *testing.T) {
	dir := t.TempDir()
	p := mustOpen(t, dir, "/w/shop", morning)

	if _, err := Waited(dir, p.GetId(), morning.Add(time.Second)); err != nil {
		t.Fatal(err)
	}

	answered := morning.Add(2 * time.Second)
	if _, err := Claim(dir, p.GetId(), page(), answered); err != nil {
		t.Fatal(err)
	}

	// before the wait's next read, the standup still counts as waiting
	if got, _ := Get(dir, p.GetId(), answered.Add(time.Second)); !got.GetWaiting() {
		t.Error("a second after the answer, with a wait running, nobody counts as waiting")
	}

	if _, err := Waited(dir, p.GetId(), answered.Add(2*time.Second)); err != nil {
		t.Fatal(err)
	}

	if got, _ := Get(dir, p.GetId(), answered.Add(time.Hour)); !got.GetWaiting() {
		t.Error("an hour after the standup took the answer, the pick reads as nobody waiting")
	}

	// an answer nobody took reads as nobody waiting once the last read is old
	left := mustOpen(t, dir, "/w/blog", morning)
	if _, err := Claim(dir, left.GetId(), page(), morning.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}

	if got, _ := Get(dir, left.GetId(), morning.Add(10*time.Minute)); got.GetWaiting() {
		t.Error("an answer no standup read counts as waited on")
	}

	// the chat's answer is the standup's own
	chat := mustOpen(t, dir, "/w/docs", morning)

	a := page()
	a.Way = f10v1.PickWay_PICK_WAY_CHAT

	if _, err := Claim(dir, chat.GetId(), a, morning.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}

	if got, _ := Get(dir, chat.GetId(), morning.Add(time.Hour)); !got.GetWaiting() {
		t.Error("an answer given in the chat reads as nobody waiting")
	}
}
