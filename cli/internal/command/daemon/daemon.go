// Package daemon is the f10 daemon command: it runs the per-user process that
// drives and watches tasks, and reports on it, stops it or shows its log.
package daemon

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"time"

	"github.com/urfave/cli/v3"

	"github.com/amberpixels/f10/cli/internal/agents"
	"github.com/amberpixels/f10/cli/internal/api"
	"github.com/amberpixels/f10/cli/internal/asknotify"
	"github.com/amberpixels/f10/cli/internal/buildinfo"
	"github.com/amberpixels/f10/cli/internal/daemon"
	"github.com/amberpixels/f10/cli/internal/deliver"
	"github.com/amberpixels/f10/cli/internal/drive"
	"github.com/amberpixels/f10/cli/internal/edition"
	"github.com/amberpixels/f10/cli/internal/ledger"
	"github.com/amberpixels/f10/cli/internal/remote"
	"github.com/amberpixels/f10/cli/internal/render"
	"github.com/amberpixels/f10/cli/internal/target"
	"github.com/amberpixels/f10/cli/internal/webui"
)

func Command() *cli.Command {
	return &cli.Command{
		Name:  "daemon",
		Usage: "the per-user process that runs batches and watches started tasks; " + edition.CLI() + " start starts it when needed",
		Description: "Bare, it serves in the foreground: what " + edition.CLI() + " start starts, detached. " +
			"It exits after ten minutes with no batch, no watched project and no call, unless " + edition.CLI() + " remote on " +
			"turned the tailnet listener on or it runs as the service " + edition.CLI() + " remote install set up. Once a client of a " +
			"newer release says hello, it hands every batch over to that release at the batch's next tick and exits, " +
			"and a start sent meanwhile is queued for the newer daemon, which starts it as it comes up; " +
			edition.CLI() + " daemon status lists the queued starts.",
		Flags: []cli.Flag{
			&cli.BoolFlag{
				Name:  "service",
				Usage: "run as the launchd or systemd service: never idle out, and stand by while another daemon runs",
			},
			&cli.BoolFlag{
				Name:   "await-lease",
				Usage:  "wait for an older daemon handing over to let go of the lease, instead of exiting",
				Hidden: true,
			},
		},
		Action: runDaemon,
		Commands: []*cli.Command{
			{
				Name:   "status",
				Usage:  "pid, version, the batches it runs and the projects it watches",
				Action: runDaemonStatus,
			},
			{
				Name:   "stop",
				Usage:  "stop the daemon; each batch stops at its next tick, and " + edition.CLI() + " resume goes on",
				Flags:  []cli.Flag{&cli.BoolFlag{Name: "now", Usage: "stop each batch at once, not at its next tick"}},
				Action: runDaemonStop,
			},
			{
				Name:      "logs",
				Usage:     "the daemon's log, or the newest log of the batch a task belongs to",
				ArgsUsage: "[<task-id>]",
				Flags: []cli.Flag{
					&cli.BoolFlag{Name: "follow", Aliases: []string{"f"}, Usage: "keep printing until the batch exits"},
				},
				Action: runDaemonLogs,
			},
		},
	}
}

// awaitLease is how long a daemon a newer client started waits for an older
// one to drain: past the older daemon's own ten-minute drain.
const awaitLease = 11 * time.Minute

func runDaemon(ctx context.Context, cmd *cli.Command) error {
	ctx, stop := signal.NotifyContext(ctx, syscall.SIGTERM, syscall.SIGINT)
	defer stop()

	logger := log.New(cmd.ErrWriter, "", log.LstdFlags)

	s := &daemon.Server{
		Dir:     daemon.RunDir(),
		Version: buildinfo.Version(),
		Log:     logger,
		Handler: func(s *daemon.Server) http.Handler { return api.Handler(s) },
		Key:     drive.RecordKey,
		Service: cmd.Bool("service"),
	}

	if cmd.Bool("await-lease") {
		s.AwaitLease = awaitLease
	}

	if dir, err := remote.Dir(); err == nil {
		s.Remote = &remote.Listener{
			Dir:     dir,
			App:     webui.Handler(),
			Certs:   &remote.Certs{Dir: filepath.Join(dir, "tls")},
			Version: buildinfo.Version(),
		}
		s.Local = &remote.Local{Dir: dir, App: webui.Handler()}
	} else {
		logger.Printf("no tailnet listener: %v", err)
	}

	// the handlers' Herdr calls run under the newest local session, since the
	// daemon outlives the client that spawned it
	agents.SessionEnv = s.SessionEnv

	s.Router = &deliver.Router{
		Dir:     s.Dir,
		Ledgers: func() []string { return ledgers(ctx) },
		Sinks:   []deliver.Sink{deliver.PaneSink{Host: paneHost}},
		// under the newest local session, as the pane sink's calls are
		Tell: func(ctx context.Context, ev asknotify.Event) error {
			return asknotify.Tell(ctx, ev, agents.Agents(""))
		},
		RunsAgain: func(main string) func(string, time.Time) bool { return drive.RunsAgainIn(ctx, main) },
		Log:       logger.Printf,
	}

	err := s.Serve(ctx)
	if errors.Is(err, daemon.ErrRunning) {
		fmt.Fprintln(cmd.Writer, err)

		return nil
	}

	return err
}

func runDaemonStatus(ctx context.Context, cmd *cli.Command) error {
	w := cmd.Writer

	rep, err := daemon.GetStatus(ctx, daemon.RunDir(), buildinfo.Version())
	if errors.Is(err, daemon.ErrNotRunning) {
		fmt.Fprintln(w, "no "+edition.CLI()+" daemon is running")

		return nil
	}

	if err != nil {
		return err
	}

	drive.WriteDaemonStatus(ctx, w, render.LinksFor(w, false), rep)

	if version, queued := daemon.Queued(daemon.RunDir()); len(queued) > 0 {
		fmt.Fprintf(w, "queued for %s %s, started once the handover ends (%s stop <task-id> drops one):\n",
			edition.CLI(), version, edition.CLI())

		for _, q := range queued {
			fmt.Fprintf(w, "  %s start %s   in %s\n", edition.CLI(), strings.Join(q.Args, " "), q.Dir)
		}
	}

	return nil
}

func runDaemonStop(ctx context.Context, cmd *cli.Command) error {
	err := daemon.Stop(ctx, daemon.RunDir(), !cmd.Bool("now"), false)
	if errors.Is(err, daemon.ErrNotRunning) {
		fmt.Fprintln(cmd.Writer, "no "+edition.CLI()+" daemon is running")

		return nil
	}

	if err != nil {
		return err
	}

	if cmd.Bool("now") {
		fmt.Fprintln(
			cmd.Writer,
			edition.CLI()+" daemon stopping: each batch stops now; "+edition.CLI()+" resume <task-id> goes on with one",
		)
	} else {
		fmt.Fprintln(
			cmd.Writer,
			edition.CLI()+" daemon stopping: each batch stops at its next tick; "+edition.CLI()+" resume <task-id> goes on with one",
		)
	}

	return nil
}

func runDaemonLogs(ctx context.Context, cmd *cli.Command) error {
	dir := daemon.RunDir()
	path := daemon.LogPath(dir)

	if arg := cmd.Args().First(); arg != "" {
		t, err := target.For(ctx, cmd)
		if err != nil {
			return err
		}

		n, err := drive.LogBatch(ctx, t, arg)
		if err != nil {
			return err
		}

		if path = daemon.FindLog(dir, t.Layout.StorageRoot.Path(), n); path == "" {
			return fmt.Errorf("no daemon log for batch %d in this project", n)
		}
	}

	if !cmd.Bool("follow") {
		f, err := os.Open(path)
		if err != nil {
			return err
		}
		defer f.Close()

		_, err = io.Copy(cmd.Writer, f)

		return err
	}

	ctx, stop := signal.NotifyContext(ctx, os.Interrupt)
	defer stop()

	release, _ := daemon.FollowLease(path) // a mark only: an unmarked follow still follows
	defer release()

	_, err := drive.TailLog(ctx, cmd.Writer, path)
	if errors.Is(err, context.Canceled) {
		return nil
	}

	return err
}

// paneHost is the agent host under the newest local session, which can list
// its agents and workspaces.
func paneHost() (deliver.Host, error) {
	b := agents.Agents("")
	if err := b.Available(); err != nil {
		return nil, err
	}

	h, ok := b.(deliver.Host)
	if !ok {
		return nil, fmt.Errorf("%s lists no agents", b.Name())
	}

	return h, nil
}

// ledgers are every edition's ledger: the daemon's own, and each <name>.db
// beside it, which a batch run as another edition records into.
func ledgers(ctx context.Context) []string {
	own := ledger.Path(ctx)
	if own == "" || os.Getenv(ledger.PathEnv) != "" {
		return []string{own}
	}

	found, _ := filepath.Glob(filepath.Join(filepath.Dir(own), "*.db"))

	return append([]string{own}, slices.DeleteFunc(found, func(p string) bool { return p == own })...)
}
