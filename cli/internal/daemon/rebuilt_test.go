//go:build unix

package daemon

import (
	"io"
	stdlog "log"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// binary writes a stand-in for the daemon's own executable and returns its path.
func binary(t *testing.T, dir, body string) string {
	t.Helper()

	path := filepath.Join(dir, "f10")
	if err := os.WriteFile(path, []byte(body), 0o700); err != nil {
		t.Fatal(err)
	}

	return path
}

// rebuild replaces the file the way the shim's build does: a new file
// renamed over the old path.
func rebuild(t *testing.T, path string) {
	t.Helper()

	tmp := path + ".new"
	if err := os.WriteFile(tmp, []byte("rebuilt"), 0o700); err != nil {
		t.Fatal(err)
	}

	if err := os.Rename(tmp, path); err != nil {
		t.Fatal(err)
	}
}

// A daemon whose own binary is rebuilt in place, with nothing running,
// exits for a refresh to that same file, at its own version.
func TestARebuiltBinaryRefreshesAnIdleDaemon(t *testing.T) {
	t.Parallel()

	dir := runDir(t)
	exe := binary(t, dir, "built")
	s := &Server{Dir: dir, Version: "0.1.0", Child: shellChild, Binary: exe, RefreshQuiet: 20 * time.Millisecond}
	done := serve(t, s)

	rebuild(t, exe)

	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("the idle daemon did not exit after its binary was rebuilt")
	}

	if s.refresh == nil || s.refresh.Version != "0.1.0" || s.refresh.Exe != exe || !s.refresh.Rebuilt {
		t.Errorf("refresh = %+v, want a rebuild of 0.1.0 from %s", s.refresh, exe)
	}
}

// A hello reports the rebuild at once, so a client never keeps a daemon
// running code its binary no longer holds.
func TestHelloSeesARebuiltBinary(t *testing.T) {
	t.Parallel()

	dir := runDir(t)
	exe := binary(t, dir, "built")
	done := serve(t, &Server{Dir: dir, Version: "0.1.0", Child: shellChild, Binary: exe, RefreshQuiet: time.Hour})

	rebuild(t, exe)

	info, err := Hello(t.Context(), dir, "0.1.0")
	if err != nil || !info.Stopping {
		t.Fatalf("hello after a rebuild = %+v, %v; want a stopping daemon", info, err)
	}

	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("the idle daemon did not exit for the rebuild")
	}
}

// An unchanged binary, or one the daemon could not read at start, never
// starts a refresh.
func TestAnUnchangedBinaryKeepsTheDaemon(t *testing.T) {
	t.Parallel()

	dir := runDir(t)
	exe := binary(t, dir, "built")

	for _, s := range []*Server{
		{Dir: dir, Version: "0.1.0", Binary: exe},
		{Dir: dir, Version: "0.1.0", Binary: filepath.Join(dir, "missing")},
	} {
		s.Log = stdlog.New(io.Discard, "", 0)
		s.watchBinary()
		s.checkRebuilt()

		if s.refresh != nil {
			t.Errorf("%s: refresh = %+v, want none", s.Binary, s.refresh)
		}
	}
}

// Every surface that shows a pending refresh tells a rebuild from a release.
func TestARebuildReadsAsOne(t *testing.T) {
	t.Parallel()

	r := Refresh{Version: "0.1.0", Batches: 2, Rebuilt: true}
	if got, want := r.String(), "refresh pending: 0.1.0 (rebuilt), after 2 batches"; got != want {
		t.Errorf("String = %q, want %q", got, want)
	}
}

// A start refused while a rebuild waits names the rebuild, not a release the
// user already runs.
func TestARefusedStartNamesTheRebuild(t *testing.T) {
	t.Parallel()

	err := &RefreshPendingError{Refresh{Version: "0.1.0", Batches: 1, Rebuilt: true}}
	if got := err.Error(); !strings.Contains(got, "binary was rebuilt") || strings.Contains(got, "0.1.0 is installed") {
		t.Errorf("refusal = %q", got)
	}
}
