//go:build unix

package daemon

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/amberpixels/f10/cli/internal/edition"
	"github.com/amberpixels/f10/cli/internal/flock"
)

// markRefresh records a newer release a client runs. With no batch and no
// call in flight, the daemon exits for it at once. Otherwise it finishes its
// batches first. exe is the client's binary. Only a local client calls it.
func (s *Server) markRefresh(version, exe string) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if s.draining || !Newer(version, s.Version) {
		return
	}

	if s.refresh == nil || Newer(version, s.refresh.Version) {
		s.refresh = &pendingRefresh{Version: version}
		s.Log.Printf("f10 %s is installed: refreshing once no batch runs", version)
	}

	if version == s.refresh.Version && exe != "" {
		s.refresh.Exe = exe
	}

	s.writeRefresh()
	s.refreshIfIdle()
}

// refreshIfIdle exits for the pending refresh at once when no batch and no
// call is in flight. The caller holds mu.
func (s *Server) refreshIfIdle() {
	if len(s.runs) == 0 && s.unary == 0 {
		s.draining = true
		s.stop <- stopMode{drain: true, refresh: true}
	}
}

// refreshDue starts the refresh exit once no batch runs and no call came
// for RefreshQuiet. Watches and the tailnet listener do not hold it back,
// because the next daemon takes them over.
func (s *Server) refreshDue() bool {
	s.mu.Lock()
	defer s.mu.Unlock()

	if s.refresh == nil || s.draining || len(s.runs) > 0 || s.unary > 0 || time.Since(s.last) < s.RefreshQuiet {
		return false
	}

	s.draining = true

	return true
}

// pending is the refresh waiting, nil for none. The caller holds mu.
func (s *Server) pending() *Refresh {
	if s.refresh == nil {
		return nil
	}

	return &Refresh{Version: s.refresh.Version, Batches: len(s.runs), Rebuilt: s.refresh.Rebuilt}
}

// writeRefresh keeps the refresh file in step. The caller holds mu.
func (s *Server) writeRefresh() {
	r := s.pending()
	if r == nil {
		return
	}

	body := fmt.Sprintf("%s %d\n", r.Version, r.Batches)
	if err := os.WriteFile(RefreshPath(s.Dir), []byte(body), 0o600); err != nil {
		s.Log.Printf("writing the pending refresh: %v", err)
	}
}

// handOver ends a refresh. With projects watched, drives queued or the
// tailnet listener on, it starts the newer release's daemon, because no
// client may come to start it. Otherwise the next client does.
func (s *Server) handOver(ctx context.Context, own *flock.Lease) {
	s.mu.Lock()
	r := *s.refresh
	work := len(s.watches) > 0 || len(s.queued) > 0 || s.remoteAt.Enabled
	s.mu.Unlock()

	// an older service restarted by launchd stands by for the newer daemon
	if err := writeNewest(s.Dir, r.Version); err != nil {
		s.Log.Printf("recording the refresh: %v", err)
	}

	own.Release()

	switch {
	case !work:
		s.Log.Printf("refreshing to %s: the next "+edition.CLI()+" command starts it", r.Version)
	case r.Exe == "":
		s.Log.Printf(
			"refreshing to %s: no local client named its binary, so the next "+edition.CLI()+" command starts it",
			r.Version,
		)
	default:
		spawn := s.HandOver
		if spawn == nil {
			spawn = spawnDaemon
		}

		if err := spawn(ctx, r.Exe, s.Dir); err != nil {
			s.Log.Printf("starting f10 %s (%s): %v", r.Version, r.Exe, err)
		} else {
			s.Log.Printf("refreshing to %s: started %s", r.Version, r.Exe)
		}
	}
}

// queuedFile is queued.json: the drives, and the release they wait for, so
// only a daemon of that release or newer starts them.
type queuedFile struct {
	Version string        `json:"version"`
	Drives  []queuedDrive `json:"drives"`
}

// queue keeps a new drive for the next daemon. The caller holds mu.
func (s *Server) queue(req DriveSpec, key string) error {
	// the same start queued twice would run twice after the refresh
	if slices.ContainsFunc(s.queued, func(q queuedDrive) bool { return q.same(req, key) }) {
		return nil
	}

	s.queued = append(s.queued, queuedDrive{Root: req.Root, Dir: req.Dir, Argv: req.Argv, Env: req.Env, Key: key})

	// drives a predecessor queued for a newer release still wait for it
	version := s.refresh.Version
	if Newer(s.queuedFor, version) {
		version = s.queuedFor
	}

	if err := s.writeQueued(version); err != nil {
		s.queued = s.queued[:len(s.queued)-1]

		return fmt.Errorf("queueing the batch: %w", err)
	}

	return nil
}

// writeQueued keeps queued.json in step with the queue, and removes it once
// the queue is empty. The caller holds mu.
func (s *Server) writeQueued(version string) error {
	if len(s.queued) == 0 {
		if err := os.Remove(queuedPath(s.Dir)); err != nil && !os.IsNotExist(err) {
			return err
		}

		return nil
	}

	raw, err := json.Marshal(queuedFile{Version: version, Drives: s.queued})
	if err != nil {
		return err
	}

	return os.WriteFile(queuedPath(s.Dir), raw, 0o600)
}

// same reports the start req makes: its key in the same project, or, for a
// start with no key, the same command line in the same directory.
func (q queuedDrive) same(req DriveSpec, key string) bool {
	if q.Root != req.Root {
		return false
	}

	if key != "" || q.Key != "" {
		return q.Key == key
	}

	return q.Dir == req.Dir && slices.Equal(q.Argv, req.Argv)
}

// names reports a queued start whose command line names task.
func (q queuedDrive) names(task string) bool {
	for _, arg := range q.Argv {
		if strings.HasPrefix(arg, "-") {
			continue
		}

		// a bundle or a chain joins ids, and an id may carry a suffix or a profile
		for _, word := range strings.FieldsFunc(arg, func(r rune) bool { return strings.ContainsRune("+,@:", r) }) {
			if strings.EqualFold(word, task) {
				return true
			}
		}
	}

	return false
}

// Unqueue drops the starts queued in root that name task, and returns how
// many it dropped. A queued start has no batch yet, so stop reaches it here.
func (s *Server) Unqueue(root, task string) int {
	s.mu.Lock()
	defer s.mu.Unlock()

	before := len(s.queued)
	kept := slices.DeleteFunc(slices.Clone(s.queued), func(q queuedDrive) bool {
		return q.Root == root && q.names(task)
	})

	if len(kept) == before {
		return 0
	}

	prev := s.queued
	s.queued = kept

	version := s.queuedFor
	if s.refresh != nil && !Newer(version, s.refresh.Version) {
		version = s.refresh.Version
	}

	if err := s.writeQueued(version); err != nil {
		s.queued = prev
		s.Log.Printf("dropping a queued batch: %v", err)

		return 0
	}

	return before - len(kept)
}

// A QueuedStart is a start waiting for the daemon's refresh, as status shows it.
type QueuedStart struct {
	Dir  string
	Args []string
}

// Queued reads the starts the daemon in dir holds for its refresh, and the
// release they wait for. No file means none.
func Queued(dir string) (string, []QueuedStart) {
	raw, err := os.ReadFile(queuedPath(dir))
	if err != nil {
		return "", nil
	}

	var q queuedFile
	if json.Unmarshal(raw, &q) != nil {
		return "", nil
	}

	out := make([]QueuedStart, 0, len(q.Drives))
	for _, d := range q.Drives {
		out = append(out, QueuedStart{Dir: d.Dir, Args: d.Argv})
	}

	return q.Version, out
}

// startQueued starts every drive queued for this daemon by the one it
// refreshed. An older daemon, started by an older client first, leaves them
// for the release they wait for.
func (s *Server) startQueued() {
	path := queuedPath(s.Dir)

	raw, err := os.ReadFile(path)
	if err != nil {
		return
	}

	var q queuedFile
	if err := json.Unmarshal(raw, &q); err != nil {
		_ = os.Remove(path)
		s.Log.Printf("queued batches unreadable: %v", err)

		return
	}

	if Newer(q.Version, s.Version) {
		s.Log.Printf("%d queued batches wait for f10 %s", len(q.Drives), q.Version)

		// kept in memory too, so a start queued here adds to them and a
		// refresh hands them over
		s.mu.Lock()
		s.queued, s.queuedFor = q.Drives, q.Version
		s.mu.Unlock()

		return
	}

	_ = os.Remove(path)

	s.mu.Lock()
	defer s.mu.Unlock()

	for _, q := range q.Drives {
		c, err := s.start(q.Root, q.Dir, q.Argv, q.Env)
		if err != nil {
			s.Log.Printf("starting a queued batch in %s: %v", q.Dir, err)

			continue
		}

		c.key = q.Key
	}
}

// watchBinary records the daemon's own binary as it started, so a rebuild
// in place at the same release is seen. An unreadable one is not watched.
func (s *Server) watchBinary() {
	if s.Binary == "" {
		return
	}

	if fi, err := os.Stat(s.Binary); err == nil {
		s.built = fi
	} else {
		s.Log.Printf("not watching %s for a rebuild: %v", s.Binary, err)
	}
}

// checkRebuilt starts a refresh to the daemon's own binary once that file
// was replaced. A rebuild keeps the release, so no client's version tells
// the daemon that its code is stale.
func (s *Server) checkRebuilt() {
	s.mu.Lock()
	defer s.mu.Unlock()

	if s.built == nil || s.draining || (s.refresh != nil && s.refresh.Rebuilt) {
		return
	}

	fi, err := os.Stat(s.Binary)
	if err != nil || sameBuild(s.built, fi) {
		return
	}

	if s.refresh == nil {
		s.refresh = &pendingRefresh{Version: s.Version, Exe: s.Binary, Rebuilt: true}
		s.Log.Printf("the "+edition.CLI()+" binary at %s was rebuilt: refreshing once no batch runs", s.Binary)
		s.writeRefresh()
	}

	s.refreshIfIdle()
}

// sameBuild is the file unchanged: the shim's build renames a new file over
// the path, and an in-place write moves the mtime or the size.
func sameBuild(a, b os.FileInfo) bool {
	return os.SameFile(a, b) && a.ModTime().Equal(b.ModTime()) && a.Size() == b.Size()
}
