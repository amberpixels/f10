//go:build unix

package daemon

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"slices"
	"syscall"
	"time"

	"github.com/amberpixels/f10/cli/internal/edition"
	"github.com/amberpixels/f10/cli/internal/flock"
	"github.com/amberpixels/f10/cli/internal/ownbinary"
	"github.com/amberpixels/f10/cli/internal/shell"
)

// An Ensurer finds this user's daemon, or starts one.
type Ensurer struct {
	Dir     string
	Version string
	// Follow takes any daemon running, whatever its version: a client
	// following a drive into the daemon that resumed it.
	Follow bool
	// Spawn starts a daemon detached; by default `<exe> daemon` in its own
	// session, its output to the daemon log.
	Spawn func(ctx context.Context) error
	// Draining is told when an older daemon is being replaced, Kept when a
	// daemon this client does not replace runs another version.
	Draining, Kept func(running string)
	// Waiting is told once, in a line, why this client waits when a stopping
	// daemon keeps it longer than a moment. Unset, the line goes to stderr.
	Waiting func(line string)
	waited  bool
	// Driven is a client inside a batch's agent (F10_DRIVEN): an older
	// one keeps the daemon, because its batch may have resumed there after a
	// refresh and must still finish. Unset, Ensure reads the environment.
	Driven *bool
	// InBatch reports a client whose checkout a live batch holds. It is asked
	// only when an older client carries no F10_DRIVEN, which a pane handed
	// back to its batch and an agent that takes no settings never have.
	InBatch func(ctx context.Context) bool
	// Own is the client's copy of the binary, for the message that refuses it.
	// Unset, Ensure reads this process's.
	Own *ownbinary.Own
	// StartWait bounds how long a new daemon has to listen; DrainWait how
	// long an old one has to drain.
	StartWait, DrainWait time.Duration
}

// Ensure is Ensurer.Ensure with no options: the daemon a plain client
// takes, for callers that neither follow a drive nor check for a batch.
func Ensure(ctx context.Context, dir, version string) (Info, error) {
	return (&Ensurer{Dir: dir, Version: version}).Ensure(ctx)
}

// Ensure returns a daemon listening, starting one when none does. A newer
// client's hello makes the daemon hand its batches over to that release,
// and the client keeps it meanwhile: it still answers, and queues a start.
// An older client outside a batch is refused.
// The start lease keeps two clients at once to one daemon. A daemon kept
// whose API this client does not speak is an error naming both.
func (e *Ensurer) Ensure(ctx context.Context) (Info, error) {
	info, err := e.ensure(ctx)
	if err != nil {
		return info, err
	}

	return info, APIError(info, e.Version)
}

func (e *Ensurer) ensure(ctx context.Context) (Info, error) {
	if e.StartWait == 0 {
		e.StartWait = 5 * time.Second
	}

	if e.DrainWait == 0 {
		e.DrainWait = 11 * time.Minute
	}

	// the client that drained the daemon starts the next one; a follower
	// starting its own could bring an older binary back
	if e.Follow {
		if rep, ok := e.awaitAny(ctx); ok {
			return rep, nil
		}
	}

	for range 3 {
		rep, done, err := e.settle(ctx)
		if err != nil || done {
			return rep, err
		}

		rep, started, err := e.start(ctx)
		if err != nil || started {
			return rep, err
		}
	}

	return Info{}, errors.New(
		"the " + edition.CLI() + " daemon kept changing while this client started: run the command again",
	)
}

// settle keeps, waits out or drains the daemon running; done is false when
// this client must start one.
func (e *Ensurer) settle(ctx context.Context) (Info, bool, error) {
	rep, err := e.hello(ctx)

	held := daemonHeld(e.Dir)

	switch {
	case err == nil && rep.handingOver() && !e.locked(ctx, rep):
		// waiting out a handover would hold the call until the slowest batch
		// reaches its tick
		return rep, true, nil
	case (err == nil && rep.Stopping) || (err != nil && held):
		return Info{}, false, e.gone(ctx, "")
	case err == nil && e.locked(ctx, rep):
		return Info{}, false, &VersionLockedError{Client: e.Version, Daemon: rep.Version, Own: e.own()}
	case err == nil && e.keeps(rep):
		if rep.Version != e.Version && rep.Refresh == nil && !e.Follow && e.Kept != nil {
			e.Kept(rep.Version)
		}

		return rep, true, nil
	case err == nil:
		if e.Draining != nil {
			e.Draining(rep.Version)
		}

		// so a service of the older release, restarted by launchd or
		// systemd, stands by instead of taking the drained drives back
		if err := writeNewest(e.Dir, e.Version); err != nil {
			return Info{}, false, fmt.Errorf("daemon: %w", err)
		}

		if err := Stop(ctx, e.Dir, true, true); err != nil {
			return Info{}, false, fmt.Errorf("stopping daemon %s: %w", rep.Version, err)
		}

		if err := e.gone(ctx, e.Version); err != nil {
			return Info{}, false, err
		}

		// again once drained: a drain can outlast the hold, which must cover
		// the moment the old daemon lets go of the lease
		return Info{}, false, writeNewest(e.Dir, e.Version)
	}

	return Info{}, false, nil
}

// start spawns this binary's daemon under the start lease. started is
// false when, holding the lease, it finds a daemon it must not start over:
// one stopping, or one it replaces, which settle handles again.
func (e *Ensurer) start(ctx context.Context) (Info, bool, error) {
	if err := os.MkdirAll(e.Dir, 0o700); err != nil {
		return Info{}, false, fmt.Errorf("daemon: %w", err)
	}

	if err := ownDir(e.Dir); err != nil {
		return Info{}, false, err
	}

	lease, err := e.startLease(ctx)
	if err != nil {
		return Info{}, false, err
	}
	defer lease.Release()

	if rep, err := e.hello(ctx); err == nil {
		if (!rep.Stopping || rep.handingOver()) && e.locked(ctx, rep) {
			return Info{}, false, &VersionLockedError{Client: e.Version, Daemon: rep.Version, Own: e.own()}
		}

		return rep, (!rep.Stopping || rep.handingOver()) && e.keeps(rep), nil
	}

	if daemonHeld(e.Dir) {
		return Info{}, false, nil
	}

	spawn := e.Spawn
	if spawn == nil {
		spawn = func(ctx context.Context) error {
			exe, err := os.Executable()
			if err != nil {
				return err
			}

			return spawnDaemon(ctx, exe, e.Dir)
		}
	}

	if err := spawn(ctx); err != nil {
		return Info{}, false, fmt.Errorf("starting the "+edition.CLI()+" daemon: %w", err)
	}

	deadline := time.Now().Add(e.StartWait)
	for {
		rep, err := e.hello(ctx)
		if err == nil {
			return rep, true, nil
		}

		if time.Now().After(deadline) {
			return Info{}, false, fmt.Errorf(
				"the "+edition.CLI()+" daemon did not start within %s: see %s",
				e.StartWait,
				LogPath(e.Dir),
			)
		}

		if err := sleep(ctx, 50*time.Millisecond); err != nil {
			return Info{}, false, err
		}
	}
}

// awaitAny waits for a daemon, any version, to listen and not be stopping.
// False when none appears: past DrainWait, or once no daemon has held the
// lease for StartWait, the upgrading client having died.
func (e *Ensurer) awaitAny(ctx context.Context) (Info, bool) {
	began := time.Now()
	deadline := began.Add(e.DrainWait + e.StartWait)

	var free time.Time

	for time.Now().Before(deadline) {
		rep, err := e.hello(ctx)
		if err == nil && !rep.Stopping {
			return rep, true
		}

		if err == nil {
			e.waiting(rep, "", began)
		}

		held := daemonHeld(e.Dir)

		switch {
		case err == nil || held:
			free = time.Time{}
		case free.IsZero():
			free = time.Now()
		case time.Since(free) > e.StartWait:
			return Info{}, false
		}

		if sleep(ctx, 100*time.Millisecond) != nil {
			return Info{}, false
		}
	}

	return Info{}, false
}

// keeps is a daemon this client uses as it is. That is its own release, or
// one it follows a batch into, or a development build it cannot order. It is
// also an older one that refreshes once its batches end, and a newer one
// that locked lets through.
func (e *Ensurer) keeps(rep Info) bool {
	return e.Follow || rep.Version == e.Version || !Newer(e.Version, rep.Version) || rep.Refreshes
}

// locked is a daemon of a newer release than this client. Only a client
// inside a batch may use it, because any other would run work on a release
// it was not built for.
func (e *Ensurer) locked(ctx context.Context, rep Info) bool {
	if e.Follow || e.driven() || !Newer(rep.Version, e.Version) {
		return false
	}

	return e.InBatch == nil || !e.InBatch(ctx)
}

func (e *Ensurer) own() ownbinary.Own {
	if e.Own != nil {
		return *e.Own
	}

	return ownbinary.Here()
}

// DrivenEnv marks the environment of an agent a drive runs, so a hook can
// tell a drive's agent from one the user works in.
const DrivenEnv = "F10_DRIVEN"

func (e *Ensurer) driven() bool {
	if e.Driven != nil {
		return *e.Driven
	}

	return os.Getenv(DrivenEnv) != ""
}

func (e *Ensurer) hello(ctx context.Context) (Info, error) {
	return Hello(ctx, e.Dir, e.Version)
}

// gone waits for a stopping daemon's lease to free. A held lease with no
// answer is also a daemon still starting, since Serve locks before it
// listens, so one that answers and is not stopping ends the wait too. to is
// the release this client asked it to make way for, "" when it asked nothing.
func (e *Ensurer) gone(ctx context.Context, to string) error {
	began := time.Now()
	deadline := began.Add(e.DrainWait)

	for {
		if !daemonHeld(e.Dir) {
			return nil
		}

		if rep, err := e.hello(ctx); err == nil {
			if !rep.Stopping {
				return nil
			}

			e.waiting(rep, to, began)
		}

		if time.Now().After(deadline) {
			return fmt.Errorf(
				"the old "+edition.CLI()+" daemon did not stop within %s: "+edition.CLI()+" daemon stop --now",
				e.DrainWait,
			)
		}

		if err := sleep(ctx, 100*time.Millisecond); err != nil {
			return err
		}
	}
}

// waitQuiet is how long a client waits for a stopping daemon before it says
// so: most are gone by then.
const waitQuiet = 1500 * time.Millisecond

// waiting says once that this client has waited for rep since began.
func (e *Ensurer) waiting(rep Info, to string, began time.Time) {
	if e.waited || time.Since(began) < waitQuiet {
		return
	}

	e.waited = true

	if e.Waiting != nil {
		e.Waiting(rep.waitingLine(to))
	} else {
		fmt.Fprintln(os.Stderr, rep.waitingLine(to))
	}
}

// startLease waits for the lease that lets one client start a daemon.
func (e *Ensurer) startLease(ctx context.Context) (*flock.Lease, error) {
	deadline := time.Now().Add(e.StartWait + time.Second)

	for {
		l, err := lock(e.Dir, lockStart)

		held := flock.HeldError{}
		if !errors.As(err, &held) {
			return l, err
		}

		if time.Now().After(deadline) {
			return nil, fmt.Errorf("another client is starting the "+edition.CLI()+" daemon (pid %d)", holderPID(held))
		}

		if err := sleep(ctx, 50*time.Millisecond); err != nil {
			return nil, err
		}
	}
}

// spawnDaemon starts exe's daemon orphaned, its output to the daemon log in
// dir. It is never the client's child, so stopping the client's process
// tree, as an agent host stops a background command, leaves it running.
func spawnDaemon(_ context.Context, exe, dir string) error {
	out, err := openLog(dir)
	if err != nil {
		return err
	}
	defer out.Close()

	d := shell.Detach{Exe: exe, Args: []string{"daemon"}, Env: daemonEnv(os.Environ()), Stdout: out, Stderr: out}

	return d.Start()
}

// HandOverOlder makes a daemon that waits for its batches (Info.Waits) hand
// them over now, as a daemon of this release does by itself. It asks for an
// upgrade drain and returns at once. The daemon of exe it leaves behind takes
// the lease once the old one lets go, then resumes and starts the batches.
func HandOverOlder(ctx context.Context, dir, version, exe string) error {
	// so a service of the older release stands by instead of taking them back
	if err := writeNewest(dir, version); err != nil {
		return fmt.Errorf("daemon: %w", err)
	}

	if err := Stop(ctx, dir, true, true); err != nil {
		return err
	}

	out, err := openLog(dir)
	if err != nil {
		return err
	}
	defer out.Close()

	d := shell.Detach{
		Exe: exe, Args: []string{"daemon", "--await-lease"},
		Env: daemonEnv(os.Environ()), Stdout: out, Stderr: out,
	}

	return d.Start()
}

// startNewer starts the newer release's daemon straight from the old one: the
// old daemon exits right after, and Detach would make a refresh depend on the
// old binary still being on disk.
func startNewer(ctx context.Context, exe, dir string) error {
	out, err := openLog(dir)
	if err != nil {
		return err
	}
	defer out.Close()

	// the daemon outlives the old one: its context never cancels it
	cmd := exec.CommandContext(context.WithoutCancel(ctx), exe, "daemon")
	cmd.Env = daemonEnv(os.Environ())
	cmd.Stdout, cmd.Stderr = out, out
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}

	if err := cmd.Start(); err != nil {
		return err
	}

	return cmd.Process.Release()
}

func openLog(dir string) (*os.File, error) {
	return os.OpenFile(LogPath(dir), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
}

// daemonEnv is the spawning client's environment without its edition. The
// daemon serves every edition on the machine, and each call names its own.
// Inheriting the first client's would put its prefix, its plugin root and its
// cuts into another's batch.
func daemonEnv(environ []string) []string {
	return slices.DeleteFunc(slices.Clone(environ), editionVar)
}

func sleep(ctx context.Context, d time.Duration) error {
	t := time.NewTimer(d)
	defer t.Stop()

	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}
