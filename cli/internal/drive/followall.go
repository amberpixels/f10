package drive

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/signal"
	"slices"
	"strconv"
	"sync"
	"time"

	"github.com/urfave/cli/v3"

	"github.com/amberpixels/f10/cli/internal/daemon"
	"github.com/amberpixels/f10/cli/internal/drivestore"
	"github.com/amberpixels/f10/cli/internal/edition"
	"github.com/amberpixels/f10/cli/internal/target"
	"github.com/amberpixels/f10/cli/internal/ui"
)

// FollowAll follows every batch running in the project when it starts,
// until the last one exits, and exits with the highest code among them.
// One batch prints exactly as its start would. Several prefix each line
// and print each report whole when its batch exits.
func FollowAll(ctx context.Context, w io.Writer, t *target.Target) error {
	return followAll(ctx, w, daemon.RunDir(), t.Layout.StorageRoot.Path())
}

// followAll is FollowAll over the daemon's run dir and a storage root.
func followAll(ctx context.Context, w io.Writer, dir, root string) error {
	running, err := runningBatches(dir, root)
	if err != nil {
		return err
	}

	if len(running) == 0 {
		fmt.Fprintln(w, "no batch running in this project")

		return nil
	}

	ctx, stop := signal.NotifyContext(ctx, os.Interrupt)
	defer stop()

	if len(running) == 1 {
		return followSingle(ctx, w, dir, root, running[0].log)
	}

	var (
		mu    sync.Mutex
		wg    sync.WaitGroup
		codes = make([]int, len(running))
		errs  = make([]error, len(running))
	)

	for i, b := range running {
		wg.Go(func() {
			out := &prefixWriter{w: w, mu: &mu, prefix: "batch " + strconv.Itoa(b.n) + "  "}
			codes[i], errs[i] = followOne(ctx, out, dir, root, &running[i])
		})
	}

	wg.Wait()

	if err := errors.Join(errs...); err != nil {
		if !errors.Is(err, context.Canceled) {
			return err
		}

		// only a batch still followed when Ctrl+C came keeps running unseen
		for i, b := range running {
			if errors.Is(errs[i], context.Canceled) {
				keepsRunning(w, dir, b.log)
			}
		}

		return cli.Exit("", 130)
	}

	code := 0
	for _, c := range codes {
		code = max(code, c)
	}

	if code != 0 {
		return cli.Exit("", code)
	}

	return nil
}

// A runningBatch is a batch whose drive holds its lease, with its live log,
// which its follower moves on as the batch runs again.
type runningBatch struct {
	n   int
	log string
}

// runningBatches are root's batches running now, oldest first, each with
// the log the daemon writes it to. A batch with no log yet is left out.
func runningBatches(dir, root string) ([]runningBatch, error) {
	recs, err := drivestore.List(root)
	if err != nil {
		return nil, err
	}

	var out []runningBatch

	for _, rec := range slices.Backward(recs) {
		n := rec.Number
		if _, running := drivestore.Probe(root, drivestore.DriveKey(n)); !running {
			continue
		}

		if log := daemon.FindLog(dir, root, n); log != "" {
			out = append(out, runningBatch{n: n, log: log})
		}
	}

	return out, nil
}

// followSingle follows one batch as its start's follower does, into the
// run an upgrade or an answer starts, without ever resuming it itself.
func followSingle(ctx context.Context, w io.Writer, dir, root, log string) error {
	for {
		exit, err := followAsks(ctx, w, dir, root, log)
		if errors.Is(err, context.Canceled) {
			return cli.Exit("", 130)
		}

		if err != nil {
			return err
		}

		if exit.Code == 0 {
			return nil
		}

		if !runsAgain(exit) {
			if drained(exit) {
				fmt.Fprintf(w, "batch %d stopped with the "+edition.CLI()+" daemon: %s goes on\n",
					exit.Drive, resumeHint(root, exit.Drive))
			}

			return cli.Exit("", exit.Code)
		}

		next, err := awaitResume(ctx, dir, root, exit.Drive, log)
		if errors.Is(err, context.Canceled) {
			return cli.Exit("", 130)
		}

		if err != nil {
			return err
		}

		if next == "" {
			return cli.Exit("", exit.Code)
		}

		log = next
	}
}

// drained is a run that ended for a daemon stop or refresh, or to restart.
func drained(exit daemon.Exit) bool {
	return exit.Code == daemon.ExitDrained || exit.Code == daemon.ExitResume
}

// runsAgain is a drained run some daemon starts again by itself.
func runsAgain(exit daemon.Exit) bool {
	return drained(exit) && exit.Drive > 0 &&
		(exit.Reason == daemon.ReasonUpgrade || exit.Reason == daemon.ReasonResumed)
}

// followOne follows batch b's runs into the prefixed writer w until no run
// comes next. It waits through asks and follows the run an upgrade or an
// answer starts. Each run's report goes out once, whole, when that run exits.
func followOne(ctx context.Context, w *prefixWriter, dir, root string, b *runningBatch) (int, error) {
	for {
		log := b.log

		exit, err := tailUntilReport(ctx, w, log)
		if err != nil {
			return 0, err
		}

		w.block(fmt.Sprintf("batch %d exited %d\n", b.n, exit.Code), reportText(log))

		again := exit.Drive > 0 && (exit.Code == ui.ExitAsk || runsAgain(exit))
		if !again {
			if drained(exit) {
				w.block(fmt.Sprintf("batch %d stopped with the "+edition.CLI()+" daemon: %s goes on\n",
					b.n, resumeHint(root, b.n)), "")
			}

			return exit.Code, nil
		}

		next, err := awaitResume(ctx, dir, root, exit.Drive, log)
		if err != nil {
			return exit.Code, err
		}

		if next == "" {
			w.block(fmt.Sprintf("batch %d was stopped while it waited\n", b.n), "")

			return exit.Code, nil
		}

		b.log = next
	}
}

// reportText is log's report as its sidecar holds it, "" when none.
func reportText(log string) string {
	r, ok := daemon.ReadReport(log)
	if !ok || r.Offset < 0 {
		return ""
	}

	return r.Text
}

// tailUntilReport is TailLog that leaves out the run's report, which the
// caller prints whole, and copies everything before and after it. It checks
// the sidecar after each read: the drive writes the sidecar first, so a read
// that reached report bytes always sees it.
func tailUntilReport(ctx context.Context, w io.Writer, log string) (daemon.Exit, error) {
	release, _ := daemon.FollowLease(log) // a mark only: an unmarked follow still follows
	defer release()

	var f *os.File

	for i := 0; ; i++ {
		var err error
		if f, err = os.Open(log); err == nil {
			break
		} else if i >= 50 {
			return daemon.Exit{}, err
		}

		if err := sleepCtx(ctx, 100*time.Millisecond); err != nil {
			return daemon.Exit{}, err
		}
	}
	defer f.Close()

	var pos int64 // the file offset of the next byte read

	copyNew := func() error {
		chunk, err := io.ReadAll(f)
		if err != nil {
			return err
		}

		start := pos
		pos += int64(len(chunk))

		if r, ok := daemon.ReadReport(log); ok && r.Offset >= 0 {
			chunk = cutRange(chunk, start, r.Offset, r.Offset+int64(len(r.Text)))
		}

		_, err = w.Write(chunk)

		return err
	}

	for {
		if err := copyNew(); err != nil {
			return daemon.Exit{}, err
		}

		if exit, ok := daemon.ReadExit(log); ok {
			return exit, copyNew()
		}

		if err := sleepCtx(ctx, 200*time.Millisecond); err != nil {
			return daemon.Exit{}, err
		}
	}
}

// cutRange is chunk, read from file offset start, without the bytes that
// fall in the file range [from, to).
func cutRange(chunk []byte, start, from, to int64) []byte {
	end := start + int64(len(chunk))
	if to <= start || from >= end {
		return chunk
	}

	lo, hi := max(from, start)-start, min(to, end)-start

	return append(chunk[:lo:lo], chunk[hi:]...)
}

// A prefixWriter puts prefix before each line it writes to w, holding a
// partial line until its newline, under mu so batches never interleave
// inside a line.
type prefixWriter struct {
	w       io.Writer
	mu      *sync.Mutex
	prefix  string
	pending []byte
}

func (p *prefixWriter) Write(b []byte) (int, error) {
	p.pending = append(p.pending, b...)

	for {
		i := bytes.IndexByte(p.pending, '\n')
		if i < 0 {
			return len(b), nil
		}

		line := p.pending[:i+1]

		p.mu.Lock()
		_, err := io.WriteString(p.w, p.prefix+string(line))
		p.mu.Unlock()

		if err != nil {
			return len(b), err
		}

		p.pending = p.pending[i+1:]
	}
}

// block writes head and then body unprefixed, as one piece, after any
// partial line still held.
func (p *prefixWriter) block(head, body string) {
	p.mu.Lock()
	defer p.mu.Unlock()

	if len(p.pending) > 0 {
		_, _ = io.WriteString(p.w, p.prefix+string(p.pending)+"\n")
		p.pending = nil
	}

	_, _ = io.WriteString(p.w, head+body)
}
