package panerun

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strconv"
	"syscall"

	"github.com/amberpixels/f10/cli/internal/fsx"
)

// Exec runs the run whose spec is at spec on the pane's own terminal, so
// colours, progress bars and Ctrl+C behave as if typed, then records its
// exit code beside the spec and returns it.
func Exec(ctx context.Context, spec string, stdin io.Reader, stdout, stderr io.Writer) (int, error) {
	run, err := ReadSpec(spec)
	if err != nil {
		return 0, err
	}

	if len(run.Argv) == 0 {
		return 0, fmt.Errorf("%s: no command", spec)
	}

	// Ctrl+C and a closed pane reach the child through the terminal itself;
	// this process stays to record how it ended, and passes on a plain kill
	signals := make(chan os.Signal, 1)
	signal.Notify(signals, os.Interrupt, syscall.SIGTERM, syscall.SIGHUP)
	defer signal.Stop(signals)

	// the argv is the agent's own command, typed for it by f10 pane run
	cmd := exec.CommandContext(ctx, run.Argv[0], run.Argv[1:]...) //nolint:gosec // see above
	cmd.Dir = run.Dir
	cmd.Stdin, cmd.Stdout, cmd.Stderr = stdin, stdout, stderr

	var code int

	if err := cmd.Start(); err != nil {
		fmt.Fprintln(stderr, err)

		code = 127
	} else {
		done := make(chan struct{})

		go func() {
			for {
				select {
				case s := <-signals:
					if s == syscall.SIGTERM {
						_ = cmd.Process.Signal(s)
					}
				case <-done:
					return
				}
			}
		}()

		code = exitCode(cmd.Wait())

		close(done)
	}

	status := filepath.Join(filepath.Dir(spec), "status")

	return code, fsx.WriteFile(status, []byte(strconv.Itoa(code)+"\n"), 0o600)
}

// exitCode is the code a shell would show: 128 plus the signal for a
// command a signal ended.
func exitCode(err error) int {
	if err == nil {
		return 0
	}

	var ee *exec.ExitError
	if !errors.As(err, &ee) {
		return 1
	}

	if ws, ok := ee.Sys().(syscall.WaitStatus); ok && ws.Signaled() {
		return 128 + int(ws.Signal())
	}

	return ee.ExitCode()
}
