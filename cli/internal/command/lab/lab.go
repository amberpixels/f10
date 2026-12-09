// Package lab is the f10 lab command. It serves a run on localhost to the lab
// page, which browses the run's files, diffs and searches. A run is an eval
// folder, or a task's or a PR's change read from git.
package lab

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"syscall"
	"time"

	"github.com/urfave/cli/v3"

	"github.com/amberpixels/f10/cli/internal/lab"
	"github.com/amberpixels/f10/cli/internal/labui"
	"github.com/amberpixels/f10/cli/internal/render"
	"github.com/amberpixels/f10/cli/internal/target"
	"github.com/amberpixels/f10/cli/internal/ui"
)

// Command is the lab verb.
func Command() *cli.Command {
	return &cli.Command{
		Name: "lab",
		Usage: "browse an eval run or set folder, or a task's or a PR's change, in the browser: its file tree, " +
			"each file's diff, a fuzzy file palette and a search across the files; runs until Ctrl+C",
		ArgsUsage: "<run or set folder | task-id | PR>",
		Flags: []cli.Flag{
			&cli.IntFlag{Name: "port", Usage: "listen on this `PORT` instead of a free one"},
			render.LinkFlag(),
		},
		// a folder named skills opens as ./skills
		Commands: []*cli.Command{skillsCommand()},
		Action:   runLab,
	}
}

func runLab(ctx context.Context, cmd *cli.Command) error {
	if cmd.Args().Len() != 1 {
		return ui.Refuse(
			ui.ExitUsage,
			"pass one run or set folder, a task id or a PR",
			"lab: name one <run or set folder | task-id | PR>",
		)
	}

	src, err := sourceFor(ctx, cmd, cmd.Args().First())
	if err != nil {
		return fmt.Errorf("lab: %w", err)
	}

	ctx, stop := signal.NotifyContext(ctx, os.Interrupt, syscall.SIGTERM)
	defer stop()

	open := func(ctx context.Context, url string) error { return ui.Open(ctx, "", url) }
	if cmd.Bool("link") {
		open = nil
	}

	return serve(ctx, cmd.Writer, cmd.ErrWriter, src, cmd.Int("port"), open)
}

// sourceFor reads arg as a folder when one is there, else as a task or a PR,
// so a folder named like a task id still opens as the folder.
func sourceFor(ctx context.Context, cmd *cli.Command, arg string) (lab.Source, error) {
	if info, err := os.Stat(arg); err == nil && info.IsDir() {
		dir, err := filepath.Abs(arg)
		if err != nil {
			return nil, err
		}

		return lab.OpenPath(dir)
	}

	t, err := target.For(ctx, cmd)
	if err != nil {
		return nil, err
	}

	return changeSource(ctx, t, arg, claudeConfigDir(), cmd.ErrWriter)
}

// claudeConfigDir is where Claude Code keeps its session logs.
func claudeConfigDir() string {
	if dir := os.Getenv("CLAUDE_CONFIG_DIR"); dir != "" {
		return dir
	}

	home, _ := os.UserHomeDir()

	return filepath.Join(home, ".claude")
}

// serve listens on localhost, prints the page's url, hands it to open when
// there is one, and serves until ctx ends.
func serve(ctx context.Context, out, errOut io.Writer, src lab.Source, port int,
	open func(context.Context, string) error,
) error {
	var lc net.ListenConfig

	ln, err := lc.Listen(ctx, "tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(port)))
	if err != nil {
		return fmt.Errorf("lab: %w", err)
	}

	addr, ok := ln.Addr().(*net.TCPAddr)
	if !ok {
		_ = ln.Close()

		return fmt.Errorf("lab: listening on %s, not TCP", ln.Addr())
	}

	port = addr.Port
	url := fmt.Sprintf("http://127.0.0.1:%d/", port)

	srv := &http.Server{Handler: Handler(src, port), ReadHeaderTimeout: 10 * time.Second}

	served := make(chan error, 1)
	go func() { served <- srv.Serve(ln) }()

	if _, err := fmt.Fprintln(out, url); err != nil {
		return err
	}

	// the url is printed, so a missing opener leaves the user a way in
	if open != nil {
		if err := open(ctx, url); err != nil {
			_, _ = fmt.Fprintln(errOut, "lab:", err)
		}
	}

	select {
	case err := <-served:
		return err
	case <-ctx.Done():
	}

	shutdown, cancel := context.WithTimeout(context.WithoutCancel(ctx), 2*time.Second)
	defer cancel()

	if err := srv.Shutdown(shutdown); err != nil && !errors.Is(err, http.ErrServerClosed) {
		return err
	}

	return nil
}

// Handler is the API under /api/ and the page at every other path, behind
// the Host check.
func Handler(src lab.Source, port int) http.Handler {
	mux := http.NewServeMux()
	mux.Handle("/api/", lab.Handler(src))
	mux.Handle("/", labui.Handler())

	return localOnly(mux, port)
}

// localOnly refuses a request named for any host but this listener. The API
// returns file contents, and a page on another site that rebinds its name to
// 127.0.0.1 would otherwise read them.
func localOnly(next http.Handler, port int) http.Handler {
	allowed := map[string]bool{
		net.JoinHostPort("127.0.0.1", strconv.Itoa(port)): true,
		net.JoinHostPort("localhost", strconv.Itoa(port)): true,
	}

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !allowed[r.Host] {
			http.Error(w, "lab answers only on 127.0.0.1 and localhost", http.StatusForbidden)

			return
		}

		next.ServeHTTP(w, r)
	})
}
