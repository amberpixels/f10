package forge

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/amberpixels/f10/cli/internal/seam"
	"github.com/amberpixels/f10/cli/internal/shell"
)

// onPath puts a script on PATH under both CLIs' names.
func onPath(t *testing.T, script string) {
	t.Helper()

	bin := t.TempDir()
	for _, name := range []string{"gh", "glab"} {
		if err := os.WriteFile(filepath.Join(bin, name), []byte("#!/bin/sh\n"+script+"\n"), 0o755); err != nil {
			t.Fatal(err)
		}
	}

	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
}

// A query fails fast with no network, and its halves hang on a connection
// the machine's sleep cut, until the deadline kills them.
func TestAReadKilledByItsDeadlineSaysSo(t *testing.T) {
	onPath(t, `if [ ! -e "$0.ran" ]; then : > "$0.ran"; echo 'error connecting to api.github.com' >&2; exit 1; fi
exec sleep 20`)

	for _, name := range []string{"gh", "glab"} {
		ctx, cancel := context.WithTimeout(t.Context(), time.Second)
		_, errs := Host{Name: name, Dir: t.TempDir()}.PullsState(ctx, []int{1, 2})

		cancel()

		for _, n := range []int{1, 2} {
			if err := errs[n]; err == nil || err.Error() != name+" did not answer in time" {
				t.Errorf("%s, request %d: %v", name, n, err)
			}
		}
	}
}

// Every way a command ends without an answer has its own words, whichever
// of a read and a write it was.
func TestACommandWithNoAnswer(t *testing.T) {
	past := func(t *testing.T) context.Context {
		t.Helper()

		ctx, cancel := context.WithDeadline(t.Context(), time.Now().Add(-time.Second))
		t.Cleanup(cancel)

		return ctx
	}
	cancelled := func(t *testing.T) context.Context {
		t.Helper()

		ctx, cancel := context.WithCancel(t.Context())
		cancel()

		return ctx
	}
	alive := func(t *testing.T) context.Context {
		t.Helper()

		return t.Context()
	}
	killed := shell.Result{Code: -1, Stderr: "half a li"}

	for _, c := range []struct {
		name  string
		ctx   func(*testing.T) context.Context
		res   shell.Result
		err   error
		want  string // "" is an answer
		is    error
		ended bool // the process may have sent a write
	}{
		{"deadline", past, killed, nil, "gh did not answer in time", context.DeadlineExceeded, true},
		{"cancel", cancelled, killed, nil, "gh was stopped before it answered", context.Canceled, true},
		{"killed from outside", alive, killed, nil, "gh was ended by the system before it answered", nil, true},
		{
			"deadline before the start", past,
			shell.Result{},
			context.DeadlineExceeded,
			"gh did not answer in time", context.DeadlineExceeded, false,
		},
		{"answered as the deadline passed", past, shell.Result{Stdout: "ok"}, nil, "", nil, false},
		{"its own failure", alive, shell.Result{Code: 1, Stderr: "HTTP 404"}, nil, "gh: HTTP 404", ErrNotFound, false},
		{
			"its own failure as the deadline passed", past,
			shell.Result{Code: 1, Stderr: "HTTP 404"},
			nil,
			"gh: HTTP 404", ErrNotFound, false,
		},
	} {
		t.Run(c.name, func(t *testing.T) {
			seam.Swap(t, &shell.Capture, func(context.Context, string, string, ...string) (shell.Result, error) {
				return c.res, c.err
			})
			seam.Swap(
				t,
				&shell.CaptureInput,
				func(context.Context, string, string, string, ...string) (shell.Result, error) {
					return c.res, c.err
				},
			)

			check := func(what string, err error, want string) {
				t.Helper()

				if want == "" {
					if err != nil {
						t.Errorf("%s = %v, want an answer", what, err)
					}

					return
				}

				if err == nil || err.Error() != want {
					t.Errorf("%s = %v, want %q", what, err, want)
				}

				if c.is != nil && !errors.Is(err, c.is) {
					t.Errorf("%s does not wrap %v", what, c.is)
				}

				if errors.Is(err, ErrTransient) {
					t.Errorf("%s reads as worth a retry", what)
				}
			}

			h := Host{Name: "gh"}
			_, err := h.runOnce(c.ctx(t), "x")
			check("a read", err, c.want)

			want := c.want
			if c.ended {
				want += "; the write may still have reached the host"
			}

			err = h.runInput(c.ctx(t), "body", "x")
			check("a write", err, want)
		})
	}
}

func TestJoinOnce(t *testing.T) {
	t.Parallel()

	slow, limit := errors.New("gh did not answer in time"), &Error{Host: "gh", Stderr: "limit", kind: ErrRateLimited}

	err := JoinOnce(slow, nil, errors.New("gh did not answer in time"), limit, slow)
	if err == nil || err.Error() != "gh did not answer in time\ngh: limit" {
		t.Errorf("joined = %v", err)
	}

	if !errors.Is(err, ErrRateLimited) {
		t.Error("the join hides a rate limit")
	}

	if err := JoinOnce(nil, nil); err != nil {
		t.Errorf("no failure = %v", err)
	}
}
