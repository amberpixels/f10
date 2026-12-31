//go:build unix

package drive

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/amberpixels/f10/cli/internal/daemon"
	"github.com/amberpixels/f10/cli/internal/drivectl"
	"github.com/amberpixels/f10/cli/internal/drivestore"
	"github.com/amberpixels/f10/cli/internal/edition"
	"github.com/amberpixels/f10/cli/internal/ledger"
	"github.com/amberpixels/f10/cli/internal/testkit"
	"github.com/amberpixels/f10/cli/internal/ui"
)

// runningFixture is a batch whose drive holds its lease, with a log the
// daemon's index names, as a live daemon leaves them.
func runningFixture(t *testing.T, dir, root, task string) (int, string) {
	t.Helper()

	rec := &drivestore.Record{Args: []string{task}, Tasks: []drivestore.Task{{ID: task}}}
	if err := drivestore.Create(root, rec); err != nil {
		t.Fatal(err)
	}

	own, err := drivestore.Acquire(root, drivestore.DriveKey(rec.Number), rec.Number)
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(own.Release)

	logs := filepath.Join(dir, "logs")
	if err := os.MkdirAll(logs, 0o700); err != nil {
		t.Fatal(err)
	}

	log := filepath.Join(logs, task+".log")
	if err := os.WriteFile(log, nil, 0o600); err != nil {
		t.Fatal(err)
	}

	idx, err := os.OpenFile(filepath.Join(logs, "index"), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	defer idx.Close()

	if _, err := idx.WriteString(root + "\t" + strconv.Itoa(rec.Number) + "\t" + log + "\n"); err != nil {
		t.Fatal(err)
	}

	return rec.Number, log
}

// endRun writes a run's progress, then its report as Report writes it, with
// the sidecar before the log copy, then its exit.
func endRun(t *testing.T, log, progress, report string, exit daemon.Exit) {
	t.Helper()

	if err := os.WriteFile(log, []byte(progress), 0o600); err != nil {
		t.Fatal(err)
	}

	r := daemon.Report{Offset: int64(len(progress)), Text: report}
	if err := daemon.WriteReport(daemon.ReportPath(log), r); err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(log, []byte(progress+report), 0o600); err != nil {
		t.Fatal(err)
	}

	body := strconv.Itoa(exit.Code) + " " + strconv.Itoa(exit.Drive) + "\n"
	if err := os.WriteFile(daemon.ExitPath(log), []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
}

// appendLog adds a line a drive writes after its report, as its deferred
// answer note does.
func appendLog(t *testing.T, log, line string) {
	t.Helper()

	f, err := os.OpenFile(log, os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()

	if _, err := f.WriteString(line); err != nil {
		t.Fatal(err)
	}
}

func TestCutRange(t *testing.T) {
	for _, c := range []struct {
		start, from, to int64
		want            string
	}{
		{0, 2, 4, "ab" + "ef"}, // the range inside the chunk
		{0, 6, 9, "abcdef"},    // after it
		{10, 2, 4, "abcdef"},   // before it
		{2, 0, 4, "cdef"},      // the chunk starts inside it
		{0, 4, 99, "abcd"},     // it runs past the chunk
	} {
		if got := string(cutRange([]byte("abcdef"), c.start, c.from, c.to)); got != c.want {
			t.Errorf("cutRange(%d, %d, %d) = %q, want %q", c.start, c.from, c.to, got, c.want)
		}
	}
}

func TestFollowAllWithNothingRunning(t *testing.T) {
	var out strings.Builder
	if err := followAll(t.Context(), &out, t.TempDir(), t.TempDir()); err != nil {
		t.Fatal(err)
	}

	if out.String() != "no batch running in this project\n" {
		t.Errorf("output = %q", out.String())
	}
}

// One batch prints as its start would: the log as it is, report included.
func TestFollowAllOneBatchPrintsItsLog(t *testing.T) {
	dir, root := t.TempDir(), t.TempDir()
	n, log := runningFixture(t, dir, root, "GH-1")

	endRun(
		t,
		log,
		"batch 1\nGH-1 ship: sent\n",
		"\nGH-1:  halted at ship\n",
		daemon.Exit{Code: ui.ExitHalted, Drive: n},
	)

	var out syncBuffer

	err := followAll(t.Context(), &out, dir, root)
	if testkit.ExitCode(err) != ui.ExitHalted {
		t.Fatalf("err = %v, want exit %d", err, ui.ExitHalted)
	}

	if got := out.String(); got != "batch 1\nGH-1 ship: sent\n\nGH-1:  halted at ship\n" {
		t.Errorf("output = %q", got)
	}
}

// Several batches prefix their progress and print each report once under
// its exit line. The follow exits with the highest code.
func TestFollowAllSeveralBatchesPrintEachReportOnce(t *testing.T) {
	dir, root := t.TempDir(), t.TempDir()
	n1, log1 := runningFixture(t, dir, root, "GH-1")
	n2, log2 := runningFixture(t, dir, root, "GH-2")

	report1 := "\nGH-1:  ✓ finished\nGH-1 handoff:\n  - run the backfill\n"
	report2 := "\nGH-2:  halted at ship\n"

	endRun(t, log1, "batch 1\nGH-1 ship: sent\n", report1, daemon.Exit{Code: 0, Drive: n1})
	appendLog(t, log1, "answered GH-1: batch 1 resumes for it\n")
	endRun(t, log2, "batch 2\n", report2, daemon.Exit{Code: ui.ExitHalted, Drive: n2})

	var out syncBuffer

	err := followAll(t.Context(), &out, dir, root)
	if testkit.ExitCode(err) != ui.ExitHalted {
		t.Fatalf("err = %v, want exit %d", err, ui.ExitHalted)
	}

	got := out.String()

	for _, want := range []string{
		"batch 1  batch 1\n", "batch 1  GH-1 ship: sent\n", "batch 2  batch 2\n",
		"batch 1  answered GH-1: batch 1 resumes for it\n",
		"batch 1 exited 0\n" + report1, "batch 2 exited 5\n" + report2,
	} {
		if !strings.Contains(got, want) {
			t.Errorf("output lacks %q:\n%s", want, got)
		}
	}

	if c := strings.Count(got, "GH-1 handoff:"); c != 1 {
		t.Errorf("GH-1's report printed %d times:\n%s", c, got)
	}

	if strings.Contains(got, "batch 1  GH-1 handoff:") {
		t.Errorf("the report was streamed as progress:\n%s", got)
	}
}

// A follower marks the log it tails, and only while it tails it.
func TestTailMarksTheLogFollowed(t *testing.T) {
	dir, root := t.TempDir(), t.TempDir()
	n, log := runningFixture(t, dir, root, "GH-1")

	if batchFollowedIn(dir, root, n) {
		t.Fatal("followed before any follower")
	}

	done := make(chan error, 1)
	go func() {
		_, err := tailFollowed(t.Context(), &syncBuffer{}, log)
		done <- err
	}()

	for deadline := time.Now().Add(5 * time.Second); !batchFollowedIn(dir, root, n); {
		if time.Now().After(deadline) {
			t.Fatal("the tail never marked the log")
		}

		time.Sleep(10 * time.Millisecond)
	}

	endRun(t, log, "batch 1\n", "", daemon.Exit{Drive: n})

	if err := <-done; err != nil {
		t.Fatal(err)
	}

	if batchFollowedIn(dir, root, n) {
		t.Error("still followed after the tail ended")
	}
}

// A running batch nobody follows says so in status --batches.
func TestDriveListMarksAnUnfollowedBatch(t *testing.T) {
	t.Setenv("F10_RUN_DIR", t.TempDir())

	root := t.TempDir()
	_, log := runningFixture(t, daemon.RunDir(), root, "GH-1")

	list := func() string {
		var b strings.Builder
		if err := DriveList(
			t.Context(),
			&b,
			nil,
			"",
			root,
			false,
			func(string) bool { return false },
			nil,
		); err != nil {
			t.Fatal(err)
		}

		return b.String()
	}

	if got := list(); !strings.Contains(got, "not followed: f10 status --follow follows it") {
		t.Errorf("an unfollowed batch:\n%s", got)
	}

	release, err := daemon.FollowLease(log)
	if err != nil {
		t.Fatal(err)
	}
	defer release()

	if got := list(); strings.Contains(got, "not followed") {
		t.Errorf("a followed batch:\n%s", got)
	}
}

// Report under the daemon writes its sidecar, whose offset is where the
// same text starts in the log.
func TestReportWritesItsSidecar(t *testing.T) {
	log := filepath.Join(t.TempDir(), "run.log")

	f, err := os.OpenFile(log, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()

	if _, err := f.WriteString("batch 1\n"); err != nil {
		t.Fatal(err)
	}

	t.Setenv(daemon.ReportFileEnv, daemon.ReportPath(log))

	in := &DriveInput{Out: f}
	in.Runs = capRuns(1)
	in.Runs[0].End = &driveResult{Row: "halted at plan", Code: ui.ExitHalted}

	_ = in.Report(in.Runs, nil)

	r, ok := daemon.ReadReport(log)
	if !ok || r.Offset != int64(len("batch 1\n")) {
		t.Fatalf("sidecar = %+v, %v", r, ok)
	}

	raw, err := os.ReadFile(log)
	if err != nil {
		t.Fatal(err)
	}

	if string(raw[r.Offset:]) != r.Text || !strings.Contains(r.Text, "halted at plan") {
		t.Errorf("sidecar text %q, log from offset %q", r.Text, raw[r.Offset:])
	}
}

// The line after batch <n> says the shell only follows, under the daemon only.
func TestOnlyFollowsUnderTheDaemon(t *testing.T) {
	var out strings.Builder

	onlyFollows(&out, edition.Process())

	if out.Len() != 0 {
		t.Errorf("printed outside the daemon: %q", out.String())
	}

	t.Setenv(daemon.NumberFileEnv, filepath.Join(t.TempDir(), "n"))
	onlyFollows(&out, edition.Process())

	if !strings.Contains(out.String(), "only follows") || !strings.Contains(out.String(), "f10 status --follow") {
		t.Errorf("line = %q", out.String())
	}
}

// Report under the daemon records the batch's end, never on an ask pause,
// which the batch resumes from.
func TestReportRecordsTheEndButNotAPause(t *testing.T) {
	for name, c := range map[string]struct {
		code    int
		daemon  bool
		records bool
	}{
		"halted":          {code: ui.ExitHalted, daemon: true, records: true},
		"asking":          {code: ui.ExitAsk, daemon: true},
		"no daemon":       {code: ui.ExitHalted},
		"finished in one": {code: 0, daemon: true, records: true},
	} {
		t.Run(name, func(t *testing.T) {
			if c.daemon {
				t.Setenv(daemon.NumberFileEnv, filepath.Join(t.TempDir(), "n"))
			} else {
				t.Setenv(daemon.NumberFileEnv, "")
			}

			var got []ledger.Event

			in := &DriveInput{
				Out: io.Discard, Root: "/root", Main: "/main", Now: time.Now,
				Rec:    &drivestore.Record{Number: 4},
				Record: func(_ context.Context, _ string, e ledger.Event) { got = append(got, e) },
			}
			in.Runs = capRuns(1)
			in.Runs[0].End = &driveResult{Row: "ended", Code: c.code}

			_ = in.Report(in.Runs, nil)

			if !c.records {
				if len(got) != 0 {
					t.Fatalf("recorded %d rows", len(got))
				}

				return
			}

			if len(got) != 1 || got[0].Kind != ledger.BatchEnded {
				t.Fatalf("recorded %+v, want one batch_ended", got)
			}

			p, err := ledger.Decode[*ledger.BatchEndedPayload](got[0])
			if err != nil || p.GetBatch() != 4 || p.GetRoot() != "/root" || p.GetMain() != "/main" ||
				int(p.GetCode()) != c.code {
				t.Errorf("payload %+v, %v", p, err)
			}
		})
	}
}

// A start follows its batch from a plain terminal or with --follow. From an
// agent pane it leaves the batch to report there.
func TestStayFor(t *testing.T) {
	for _, c := range []struct {
		follow bool
		pane   string
		want   Stay
	}{
		{pane: "", want: Follow},
		{pane: "w1:p1", want: Report},
		{follow: true, pane: "w1:p1", want: Follow},
	} {
		if got := StayFor(drivectl.DriveArgs{Follow: c.follow}, c.pane); got != c.want {
			t.Errorf("follow %v, pane %q: %v, want %v", c.follow, c.pane, got, c.want)
		}
	}
}
