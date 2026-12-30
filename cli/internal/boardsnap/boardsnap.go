// Package boardsnap keeps the last board a project read as a file. A client
// shows it at once while a refresh runs, and a source that fails keeps the
// data it last read. The file holds the collectors' facts, and the rows are
// derived on each read, for the reader's own edition and people.
package boardsnap

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"time"

	"github.com/amberpixels/f10/cli/internal/edition"
	"github.com/amberpixels/f10/cli/internal/fsx"
	"github.com/amberpixels/f10/cli/internal/lookaround"
	"github.com/amberpixels/f10/cli/internal/storage"
)

// Format is the file's shape. A file of another format reads as none saved.
const Format = 1

// A Snapshot is one project's facts as last read.
type Snapshot struct {
	Format int `json:"format"`
	// At is when the last read ran, which a board drawn from the file is as of
	At time.Time `json:"at"`
	// ReadAt is when each source's kept data was read: At for one that
	// answered, an earlier time for one that failed and kept its last
	ReadAt map[string]time.Time `json:"read_at"`
	Facts  lookaround.Facts     `json:"facts"`
}

// Key names the file of one project's board read from the checkout main
// in ctx's edition. The edition is part of it because the local source reads
// that edition's state directory and ledger.
func Key(ctx context.Context, project, main string) string {
	sum := sha256.Sum256([]byte(project + "\x00" + main + "\x00" + edition.From(ctx).Name()))

	return hex.EncodeToString(sum[:8])
}

// FeedKey is Key for the project's changes, which are read over another
// span and hold other facts than where its tasks stand.
func FeedKey(ctx context.Context, project, main string) string {
	return Key(ctx, project, main) + "-changes"
}

// Path is the file key names, under the user's f10 dir, or "" with no home.
func Path(key string) string {
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}

	return filepath.Join(storage.UserDir(home), "cache", "boards", key+".json")
}

// Load reads the snapshot at path. ok is false for none, one that does not
// parse, or one of another format.
func Load(path string) (Snapshot, bool) {
	data, err := os.ReadFile(path)
	if err != nil {
		return Snapshot{}, false
	}

	var s Snapshot
	//nolint:musttag // the facts keep their Go field names, as the derive fixtures spell them
	if err := json.Unmarshal(data, &s); err != nil || s.Format != Format {
		return Snapshot{}, false
	}

	return s, true
}

// Save writes the snapshot whole, readable by the user alone: it holds
// request bodies.
func (s Snapshot) Save(path string) error {
	//nolint:musttag // as Load
	data, err := json.Marshal(s)
	if err != nil {
		return err
	}

	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}

	return fsx.WriteFile(path, data, 0o600)
}

// Merge is the snapshot a read at leaves. A source that failed takes the
// data old kept for it, and its entry says so: stale, with the time that
// data was read. With nothing kept it contributes nothing, as it did.
func Merge(fresh lookaround.Facts, at time.Time, old Snapshot, kept bool) Snapshot {
	s := Snapshot{Format: Format, At: at, ReadAt: map[string]time.Time{}, Facts: fresh}
	s.Facts.Sources = append([]lookaround.Source(nil), fresh.Sources...)

	// the login outlives a read that could not ask for it
	if s.Facts.Viewer == "" && kept {
		s.Facts.Viewer = old.Facts.Viewer
	}

	// a pool this read did not answer is the one last saved
	if !fresh.PoolRead && kept {
		s.Facts.Pool = old.Facts.Pool
	}

	for i, src := range s.Facts.Sources {
		switch readAt, had := old.ReadAt[src.Name]; {
		case src.Skipped:
		case src.OK:
			s.ReadAt[src.Name] = at
		case kept && had:
			s.ReadAt[src.Name] = readAt
			s.Facts.Sources[i].Stale = true
			s.Facts.Sources[i].ReadAt = &readAt

			switch src.Name {
			case lookaround.SourceHost:
				s.Facts.PRs = old.Facts.PRs
				// where a merged request stands is read from these beside the requests
				s.Facts.Default = old.Facts.Default
				s.Facts.Bases, s.Facts.BasesUnread = old.Facts.Bases, old.Facts.BasesUnread
				s.Facts.Activity, s.Facts.Earlier = old.Facts.Activity, old.Facts.Earlier
			case lookaround.SourceTracker:
				s.Facts.Tasks = old.Facts.Tasks
			case lookaround.SourceLocal:
				s.Facts.Local = old.Facts.Local
			}
		}
	}

	s.Facts.KnownAs = knownAs(s.Facts, at, old, kept)

	return s
}

// knownAs is the tracker name to keep for the reader: the one these facts
// teach, else the one old kept for the same login while nothing speaks
// against it. The people map is the caller's, and wins when the board is read.
func knownAs(f lookaround.Facts, at time.Time, old Snapshot, kept bool) string {
	if f.Assignees == lookaround.AssigneeLogins {
		return ""
	}

	f.People, f.KnownAs = nil, ""
	if kept && old.Facts.Viewer == f.Viewer {
		f.KnownAs = old.Facts.KnownAs
	}

	return lookaround.Derive(f, at, time.Time{}).Reader.Name
}
