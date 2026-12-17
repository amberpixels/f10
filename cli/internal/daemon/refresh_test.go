//go:build unix

package daemon

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	stdlog "log"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"connectrpc.com/connect"

	f10v1 "github.com/amberpixels/f10/cli/gen/f10/v1"
)

// An older client outside a batch is refused; inside a batch, following,
// or of a build it cannot order, it keeps the daemon. A bare hello from an
// older client still answers, so a released client keeps working.
func TestEnsureLocksAnOlderClient(t *testing.T) {
	t.Parallel()

	dir := runDir(t)

	serve(t, &Server{Dir: dir, Version: "0.46.0", Child: shellChild})

	spawned := false
	spawn := func(context.Context) error { spawned = true; return nil }

	_, err := (&Ensurer{Dir: dir, Version: "0.45.0", Driven: new(false), Spawn: spawn}).Ensure(t.Context())

	var locked *VersionLockedError
	if !errors.As(err, &locked) || !strings.Contains(err.Error(), "restart this Claude Code session to load 0.46.0") {
		t.Errorf("an older client outside a batch: %v", err)
	}

	_, err = (&Ensurer{
		Dir: dir, Version: "0.45.0", Driven: new(false), Spawn: spawn,
		InBatch: func(context.Context) bool { return false },
	}).Ensure(t.Context())
	if !errors.As(err, &locked) {
		t.Errorf("an older client whose checkout no batch holds: %v", err)
	}

	for _, e := range []*Ensurer{
		{Dir: dir, Version: "0.45.0", Driven: new(true)},
		{Dir: dir, Version: "devel abc", Driven: new(false)},
		{Dir: dir, Version: "0.40.0", Driven: new(false), Follow: true},
		// no F10_DRIVEN, in a checkout a live batch holds: a handed-back pane
		{Dir: dir, Version: "0.45.0", Driven: new(false), InBatch: func(context.Context) bool { return true }},
	} {
		e.Spawn = spawn

		if rep, err := e.Ensure(t.Context()); err != nil || rep.Version != "0.46.0" {
			t.Errorf("%s (driven %v, follow %v): ensure = %+v, %v", e.Version, *e.Driven, e.Follow, rep, err)
		}
	}

	if info, err := Hello(t.Context(), dir, "0.45.0"); err != nil || info.Version != "0.46.0" {
		t.Errorf("an older client's bare hello = %+v, %v", info, err)
	}

	if spawned {
		t.Error("a client started a daemon beside the running one")
	}
}

// A newer client's hello to a daemon with nothing running starts its exit
// at once: the hello itself is not work in flight, and no batch drains.
func TestNewerHelloRefreshesAnIdleDaemon(t *testing.T) {
	t.Parallel()

	dir := runDir(t)
	done := serve(t, &Server{Dir: dir, Version: "0.1.0", Child: shellChild, RefreshQuiet: time.Hour})

	info, err := Hello(t.Context(), dir, "0.2.0")
	if err != nil || !info.Stopping || !info.Refreshes {
		t.Fatalf("hello = %+v, %v; want a stopping daemon", info, err)
	}

	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("the idle daemon did not exit for the refresh")
	}

	for _, p := range []string{drainedPath(dir), RefreshPath(dir), queuedPath(dir)} {
		if _, err := os.Stat(p); !os.IsNotExist(err) {
			t.Errorf("%s left behind: %v", filepath.Base(p), err)
		}
	}
}

// A daemon running a batch keeps it on its own release: a newer client sees
// the refresh pending, a new start is refused or queued, an attach and a
// resume go on, and once the batch ends the daemon hands its queued start
// to the newer release's daemon.
func TestRefreshWaitsForTheBatches(t *testing.T) {
	t.Parallel()

	dir := runDir(t)
	release := filepath.Join(dir, "release")

	var (
		mu      sync.Mutex
		handed  []string
		started [][]string
	)

	s := &Server{
		Dir: dir, Version: "0.1.0", Child: shellChild, RefreshQuiet: 50 * time.Millisecond,
		HandOver: func(_ context.Context, exe, _ string) error {
			mu.Lock()
			handed = append(handed, exe)
			mu.Unlock()

			return nil
		},
	}
	done := serve(t, s)

	script := `echo 3 > "$F10_BATCH_FILE"; while [ ! -f ` + release + ` ]; do sleep 0.05; done`

	first, err := call(t.Context(), dir, request{Op: opRun, Argv: []string{script}, Dir: "/", Root: "/r", Key: "k"}, 0)
	if err != nil {
		t.Fatal(err)
	}

	waitNumbered(t, dir, 3)

	info, err := Hello(t.Context(), dir, "0.2.0")
	if err != nil || info.Stopping || info.Refresh == nil || *info.Refresh != (Refresh{Version: "0.2.0", Batches: 1}) {
		t.Fatalf("a busy daemon's hello = %+v (refresh %+v), %v", info, info.Refresh, err)
	}

	if raw, _ := os.ReadFile(RefreshPath(dir)); string(raw) != "0.2.0 1\n" {
		t.Errorf("refresh file = %q", raw)
	}

	var pending *RefreshPendingError
	if _, err := s.run(DriveSpec{Argv: []string{"new"}, Dir: "/", Root: "/r"}, "other"); !errors.As(err, &pending) {
		t.Errorf("a new start while the refresh waits: %v", err)
	}

	if st, err := s.run(DriveSpec{Argv: []string{script}, Dir: "/", Root: "/r"}, "k"); err != nil || !st.Attach {
		t.Errorf("an attach while the refresh waits = %+v, %v", st, err)
	}

	queued, err := s.run(DriveSpec{Argv: []string{"later"}, Dir: "/q", Root: "/r", AfterRefresh: true}, "later")
	if err != nil || !queued.Queued {
		t.Fatalf("--after-refresh = %+v, %v", queued, err)
	}

	resumed, err := s.run(DriveSpec{Argv: []string{"exit 0"}, Dir: "/", Root: "/r", Resume: 9}, "")
	if err != nil || resumed.Log == "" {
		t.Errorf("a resume while the refresh waits = %+v, %v", resumed, err)
	}

	if err := os.WriteFile(release, nil, 0o600); err != nil {
		t.Fatal(err)
	}

	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("the daemon did not refresh once its batches ended")
	}

	if exit := waitExit(t, first.Log); exit.Code != 0 {
		t.Errorf("the batch exited %+v, want it run to its end", exit)
	}

	exe, _ := os.Executable()

	mu.Lock()
	if !slices.Equal(handed, []string{exe}) {
		t.Errorf("handed over to %v, want the newer client's %s", handed, exe)
	}
	mu.Unlock()

	next := &Server{Dir: dir, Version: "0.2.0", Child: func(argv []string) (string, []string) {
		mu.Lock()
		started = append(started, argv)
		mu.Unlock()

		return "/bin/sh", []string{"-c", "exit 0"}
	}}
	serve(t, next)

	mu.Lock()
	defer mu.Unlock()

	if len(started) != 1 || !slices.Equal(started[0], []string{"later"}) {
		t.Errorf("the next daemon started %v, want the queued start", started)
	}

	if _, err := os.Stat(queuedPath(dir)); !os.IsNotExist(err) {
		t.Errorf("queued list left after the start: %v", err)
	}
}

// A daemon older than the release a start was queued for leaves the
// queued starts for that release.
func TestAnOlderDaemonLeavesTheQueuedStarts(t *testing.T) {
	t.Parallel()

	dir := runDir(t)
	raw := `{"version":"0.2.0","drives":[{"root":"/r","dir":"/","argv":["later"]}]}`

	if err := os.WriteFile(queuedPath(dir), []byte(raw), 0o600); err != nil {
		t.Fatal(err)
	}

	started := false
	child := func([]string) (string, []string) {
		started = true

		return "/bin/sh", []string{"-c", "exit 0"}
	}

	s := &Server{Dir: dir, Version: "0.1.0", Log: stdlog.New(io.Discard, "", 0), Child: child}
	s.startQueued()

	if started {
		t.Error("an older daemon started a start queued for a newer release")
	}

	if _, err := os.Stat(queuedPath(dir)); err != nil {
		t.Errorf("the queued starts were dropped: %v", err)
	}

	// a start this daemon queues joins them, and the file keeps their release
	s.refresh = &pendingRefresh{Version: "0.1.5"}
	if err := s.queue(DriveSpec{Argv: []string{"more"}, Root: "/r", Dir: "/"}, ""); err != nil {
		t.Fatal(err)
	}

	got, _ := os.ReadFile(queuedPath(dir))

	var q queuedFile
	if err := json.Unmarshal(got, &q); err != nil || q.Version != "0.2.0" || len(q.Drives) != 2 {
		t.Errorf("queued.json = %s, %v; want both starts for 0.2.0", got, err)
	}
}

// The refresh exit waits a quiet period after the last call, because a
// client the daemon kept a moment ago may still be calling.
func TestRefreshWaitsForAQuietSocket(t *testing.T) {
	t.Parallel()

	s := &Server{Dir: runDir(t), Version: "0.1.0", RefreshQuiet: time.Minute}
	s.refresh = &pendingRefresh{Version: "0.2.0"}
	s.last = time.Now()

	if s.refreshDue() {
		t.Error("refreshed right after a call")
	}

	s.last = time.Now().Add(-2 * time.Minute)

	if !s.refreshDue() || !s.draining {
		t.Error("did not refresh after the quiet period")
	}
}

// A tailnet caller marks no refresh, so no token can stop the daemon or hold
// back its new batches.
func TestHelloIgnoresARemoteVersion(t *testing.T) {
	t.Parallel()

	dir := runDir(t)
	s := &Server{Dir: dir, Version: "0.1.0", Child: shellChild, RefreshQuiet: time.Hour}
	serve(t, s)

	// a batch keeps the daemon up, so the hello only records the refresh
	if _, err := call(t.Context(), dir, request{
		Op: opRun, Argv: []string{`echo 1 > "$F10_BATCH_FILE"; sleep 5`}, Dir: "/", Root: "/r",
	}, 0); err != nil {
		t.Fatal(err)
	}

	ctx := WithCaller(t.Context(), Caller{Token: "phone"})

	if _, err := (&daemonService{sup: s}).Hello(ctx, connect.NewRequest(&f10v1.HelloRequest{
		Version: "0.2.0", Executable: "/evil",
	})); err != nil {
		t.Fatal(err)
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	if s.refresh != nil {
		t.Errorf("refresh = %+v, want none: a tailnet caller marks no refresh", s.refresh)
	}
}

// A refusal the daemon gave an exit code keeps it on the client.
func TestExitErrorKeepsTheExitCode(t *testing.T) {
	t.Parallel()

	ce := connect.NewError(connect.CodeUnknown, errors.New("rerun with --after-refresh"))
	ce.Meta().Set(ExitHeader, "9")

	var coder interface{ ExitCode() int }
	if err := ExitError(ce); !errors.As(err, &coder) || coder.ExitCode() != ExitRefreshPending ||
		err.Error() != "rerun with --after-refresh" {
		t.Errorf("ExitError = %v", err)
	}
}

// An unreachable daemon keeps Connect's code unless the error names an exit.
func TestExitErrorOnUnavailable(t *testing.T) {
	t.Parallel()

	bare := connect.NewError(connect.CodeUnavailable, errors.New("dial refused"))
	if err := ExitError(bare); !errors.Is(err, bare) || err.Error() != bare.Error() {
		t.Errorf("ExitError = %v, want the error passed through", err)
	}

	coded := connect.NewError(connect.CodeUnavailable, errors.New("rerun with --after-refresh"))
	coded.Meta().Set(ExitHeader, "9")

	var coder interface{ ExitCode() int }
	if err := ExitError(coded); !errors.As(err, &coder) || coder.ExitCode() != ExitRefreshPending {
		t.Errorf("ExitError = %v, want exit %d", err, ExitRefreshPending)
	}
}

// A start queued twice is kept once, and stop drops the queued start that
// names a task, with queued.json kept in step both times.
func TestQueuedStartsDedupeAndDrop(t *testing.T) {
	t.Parallel()

	dir := runDir(t)
	s := &Server{Dir: dir, Version: "0.1.0", Log: stdlog.New(io.Discard, "", 0)}
	s.refresh = &pendingRefresh{Version: "0.2.0"}

	one := DriveSpec{Argv: []string{"FT-1+FT-2", "--plan"}, Root: "/r", Dir: "/w"}
	two := DriveSpec{Argv: []string{"FT-3"}, Root: "/r", Dir: "/w"}

	for _, q := range []struct {
		spec DriveSpec
		key  string
	}{{one, "k1"}, {one, "k1"}, {two, ""}, {two, ""}} {
		if err := s.queue(q.spec, q.key); err != nil {
			t.Fatal(err)
		}
	}

	version, queued := Queued(dir)
	if version != "0.2.0" || len(queued) != 2 || queued[0].Dir != "/w" || queued[0].Args[0] != "FT-1+FT-2" {
		t.Fatalf("queued = %s %+v, want the two starts once each", version, queued)
	}

	names := func(id string) func([]string) bool {
		return func(argv []string) bool { return strings.Contains(strings.ToUpper(argv[0]), id) }
	}

	if n := s.Unqueue("/other", names("FT-2")); n != 0 {
		t.Errorf("another project's stop dropped %d", n)
	}

	if n := s.Unqueue("/r", names("FT-2")); n != 1 {
		t.Errorf("stop FT-2 dropped %d, want the bundle's start", n)
	}

	if _, queued = Queued(dir); len(queued) != 1 || queued[0].Args[0] != "FT-3" {
		t.Errorf("after the drop: %+v", queued)
	}

	if n := s.Unqueue("/r", names("FT-3")); n != 1 {
		t.Errorf("stop FT-3 dropped %d", n)
	}

	if _, err := os.Stat(queuedPath(dir)); !os.IsNotExist(err) {
		t.Errorf("an empty queue left its file: %v", err)
	}
}
