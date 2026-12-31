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
	"github.com/amberpixels/f10/cli/internal/ownbinary"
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

	_, err := (&Ensurer{
		Dir: dir, Version: "0.45.0", Driven: new(false), Spawn: spawn,
		Own: &ownbinary.Own{Place: ownbinary.Session, Kind: ownbinary.Plugin},
	}).Ensure(t.Context())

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
	done := serve(t, &Server{Dir: dir, Version: "0.1.0", Child: shellChild})

	info, err := Hello(t.Context(), dir, "0.2.0")
	if err != nil || !info.Stopping || !info.Refreshes || !info.HandsOver {
		t.Fatalf("hello = %+v, %v; want a stopping daemon that hands over", info, err)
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

// A newer client's hello hands a running batch over at once. The batch
// drains at its tick, and a new start and a resume sent meanwhile are queued.
// The newer release's daemon resumes the batch and starts the queued ones.
func TestRefreshHandsTheBatchesOver(t *testing.T) {
	t.Parallel()

	dir := runDir(t)

	var (
		mu      sync.Mutex
		handed  []string
		started [][]string
	)

	s := &Server{
		Dir: dir, Version: "0.1.0", Child: shellChild, HandOverGrace: time.Second,
		HandOver: func(_ context.Context, exe, _ string) error {
			mu.Lock()
			handed = append(handed, exe)
			mu.Unlock()

			return nil
		},
	}
	done := serve(t, s)

	// a drive stops at its tick on SIGUSR1 and exits ExitDrained
	script := `trap 'exit 6' USR1; echo 3 > "$F10_BATCH_FILE"; while :; do sleep 0.05; done`

	first, err := call(t.Context(), dir, request{Op: opRun, Argv: []string{script}, Dir: "/", Root: "/r", Key: "k"}, 0)
	if err != nil {
		t.Fatal(err)
	}

	waitNumbered(t, dir, 3)

	info, err := Hello(t.Context(), dir, "0.2.0")
	if err != nil || !info.Stopping || !info.HandsOver || info.Refresh == nil || info.Refresh.Version != "0.2.0" {
		t.Fatalf("a busy daemon's hello = %+v (refresh %+v), %v; want it handing over", info, info.Refresh, err)
	}

	queued, err := s.run(DriveSpec{Argv: []string{"later"}, Dir: "/q", Root: "/r"}, "later")
	if err != nil || !queued.Queued {
		t.Fatalf("a new start during the handover = %+v, %v; want it queued", queued, err)
	}

	resumed, err := s.run(DriveSpec{Argv: []string{"resume 9"}, Dir: "/", Root: "/r", Resume: 9}, "")
	if err != nil || !resumed.Queued {
		t.Fatalf("a resume during the handover = %+v, %v; want it queued", resumed, err)
	}

	select {
	case <-done:
	case <-time.After(10 * time.Second):
		t.Fatal("the daemon did not hand over")
	}

	if exit := waitExit(t, first.Log); exit.Code != ExitDrained || exit.Reason != ReasonUpgrade {
		t.Errorf("the batch exited %+v, want it drained for the newer daemon", exit)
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

	ran := func(argv ...string) bool {
		return slices.ContainsFunc(started, func(a []string) bool { return slices.Equal(a, argv) })
	}

	if len(started) != 3 || !ran("later") || !ran("resume 9") {
		t.Errorf("the next daemon started %v, want the drained batch, the queued start and the queued resume", started)
	}

	for _, p := range []string{drainedPath(dir), queuedPath(dir)} {
		if _, err := os.Stat(p); !os.IsNotExist(err) {
			t.Errorf("%s left after the handover: %v", filepath.Base(p), err)
		}
	}
}

// A plain stop takes no new batch: only a handover queues one.
func TestAPlainStopRefusesANewStart(t *testing.T) {
	t.Parallel()

	s := &Server{Dir: runDir(t), Version: "0.1.0", Log: stdlog.New(io.Discard, "", 0)}
	s.draining = true

	if _, err := s.run(DriveSpec{Argv: []string{"new"}, Dir: "/", Root: "/r"}, "new"); !errors.Is(err, ErrStopping) {
		t.Errorf("a start during a plain stop: %v, want ErrStopping", err)
	}
}

// A resume queued for a batch the next daemon already resumed from the
// drained list is not started twice.
func TestAQueuedResumeOfARunningBatchIsSkipped(t *testing.T) {
	t.Parallel()

	dir := runDir(t)
	raw := `{"version":"0.2.0","drives":[{"root":"/r","dir":"/","argv":["resume 3"],"resume":3}]}`

	if err := os.WriteFile(queuedPath(dir), []byte(raw), 0o600); err != nil {
		t.Fatal(err)
	}

	started := false
	run := func([]string) (string, []string) {
		started = true

		return "/bin/sh", []string{"-c", "exit 0"}
	}

	s := &Server{Dir: dir, Version: "0.2.0", Log: stdlog.New(io.Discard, "", 0), Child: run}
	s.runs = []*child{{Root: "/r", Drive: 3}}

	s.startQueued()

	if started {
		t.Error("the queued resume started a second process for a running batch")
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

// Only an older daemon that waits for its batches needs a newer start to
// make it hand over. One that hands over by itself needs nothing, and
// neither does one that drains on any newer hello, or one of the same release.
func TestInfoWaits(t *testing.T) {
	t.Parallel()

	for _, c := range []struct {
		info Info
		want bool
	}{
		{Info{Version: "0.109.0", Refreshes: true}, true},
		{Info{Version: "0.109.0", Refreshes: true, HandsOver: true}, false},
		{Info{Version: "0.82.0"}, false},
		{Info{Version: "0.110.0", Refreshes: true}, false},
	} {
		if got := c.info.Waits("0.110.0"); got != c.want {
			t.Errorf("%+v.Waits(0.110.0) = %v, want %v", c.info, got, c.want)
		}
	}
}

// A daemon a newer client starts while an older one drains waits for the
// lease instead of exiting, and serves once the older one lets go.
func TestAPlainDaemonAwaitsTheLease(t *testing.T) {
	t.Parallel()

	dir := runDir(t)
	old := &Server{Dir: dir, Version: "0.1.0", Child: shellChild}
	oldDone := serve(t, old)

	next := &Server{Dir: dir, Version: "0.2.0", Child: shellChild, AwaitLease: 10 * time.Second}
	nextDone := serve(t, next)

	select {
	case err := <-nextDone:
		t.Fatalf("the awaiting daemon exited while the lease was held: %v", err)
	case <-time.After(300 * time.Millisecond):
	}

	// an older service must keep standing by for as long as it waits. The
	// daemon writes the file anew on each try, so one read can find it empty
	waitFor(t, "newest to be 0.2.0 while awaiting the lease", func() bool {
		raw, _ := os.ReadFile(newestPath(dir))
		return string(raw) == "0.2.0\n"
	})

	old.Stop(true, false)

	select {
	case <-oldDone:
	case <-time.After(5 * time.Second):
		t.Fatal("the old daemon did not stop")
	}

	for deadline := time.Now().Add(5 * time.Second); ; {
		if info, err := Hello(t.Context(), dir, "0.2.0"); err == nil && info.Version == "0.2.0" {
			break
		}

		if time.Now().After(deadline) {
			t.Fatal("the awaiting daemon never took over")
		}

		time.Sleep(50 * time.Millisecond)
	}
}
