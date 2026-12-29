package boardsnap_test

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/amberpixels/f10/cli/internal/boardsnap"
	"github.com/amberpixels/f10/cli/internal/edition"
	"github.com/amberpixels/f10/cli/internal/lookaround"
)

var (
	first  = time.Date(2026, 12, 28, 9, 0, 0, 0, time.UTC)
	second = first.Add(time.Hour)
)

func facts(failed string) lookaround.Facts {
	f := lookaround.Facts{
		PRs:   []lookaround.PR{{}},
		Tasks: []lookaround.Task{{ID: "FT-1"}},
		Local: &lookaround.Local{Finished: map[string]bool{"FT-0": true}},
	}

	for _, name := range []string{lookaround.SourceHost, lookaround.SourceTracker, lookaround.SourceLocal} {
		s := lookaround.Source{Name: name, OK: name != failed}

		if name == failed {
			s.Error = "HTTP 502"

			switch name {
			case lookaround.SourceHost:
				f.PRs = []lookaround.PR{}
			case lookaround.SourceTracker:
				f.Tasks = []lookaround.Task{}
			case lookaround.SourceLocal:
				f.Local = nil
			}
		}

		f.Sources = append(f.Sources, s)
	}

	return f
}

func kept(f lookaround.Facts) [3]bool {
	return [3]bool{len(f.PRs) > 0, len(f.Tasks) > 0, f.Local != nil}
}

// A source that fails keeps what it last read, marked stale with the time
// of that data and the error. With nothing saved it contributes nothing.
func TestMergeKeepsAFailedSourcesLastData(t *testing.T) {
	t.Parallel()

	good := boardsnap.Merge(facts(""), first, boardsnap.Snapshot{}, false)

	for i, name := range []string{lookaround.SourceHost, lookaround.SourceTracker, lookaround.SourceLocal} {
		got := boardsnap.Merge(facts(name), second, good, true)

		if kept(got.Facts) != [3]bool{true, true, true} {
			t.Errorf("%s failed: its last data is gone: %v", name, kept(got.Facts))
		}

		for j, s := range got.Facts.Sources {
			switch {
			case j != i && (s.Stale || s.ReadAt != nil || !got.ReadAt[s.Name].Equal(second)):
				t.Errorf("%s failed: %s should be fresh: %+v", name, s.Name, s)
			case j == i && (s.OK || !s.Stale || s.Error != "HTTP 502" || !s.ReadAt.Equal(first) ||
				!got.ReadAt[s.Name].Equal(first)):
				t.Errorf("%s failed: its source should be stale as of the first read: %+v", name, s)
			}
		}

		// a second failure in a row still shows the first read's data and time
		again := boardsnap.Merge(facts(name), second.Add(time.Hour), got, true)
		if kept(again.Facts) != [3]bool{true, true, true} || !again.Facts.Sources[i].ReadAt.Equal(first) {
			t.Errorf("%s failed twice: %+v", name, again.Facts.Sources[i])
		}

		bare := boardsnap.Merge(facts(name), second, boardsnap.Snapshot{}, false)
		if want := [3]bool{i != 0, i != 1, i != 2}; kept(bare.Facts) != want || bare.Facts.Sources[i].Stale {
			t.Errorf("%s failed with nothing saved: %v, %+v", name, kept(bare.Facts), bare.Facts.Sources[i])
		}
	}
}

// A failed read does not mark the facts it was given.
func TestMergeLeavesTheFreshFactsAlone(t *testing.T) {
	t.Parallel()

	fresh := facts(lookaround.SourceHost)
	boardsnap.Merge(fresh, second, boardsnap.Merge(facts(""), first, boardsnap.Snapshot{}, false), true)

	if fresh.Sources[0].Stale {
		t.Error("the caller's sources were written to")
	}
}

func TestLoadReadsOnlyItsOwnFormat(t *testing.T) {
	t.Parallel()

	path := filepath.Join(t.TempDir(), "boards", "one.json")

	if _, ok := boardsnap.Load(path); ok {
		t.Error("a missing file read as saved")
	}

	if err := boardsnap.Merge(facts(""), first, boardsnap.Snapshot{}, false).Save(path); err != nil {
		t.Fatal(err)
	}

	if s, ok := boardsnap.Load(path); !ok || !s.At.Equal(first) || len(s.Facts.Tasks) != 1 {
		t.Errorf("load = %+v, %v", s, ok)
	}

	for name, content := range map[string]string{
		"another format": `{"format":99,"at":"2026-12-28T09:00:00Z","facts":{}}`,
		"not json":       `{"format":1,`,
	} {
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}

		if _, ok := boardsnap.Load(path); ok {
			t.Errorf("%s read as saved", name)
		}
	}
}

func TestKeyTellsEditionsAndCheckoutsApart(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	base := boardsnap.Key(ctx, "github.com/acme/widgets", "/code/widgets")

	for name, other := range map[string]string{
		"edition":  boardsnap.Key(edition.With(ctx, edition.Of("acme")), "github.com/acme/widgets", "/code/widgets"),
		"checkout": boardsnap.Key(ctx, "github.com/acme/widgets", "/code/widgets-2"),
		"project":  boardsnap.Key(ctx, "github.com/acme/gadgets", "/code/widgets"),
	} {
		if other == base {
			t.Errorf("another %s shares the key", name)
		}
	}

	if boardsnap.Key(ctx, "github.com/acme/widgets", "/code/widgets") != base {
		t.Error("the key is not stable")
	}
}

// A read whose pool did not answer keeps the pool last saved, whatever its
// tracker source says, and one that answered replaces it.
func TestMergeKeepsAPoolTheReadDidNotAnswer(t *testing.T) {
	t.Parallel()

	withPool := facts("")
	withPool.Pool, withPool.PoolRead = []lookaround.PoolTask{{ID: "FT-9"}}, true
	good := boardsnap.Merge(withPool, first, boardsnap.Snapshot{}, false)

	if got := boardsnap.Merge(facts(""), second, good, true); len(got.Facts.Pool) != 1 {
		t.Errorf("a list that answered without its pool lost the pool: %+v", got.Facts.Pool)
	}

	if got := boardsnap.Merge(facts(lookaround.SourceTracker), second, good, true); len(got.Facts.Pool) != 1 {
		t.Errorf("a failed tracker lost the pool: %+v", got.Facts.Pool)
	}

	empty := facts("")
	empty.PoolRead = true

	if got := boardsnap.Merge(empty, second, good, true); len(got.Facts.Pool) != 0 {
		t.Errorf("a pool read as empty kept the old one: %+v", got.Facts.Pool)
	}
}
