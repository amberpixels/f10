//go:build unix

package daemon

import (
	"context"
	"encoding/json"
	stdlog "log"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/amberpixels/f10/cli/internal/drivestore"
)

// newRecord writes a batch record under root and returns its number.
func newRecord(t *testing.T, root string, change func(*drivestore.Record)) int {
	t.Helper()

	rec := &drivestore.Record{Created: time.Now(), Args: []string{"T-1"}, Tasks: []drivestore.Task{{ID: "T-1"}}}
	if change != nil {
		change(rec)
	}

	if err := drivestore.Create(root, rec); err != nil {
		t.Fatal(err)
	}

	return rec.Number
}

// recordingChild runs nothing that lasts and records each argv it is given.
type recordingChild struct {
	mu  sync.Mutex
	got [][]string
}

func (c *recordingChild) child(argv []string) (string, []string) {
	c.mu.Lock()
	c.got = append(c.got, argv)
	c.mu.Unlock()

	return "/bin/sh", []string{"-c", "true"}
}

func (c *recordingChild) argvs() [][]string {
	c.mu.Lock()
	defer c.mu.Unlock()

	return slices.Clone(c.got)
}

// A daemon resumes the batches its predecessor was running when it went
// away. It leaves the cancelled and the done ones. It also leaves a batch
// that went down too often in a row.
func TestDaemonResumesTheBatchesADeadDaemonLeft(t *testing.T) {
	t.Parallel()

	dir, root, work := runDir(t), t.TempDir(), t.TempDir()
	recent := time.Now().Add(-time.Minute)
	old := time.Now().Add(-2 * restartWindow)

	died := newRecord(t, root, nil)
	cancelled := newRecord(t, root, func(r *drivestore.Record) { r.Cancelled = &recent })
	done := newRecord(t, root, func(r *drivestore.Record) {
		r.Tasks[0].Outcome = &drivestore.Outcome{Row: "done", Code: 0}
	})
	looping := newRecord(t, root, func(r *drivestore.Record) { r.Restarts, r.RestartedAt = restartMax, &recent })
	lastWeek := newRecord(t, root, func(r *drivestore.Record) { r.Restarts, r.RestartedAt = restartMax, &old })

	var list []drained
	for _, n := range []int{died, cancelled, done, looping, lastWeek} {
		list = append(list, drained{Root: root, Dir: work, Drive: n})
	}

	raw, _ := json.Marshal(list)
	if err := os.WriteFile(livePath(dir), raw, 0o600); err != nil {
		t.Fatal(err)
	}

	c := &recordingChild{}
	logged := &syncBuffer{}
	s := &Server{Dir: dir, Version: "v1", Child: c.child, Tick: time.Hour, Log: stdlogTo(logged)}
	serve(t, s)

	var resumed []string
	for _, argv := range c.argvs() {
		resumed = append(resumed, strings.Join(argv, " "))
	}

	want := []string{"--resume " + itoa(died), "--resume " + itoa(lastWeek)}
	if !slices.Equal(resumed, want) {
		t.Errorf("resumed %v, want %v", resumed, want)
	}

	rec, err := drivestore.Read(root, died)
	if err != nil {
		t.Fatal(err)
	}

	if rec.Restarts != 1 || rec.RestartedAt == nil {
		t.Errorf("batch %d's restart was not recorded: %d %v", died, rec.Restarts, rec.RestartedAt)
	}

	if rec, _ := drivestore.Read(root, lastWeek); rec.Restarts != 1 {
		t.Errorf("an old run of restarts still counted: %d", rec.Restarts)
	}

	out := logged.String()
	if !strings.Contains(out, "batch "+itoa(died)+" in "+work+" resumed") {
		t.Errorf("no resume line in the daemon log:\n%s", out)
	}

	if !strings.Contains(out, "went down with the daemon 3 times in a row") {
		t.Errorf("no line for the looping batch:\n%s", out)
	}
}

// A shutdown the system asks for (a reboot's SIGTERM) keeps the running
// batches for the next daemon. A stop the user asks for does not.
func TestLiveBatchesOutliveOnlyASignalledShutdown(t *testing.T) {
	t.Parallel()

	for _, signalled := range []bool{true, false} {
		dir, work := runDir(t), t.TempDir()
		ctx, cancel := context.WithCancel(t.Context())
		s := &Server{Dir: dir, Version: "v1", Child: shellChild, Tick: time.Hour, DrainWait: time.Second}

		register(s)

		done, stopped := make(chan error, 1), make(chan struct{})
		go func() {
			done <- s.Serve(ctx)

			close(stopped)
		}()

		endDrives(t, s, stopped)

		waitFor(t, "the daemon", func() bool {
			_, err := call(t.Context(), dir, request{Op: opHello}, 0)

			return err == nil
		})

		script := `echo 9 > "$F10_BATCH_FILE"; while :; do sleep 0.02; done`
		spec := DriveSpec{Argv: []string{script}, Dir: work, Root: "/r", Env: []string{"PATH=" + os.Getenv("PATH")}}
		if _, err := s.RunDrive(spec); err != nil {
			t.Fatal(err)
		}

		waitFor(t, "the live list", func() bool {
			raw, err := os.ReadFile(livePath(dir))

			return err == nil && strings.Contains(string(raw), `"drive":9`)
		})

		if signalled {
			cancel()
		} else {
			s.Stop(true, false)
		}

		if err := <-done; err != nil {
			t.Fatal(err)
		}

		cancel()

		_, err := os.Stat(livePath(dir))
		if kept := err == nil; kept != signalled {
			t.Errorf("signalled %t: live list kept %t", signalled, kept)
		}
	}
}

func stdlogTo(w *syncBuffer) *stdlog.Logger { return stdlog.New(w, "", 0) }

func itoa(n int) string { return strconv.Itoa(n) }
