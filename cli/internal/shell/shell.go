// Package shell is the binary's door to every external command that is not
// git, which gitx owns. Every entry point is a variable so tests can
// substitute it: nothing here should launch a browser or block on a pager under `go test`.
package shell

import (
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"strings"
	"time"
)

// DetachEnv marks this binary run as Detach's middle process, which
// RunDetached turns into a start of its argv.
const DetachEnv = "F10_DETACH"

// A Result is one finished command: its trimmed streams and its exit code.
type Result struct {
	Stdout string
	Stderr string
	Code   int
}

// Capture runs name in dir. A non-zero exit is a Result, not an error, since
// the driver contract reserves an exit code with a meaning and classifying
// codes belongs to the caller; only a command that could not start is an error.
var Capture = func(ctx context.Context, dir, name string, args ...string) (Result, error) {
	return run(ctx, dir, nil, name, args...)
}

// CaptureInput is Capture with input on stdin, for a driver's write verbs.
var CaptureInput = func(ctx context.Context, dir, input, name string, args ...string) (Result, error) {
	return run(ctx, dir, strings.NewReader(input), name, args...)
}

// CaptureGroup is CaptureInput in a process group of its own, which a
// cancelled ctx kills whole, so nothing the command started outlives it.
var CaptureGroup = func(ctx context.Context, dir, input, name string, args ...string) (Result, error) {
	cmd := command(ctx, dir, strings.NewReader(input), name, args...)
	killGroup(cmd)

	return finish(cmd)
}

// waitDelay is how long a finished or killed command's leftover children
// (a driver's curl) may hold its pipes open before run stops reading them.
const waitDelay = 2 * time.Second

// envKey carries the environment WithEnv gives a context's commands.
type envKey struct{}

// WithEnv runs the commands Capture starts under ctx with env instead of
// this process's environment: the daemon calling a tool for a session it
// does not belong to.
func WithEnv(ctx context.Context, env []string) context.Context {
	if env == nil {
		return ctx
	}

	return context.WithValue(ctx, envKey{}, env)
}

// EnvOf is the environment WithEnv set on ctx, nil for none.
func EnvOf(ctx context.Context) []string {
	env, _ := ctx.Value(envKey{}).([]string)

	return env
}

func run(ctx context.Context, dir string, stdin io.Reader, name string, args ...string) (Result, error) {
	return finish(command(ctx, dir, stdin, name, args...))
}

func command(ctx context.Context, dir string, stdin io.Reader, name string, args ...string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Dir = dir
	cmd.Env = EnvOf(ctx)
	cmd.Stdin = stdin
	cmd.WaitDelay = waitDelay

	return cmd
}

func finish(cmd *exec.Cmd) (Result, error) {
	var stdout, stderr strings.Builder

	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	err := cmd.Run()
	res := Result{
		Stdout: strings.TrimRight(stdout.String(), "\n"),
		Stderr: strings.TrimSpace(stderr.String()),
	}

	if exitErr, ok := errors.AsType[*exec.ExitError](err); ok {
		res.Code = exitErr.ExitCode()

		return res, nil
	}

	// the command itself exited 0; only a child it left behind was cut off
	if errors.Is(err, exec.ErrWaitDelay) {
		return res, nil
	}

	return res, err
}

// Passthrough runs name in dir wired straight to this process's streams. A
// pager, an editor and `gh --web` all want the terminal, not a buffer.
var Passthrough = func(ctx context.Context, dir, name string, args ...string) error {
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Dir = dir
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr

	return cmd.Run()
}

// Pipe runs name with input on its stdin and the terminal on its output: what
// a pager needs.
var Pipe = func(ctx context.Context, dir, input, name string, args ...string) error {
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Dir = dir
	cmd.Stdin = strings.NewReader(input)
	cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr

	return cmd.Run()
}

// LookPath finds name on PATH, as exec.LookPath does.
var LookPath = exec.LookPath

// Has reports whether name is on PATH.
var Has = func(name string) bool {
	_, err := LookPath(name)

	return err == nil
}

// Opener is the OS's "open this thing" command, or "" where there is none.
func Opener() string {
	for _, c := range []string{"open", "xdg-open"} {
		if Has(c) {
			return c
		}
	}

	return ""
}

// Editor is VISUAL, EDITOR, then the OS opener, split on fields since values
// carry arguments ("code -w").
func Editor() []string {
	for _, key := range []string{"VISUAL", "EDITOR"} {
		if v := strings.Fields(os.Getenv(key)); len(v) > 0 {
			return v
		}
	}

	if c := Opener(); c != "" {
		return []string{c}
	}

	return nil
}

// Group runs script under sh -c in dir, in a process group of its own. A
// cancelled ctx kills the group whole, so the script's children die with it.
// waitDelay stops reading a pipe an orphan still holds. The combined output
// goes to out as it comes.
func Group(ctx context.Context, dir, script string, waitDelay time.Duration, out io.Writer) error {
	cmd := exec.CommandContext(ctx, "sh", "-c", script)
	cmd.Dir = dir
	killGroup(cmd)
	cmd.WaitDelay = waitDelay
	cmd.Stdout, cmd.Stderr = out, out

	return cmd.Run()
}
