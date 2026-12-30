package trace

import (
	"context"
	"fmt"
	"io"
	"os"
	"slices"
	"strconv"
	"strings"

	"github.com/amberpixels/f10/cli/internal/findings"
	"github.com/amberpixels/f10/cli/internal/fsx"
	"github.com/amberpixels/f10/cli/internal/gitx"
	"github.com/amberpixels/f10/cli/internal/reviews"
	"github.com/amberpixels/f10/cli/internal/target"
	"github.com/amberpixels/f10/cli/internal/trace"
	"github.com/amberpixels/f10/cli/internal/ui"
)

const resolveStep = "resolve"

// recordFixes writes the commit just made under each finding it fixed, and
// pins it, so a squash or a rebase cannot take the fix's diff away. The
// commit stands whatever happens here, so a failure is only a warning.
func recordFixes(ctx context.Context, t *target.Target, task, step string, round int, warn io.Writer) {
	key, err := reviews.ReviewsKey(ctx, t, task)
	if err != nil {
		return
	}

	rounds := unrecordedRounds(findings.Series(t.Layout.StorageRoot.Reviews(key)))
	if !slices.ContainsFunc(rounds, func(r openRound) bool { return len(r.fixes) > 0 }) {
		return
	}

	if err := recordIn(ctx, t.Dir, step, round, rounds); err != nil {
		ui.Warnf(warn, "the commit is made, but the findings it fixed do not name it: %v", err)
	}
}

// An openRound is a round's file with the fixes that name no commit yet.
type openRound struct {
	path  string
	text  string
	file  *findings.File
	fixes []int
}

func unrecordedRounds(paths []string) []openRound {
	var out []openRound

	for _, path := range paths {
		raw, err := os.ReadFile(path)
		if err != nil {
			continue
		}

		if f, err := findings.Parse(string(raw)); err == nil {
			out = append(out, openRound{path: path, text: string(raw), file: f, fixes: f.Unrecorded()})
		}
	}

	return out
}

func recordIn(ctx context.Context, dir, step string, round int, rounds []openRound) error {
	line, err := gitx.Exec(ctx, dir, "rev-list", "--parents", "-n", "1", "HEAD")
	if err != nil {
		return err
	}

	// a merge brings the base in, and fixes nothing
	shas := strings.Fields(line)
	if len(shas) == 0 || len(shas) > 2 {
		return nil
	}

	names, err := gitx.Exec(
		ctx,
		dir,
		"diff-tree",
		"--root",
		"--no-commit-id",
		"--name-only",
		"--no-renames",
		"-r",
		"-z",
		"HEAD",
	)
	if err != nil {
		return err
	}

	left, err := gitx.Exec(ctx, dir, "status", "--porcelain", "--untracked-files=no")
	if err != nil {
		return err
	}

	touched := strings.Split(names, "\x00")
	kept := false

	for _, r := range rounds {
		// a resolve commit holds the fixes of the round it settled. Those of
		// another round only when nothing else can have taken them
		own := step == resolveStep && r.file.Round == strconv.Itoa(round)
		if !own && !waited(ctx, dir, shas[1:], r.file, rounds) {
			continue
		}

		fixes := slices.DeleteFunc(slices.Clone(r.fixes), func(i int) bool {
			fd := r.file.Findings[i]
			// with nothing left in the tree, a fix that waited there is in this
			// commit, whichever file it changed
			if left == "" && (own || fd.Waiting || strings.HasSuffix(r.file.Reviewed, " dirty")) {
				return false
			}

			return !slices.ContainsFunc(fd.Paths(), func(p string) bool { return slices.Contains(touched, p) })
		})
		if len(fixes) == 0 {
			continue
		}

		if !kept {
			if err := gitx.Keep(ctx, dir, shas[0]); err != nil {
				return err
			}

			kept = true
		}

		if err := rewrite(r.path, findings.WithCommit(r.text, fixes, shas[0])); err != nil {
			return err
		}
	}

	return nil
}

// waited reports that the round's fixes can still have been in the tree when
// this commit was made: each commit since the review names a finding, or was
// made here by another step, which passed the fixes over. A commit made by
// hand may hold them, and naming this one then would be wrong.
func waited(ctx context.Context, dir string, parent []string, f *findings.File, rounds []openRound) bool {
	reviewed, _, _ := strings.Cut(f.Reviewed, " ")
	if len(parent) == 0 || reviewed == "" {
		return false
	}

	// the branch's own line, or a merged base would count as work by hand
	out, err := gitx.Exec(
		ctx,
		dir,
		"log",
		"--first-parent",
		"--no-merges",
		"--format=%H%x00%B%x01",
		reviewed+".."+parent[0],
	)
	if err != nil {
		return false
	}

	for entry := range strings.SplitSeq(out, "\x01") {
		sha, message, _ := strings.Cut(strings.TrimSpace(entry), "\x00")
		if sha == "" {
			continue
		}

		if step := trace.Parse(message).Step; step != "" && step != resolveStep {
			continue
		}

		if !slices.ContainsFunc(rounds, func(r openRound) bool {
			return slices.ContainsFunc(r.file.Findings, func(fd findings.Finding) bool {
				return gitx.SameCommit(fd.Commit, sha)
			})
		}) {
			return false
		}
	}

	return true
}

// rewrite keeps the file's time, which says when the round was settled: the
// status compares it with lore's to pick the newer source.
func rewrite(path, text string) error {
	info, err := os.Stat(path)
	if err != nil {
		return err
	}

	if err := fsx.WriteFile(path, []byte(text), info.Mode().Perm()); err != nil {
		return err
	}

	if err := os.Chtimes(path, info.ModTime(), info.ModTime()); err != nil {
		return fmt.Errorf("keeping the time of %s: %w", path, err)
	}

	return nil
}
