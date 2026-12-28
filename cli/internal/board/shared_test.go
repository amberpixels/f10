package board

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/amberpixels/f10/cli/internal/boardsnap"
	"github.com/amberpixels/f10/cli/internal/edition"
	"github.com/amberpixels/f10/cli/internal/lookaround"
	"github.com/amberpixels/f10/cli/internal/storage"
)

var at = time.Date(2026, 12, 28, 12, 0, 0, 0, time.UTC)

func okFacts() lookaround.Facts {
	return lookaround.Facts{
		Tasks:   []lookaround.Task{{ID: "FT-1"}},
		Sources: []lookaround.Source{{Name: lookaround.SourceTracker, OK: true}},
	}
}

// Two callers asking at once share one read, and each gets its warnings.
func TestSharedReadRunsOnce(t *testing.T) {
	t.Setenv(storage.UserDirEnv, t.TempDir())

	var reads atomic.Int32

	started, release := make(chan struct{}), make(chan struct{})

	collect := func(_ context.Context, warn io.Writer) lookaround.Facts {
		if reads.Add(1) == 1 {
			close(started)
		}

		<-release
		fmt.Fprintln(warn, "a warning")

		return okFacts()
	}

	results := make([]read, 2)

	var wg sync.WaitGroup

	wg.Go(func() { results[0], _ = shared(t.Context(), "one", at, false, collect) })
	<-started
	wg.Go(func() { results[1], _ = shared(t.Context(), "one", at, false, collect) })

	// the second caller has to be waiting on the read before it ends
	time.Sleep(50 * time.Millisecond)
	close(release)
	wg.Wait()

	if n := reads.Load(); n != 1 {
		t.Errorf("%d reads, want one shared by both callers", n)
	}

	for i, r := range results {
		if r.warnings != "a warning\n" || len(r.snap.Facts.Tasks) != 1 || !r.snap.At.Equal(at) {
			t.Errorf("caller %d got %+v", i, r)
		}
	}
}

// The first caller going away ends its own wait, and the read still
// finishes for the one waiting behind it and is saved.
func TestSharedReadOutlivesItsFirstCaller(t *testing.T) {
	t.Setenv(storage.UserDirEnv, t.TempDir())

	started, release := make(chan struct{}), make(chan struct{})

	collect := func(ctx context.Context, _ io.Writer) lookaround.Facts {
		close(started)
		<-release

		if ctx.Err() != nil {
			t.Error("the read was cancelled with its first caller")
		}

		return okFacts()
	}

	first, leave := context.WithCancel(edition.With(t.Context(), edition.Of("acme")))
	gone := make(chan error, 1)

	go func() {
		_, err := shared(first, "one", at, false, collect)
		gone <- err
	}()

	<-started

	second := make(chan read, 1)

	go func() {
		r, _ := shared(t.Context(), "one", at, false, collect)
		second <- r
	}()

	time.Sleep(50 * time.Millisecond)
	leave()

	if err := <-gone; err == nil {
		t.Error("the caller that left should stop waiting")
	}

	close(release)

	if r := <-second; len(r.snap.Facts.Tasks) != 1 {
		t.Errorf("the second caller got %+v", r)
	}

	if _, ok := boardsnap.Load(boardsnap.Path("one")); !ok {
		t.Error("the read was not saved")
	}
}

// Two editions read one project apart: the local source reads each one's
// own state and ledger, so neither may join or open the other's board.
func TestSharedReadIsPerEdition(t *testing.T) {
	dir := t.TempDir()
	t.Setenv(storage.UserDirEnv, dir)

	var reads atomic.Int32

	collect := func(ctx context.Context, _ io.Writer) lookaround.Facts {
		reads.Add(1)

		f := okFacts()
		f.Prefix = edition.From(ctx).Name()

		return f
	}

	for _, name := range []string{"f10", "acme"} {
		ctx := edition.With(t.Context(), edition.Of(name))
		key := boardsnap.Key(ctx, "github.com/acme/widgets", "/code/widgets")

		if _, err := shared(ctx, key, at, false, collect); err != nil {
			t.Fatal(err)
		}

		// a saved read of the same edition opens its own file with no read
		r, err := shared(ctx, key, at.Add(time.Hour), true, collect)
		if err != nil || !r.saved || r.snap.Facts.Prefix != name || !r.snap.At.Equal(at) {
			t.Errorf("%s: saved read = %+v, %v", name, r.snap, err)
		}
	}

	if n := reads.Load(); n != 2 {
		t.Errorf("%d reads, want one per edition", n)
	}

	files, err := filepath.Glob(filepath.Join(dir, "cache", "boards", "*.json"))
	if err != nil || len(files) != 2 {
		t.Fatalf("files = %v, %v, want one per edition", files, err)
	}

	for _, f := range files {
		if fi, err := os.Stat(f); err != nil || fi.Mode().Perm() != 0o600 {
			t.Errorf("%s: mode %v, %v, want the user's alone", f, fi.Mode(), err)
		}
	}
}

// With nothing saved, a saved read is a full read.
func TestSavedReadWithNothingSavedReads(t *testing.T) {
	t.Setenv(storage.UserDirEnv, t.TempDir())

	read := 0

	r, err := shared(t.Context(), "none", at, true, func(context.Context, io.Writer) lookaround.Facts {
		read++

		return okFacts()
	})
	if err != nil || read != 1 || r.saved || len(r.snap.Facts.Tasks) != 1 {
		t.Errorf("read %d times, got %+v, %v", read, r, err)
	}
}
