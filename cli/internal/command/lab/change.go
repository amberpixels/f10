package lab

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/amberpixels/f10/cli/internal/fsx"
	"github.com/amberpixels/f10/cli/internal/gitx"
	"github.com/amberpixels/f10/cli/internal/hostops"
	"github.com/amberpixels/f10/cli/internal/lab"
	"github.com/amberpixels/f10/cli/internal/reviews"
	"github.com/amberpixels/f10/cli/internal/stack"
	"github.com/amberpixels/f10/cli/internal/target"
	"github.com/amberpixels/f10/cli/internal/worktree"
)

// changeSource is a task's or a PR's change, resolved the way `f10 pr base`
// resolves it: the branch's work since it left its base, read from its
// worktree when one is checked out, so uncommitted work shows too.
func changeSource(ctx context.Context, t *target.Target, token, configDir string, warn io.Writer) (lab.Source, error) {
	s, err := reviews.ResolvePRSubject(ctx, t, token)
	if err != nil {
		return nil, err
	}

	if s.LookupErr != nil {
		_, _ = fmt.Fprintf(warn, "lab: no PR read (%v), so the base is the recorded or default branch\n", s.LookupErr)
	}

	base, err := s.Base(ctx, warn)
	if err != nil {
		return nil, err
	}

	dir := cmp.Or(s.Path, s.Main)

	head, err := headCommit(ctx, dir, s.HeadRef(), s.HeadSHA, s.Number)
	if err != nil {
		return nil, err
	}

	// the fork point, not the base's tip: a worktree's uncommitted files
	// cannot be merged into a tree, and the branch's own work is what a run left
	before, err := stack.ForkPoint(ctx, dir, head, base)
	if err != nil {
		return nil, err
	}

	after := lab.Tree{Commit: head}
	if s.Path != "" {
		after = lab.Tree{Dir: s.Path}
	}

	c := lab.GitChange{Repo: dir, Before: before, After: after}

	id := "pr-" + strconv.Itoa(s.Number)
	if s.Task != nil {
		id = s.Task.Label()
	}

	summary := map[string]string{"branch": s.Branch, "base": base, "fork_point": before}
	title := id

	if s.Number > 0 {
		if h, err := hostops.HostOf(t); err == nil {
			if p, err := h.PR(ctx, strconv.Itoa(s.Number)); err == nil {
				summary["pr"] = p.URL
				title = p.Title
				if !strings.HasPrefix(p.Title, id) {
					title = id + ": " + p.Title
				}
			}
		}
	}

	raw, err := json.Marshal(summary)
	if err != nil {
		return nil, err
	}

	c.Info = lab.RunInfo{ID: id, Title: title, Summary: raw}

	// a finished task's worktree is gone, and its session logs still sit
	// under the path it had
	cwd := cmp.Or(s.Path, worktree.SiblingPath(s.Main, s.Branch))
	sessions := lab.SessionDir(configDir, cwd)

	switch c.Sessions = lab.Sessions(sessions); {
	case len(c.Sessions) > 0:
	case fsx.Exists(sessions):
		c.Info.Note = "no transcript: no session log in " + sessions
	default:
		c.Info.Note = "no transcript: no Claude Code session on this machine worked in " + cwd
	}

	if s.Task != nil {
		plan := t.Layout.StorageRoot.Plan(s.Task.Head().ID)
		if body, err := os.ReadFile(plan); err == nil {
			c.Inputs = []lab.Input{{Name: filepath.Base(plan), Text: string(body)}}
		}
	}

	return lab.GitSource(c), nil
}

// headCommit is the branch's head commit. A head ref that is not here (a
// fork's, one never fetched, or a finished task's pruned branch) is read at
// the request's head sha when git has it, and refused with the fetch to run
// when it does not, because lab writes nothing.
func headCommit(ctx context.Context, dir, ref, requestHead string, number int) (string, error) {
	if sha := stack.RefSHA(ctx, dir, ref); sha != "" {
		return sha, nil
	}

	if requestHead != "" {
		if _, err := gitx.Exec(ctx, dir, "cat-file", "-e", requestHead+"^{commit}"); err == nil {
			return requestHead, nil
		}
	}

	if number == 0 {
		return "", fmt.Errorf("%s is not in this repository and no PR names its head", ref)
	}

	n := strconv.Itoa(number)

	return "", errors.New("#" + n + "'s head is not in this repository: run `git fetch origin pull/" + n +
		"/head` and open it again")
}
