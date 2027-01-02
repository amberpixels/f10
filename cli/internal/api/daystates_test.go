package api

import (
	"context"
	"errors"
	"testing"

	"github.com/amberpixels/f10/cli/internal/forge"
	"github.com/amberpixels/f10/cli/internal/probe"
	"github.com/amberpixels/f10/cli/internal/seam"
	"github.com/amberpixels/f10/cli/internal/shell"
	"github.com/amberpixels/f10/cli/internal/target"
)

// One query that failed is one failure, however many requests it named, and
// says what was being read.
func TestDayStatesSaysAFailureOnce(t *testing.T) {
	tgt := &target.Target{Dir: t.TempDir(), Probes: &probe.Probes{CLI: probe.Signal{Value: "gh"}}}

	for _, c := range []struct {
		res     shell.Result
		want    string
		limited bool
	}{
		{shell.Result{Code: -1}, "reading pull requests: gh was ended by the system before it answered", false},
		{
			shell.Result{Code: 1, Stderr: "API rate limit exceeded"},
			"reading pull requests: gh: API rate limit exceeded", true,
		},
	} {
		seam.Swap(t, &shell.Capture, func(context.Context, string, string, ...string) (shell.Result, error) {
			return c.res, nil
		})

		_, err := dayStates(t.Context(), tgt, []int{1, 2, 3, 4})
		if err == nil || err.Error() != c.want {
			t.Errorf("err = %v, want %q", err, c.want)
		}

		if errors.Is(err, forge.ErrRateLimited) != c.limited {
			t.Errorf("%v: rate limited = %v, want %v", err, !c.limited, c.limited)
		}
	}
}
