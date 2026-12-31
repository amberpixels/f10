package stack

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/amberpixels/f10/cli/internal/edition"
	"github.com/amberpixels/f10/cli/internal/facts"
	"github.com/amberpixels/f10/cli/internal/shell"
)

// VerifyLimit bounds one verify command the drive runs itself, and
// VerifyWaitDelay how long its output is read once it was killed.
var (
	VerifyLimit     = 30 * time.Minute
	VerifyWaitDelay = 5 * time.Second
)

// A VerifySpec is the verify the drive can run without a model: the
// frontmatter list, scoped to the branch's diff, or a fixed set of commands.
type VerifySpec struct {
	List []facts.VerifyDecl
	Cmds []string
}

// commands is what verify runs in the checkout at dir: the list cut to the
// diff, every listed command when the diff cannot be read.
func (s VerifySpec) commands(ctx context.Context, dir, main string) []string {
	if s.List == nil {
		return s.Cmds
	}

	pick := s.List
	if _, changed, err := BranchDiff(ctx, dir, main); err == nil {
		run, _ := facts.ScopeVerify(s.List, changed)

		pick = make([]facts.VerifyDecl, 0, len(run))
		for _, p := range run {
			pick = append(pick, p.VerifyDecl)
		}
	}

	cmds := make([]string, 0, len(pick))
	for _, c := range pick {
		cmds = append(cmds, c.Run)
	}

	return cmds
}

// A VerifyRun is verify run once: the first command that failed, with its
// output in log, or "" when every command passed.
type VerifyRun struct {
	Failed, Log string
}

// RunVerify runs each command in dir in order and stops at the first that
// fails. Their output goes to log as they run, each under its command, so a
// slow run can be looked at.
func RunVerify(ctx context.Context, dir string, cmds []string, log string) (VerifyRun, error) {
	if len(cmds) == 0 {
		return VerifyRun{}, nil
	}

	out, err := openLog(log)
	if err != nil {
		return VerifyRun{}, err
	}
	defer out.Close()

	for _, c := range cmds {
		fmt.Fprintf(out, "$ %s\n", c)

		cctx, cancel := context.WithTimeout(ctx, VerifyLimit)
		// the limit kills the whole group, or a hung test would outlive it
		err := shell.Group(cctx, dir, c, VerifyWaitDelay, out)

		timedOut := errors.Is(cctx.Err(), context.DeadlineExceeded)

		cancel()

		if err == nil {
			continue
		}

		if ctx.Err() != nil {
			return VerifyRun{}, ctx.Err()
		}

		if timedOut {
			fmt.Fprintf(out, "\n%s: stopped after %s\n", edition.CLI(), VerifyLimit)
		}

		if err := out.Close(); err != nil {
			return VerifyRun{}, fmt.Errorf("writing the verify log: %w", err)
		}

		return VerifyRun{Failed: c, Log: log}, nil
	}

	return VerifyRun{}, nil
}

func openLog(path string) (*os.File, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		return nil, fmt.Errorf("writing the verify log: %w", err)
	}

	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return nil, fmt.Errorf("writing the verify log: %w", err)
	}

	return f, nil
}
