package main

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/amberpixels/f10/cli/internal/lab"
)

// The run folder sits beside its report and keeps what the run saw, did and
// left. docs/evals.md owns the layout, and lab owns reading it.
const (
	transcriptFile = lab.TranscriptFile
	timesFile      = lab.TimesFile
	diffFile       = lab.DiffFile
	beforeDir      = lab.BeforeDir
	afterDir       = lab.AfterDir
	inputsDir      = lab.InputsDir
	gitStateDir    = "git"
	hostDir        = "host"
)

// A transcript is the stream as claude printed it, every turn of a run.
// Beside it goes each line's arrival in milliseconds since the first turn,
// because stream-json lines carry no time.
type transcript struct {
	mu    sync.Mutex
	lines *bufio.Writer
	times *bufio.Writer
	files []*os.File
	start time.Time
	err   error
}

func openTranscript(dir string) (*transcript, error) {
	t := &transcript{start: time.Now()}

	for _, name := range []string{transcriptFile, timesFile} {
		f, err := os.Create(filepath.Join(dir, name))
		if err != nil {
			_ = t.close()

			return nil, err
		}

		t.files = append(t.files, f)
	}

	t.lines, t.times = bufio.NewWriter(t.files[0]), bufio.NewWriter(t.files[1])

	return t, nil
}

// begin starts the clock, as the first turn starts, so setup time stays
// out of every line's arrival.
func (t *transcript) begin() {
	if t == nil {
		return
	}

	t.mu.Lock()
	defer t.mu.Unlock()

	t.start = time.Now()
}

// write keeps one line. A nil transcript keeps nothing, for a run with no
// folder. The first error sticks and close reports it.
func (t *transcript) write(line []byte) {
	if t == nil {
		return
	}

	t.mu.Lock()
	defer t.mu.Unlock()

	if t.err != nil {
		return
	}

	ms := time.Since(t.start).Milliseconds()

	if _, err := t.lines.Write(append(line, '\n')); err != nil {
		t.err = err
	} else if _, err := fmt.Fprintln(t.times, ms); err != nil {
		t.err = err
	}
}

func (t *transcript) close() error {
	if t == nil {
		return nil
	}

	t.mu.Lock()
	defer t.mu.Unlock()

	errs := []error{t.err}

	for _, w := range []*bufio.Writer{t.lines, t.times} {
		if w != nil {
			errs = append(errs, w.Flush())
		}
	}

	for _, f := range t.files {
		errs = append(errs, f.Close())
	}

	return errors.Join(errs...)
}

// A runFolder is one run's folder while the run fills it.
type runFolder struct {
	dir string
	tr  *transcript
}

// openRunFolder starts the folder afresh, since a folder left from an
// earlier run belongs to a report this run replaces.
func openRunFolder(dir string) (*runFolder, error) {
	if err := os.RemoveAll(dir); err != nil {
		return nil, err
	}

	if err := os.MkdirAll(dir, 0o750); err != nil {
		return nil, err
	}

	tr, err := openTranscript(dir)
	if err != nil {
		return nil, err
	}

	return &runFolder{dir: dir, tr: tr}, nil
}

// inputs copies what the scenario gave the run, and the scenario file with
// the accept commands it never saw.
func (f *runFolder) inputs(scenarioDir, fixtureRepo, task string) error {
	in := filepath.Join(f.dir, inputsDir)
	if err := os.MkdirAll(in, 0o750); err != nil {
		return err
	}

	for src, dst := range map[string]string{
		filepath.Join(scenarioDir, "scenario.json"):                     "scenario.json",
		filepath.Join(fixtureRepo, "tasks", task+".md"):                 "task.md",
		filepath.Join(fixtureRepo, "f10", "instructions", "project.md"): "project.md",
	} {
		if err := copyFile(src, filepath.Join(in, dst)); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
	}

	return nil
}

func (f *runFolder) before(ctx context.Context, repo string, s Scenario) error {
	return f.tree(ctx, repo, beforeDir, s)
}

func (f *runFolder) tree(ctx context.Context, repo, name string, s Scenario) error {
	if s.Replay != nil {
		return copyWorking(ctx, repo, filepath.Join(f.dir, name))
	}

	return copyTree(repo, filepath.Join(f.dir, name))
}

// after keeps the repo as the run left it and its diff from the commit it
// started on, untracked files included. .f10/ stays out of the diff, as prepare
// excluded it, and is in after/.
func (f *runFolder) after(ctx context.Context, repo string, s Scenario) error {
	if err := f.tree(ctx, repo, afterDir, s); err != nil {
		return err
	}

	patch, err := runPatch(ctx, repo, s.startCommit(ctx, repo))
	if err != nil {
		return err
	}

	if err := os.WriteFile(filepath.Join(f.dir, diffFile), patch, 0o600); err != nil {
		return err
	}

	return errors.Join(f.gitState(ctx, repo), f.hostState(ctx, s.host))
}

// gitState keeps what after/ lacks without its .git: every ref and HEAD as a
// bundle, the status, and the operation in progress. A check changed later
// grades this run from them, with no new spend.
func (f *runFolder) gitState(ctx context.Context, repo string) error {
	dir := filepath.Join(f.dir, gitStateDir)
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return err
	}

	bundle, err := filepath.Abs(filepath.Join(dir, "repo.bundle"))
	if err != nil {
		return err
	}

	if out, err := git(ctx, repo, "bundle", "create", "-q", bundle, "HEAD", "--all").CombinedOutput(); err != nil {
		return fmt.Errorf("git bundle: %w: %s", err, out)
	}

	status, err := git(ctx, repo, "status", "--porcelain", "--branch").Output()
	if err != nil {
		return fmt.Errorf("git status: %w", err)
	}

	return errors.Join(
		os.WriteFile(filepath.Join(dir, "status"), status, 0o600),
		os.WriteFile(filepath.Join(dir, "operation"), []byte(operationIn(ctx, repo)+"\n"), 0o600),
	)
}

// hostState keeps the stand-in's pull requests, calls and refs, which live
// outside the repo.
func (f *runFolder) hostState(ctx context.Context, host standIn) error {
	if host == "" {
		return nil
	}

	dir := filepath.Join(f.dir, hostDir)
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return err
	}

	for _, src := range []string{host.prs(), host.calls(), host.refsBefore()} {
		if err := copyFile(src, filepath.Join(dir, filepath.Base(src))); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
	}

	refs, err := host.refs(ctx)
	if err != nil {
		return err
	}

	return os.WriteFile(filepath.Join(dir, "refs-after"), []byte(refs), 0o600)
}

// runPatch diffs the repo from the start commit, untracked files included.
// Marking them takes an index, so a copy of it is used and a -keep repo is
// left as the run left it. The user's global git config is ignored, so the
// patch has one format whoever runs the eval.
func runPatch(ctx context.Context, repo, start string) ([]byte, error) {
	index, err := os.CreateTemp("", "f10eval-index-")
	if err != nil {
		return nil, err
	}

	_ = index.Close()
	defer os.Remove(index.Name())

	if err := copyFile(
		filepath.Join(repo, ".git", "index"),
		index.Name(),
	); err != nil &&
		!errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}

	env := append(
		os.Environ(),
		"GIT_INDEX_FILE="+index.Name(),
		"GIT_CONFIG_GLOBAL="+os.DevNull,
		"GIT_CONFIG_NOSYSTEM=1",
	)

	run := func(args ...string) ([]byte, error) {
		cmd := git(ctx, repo, args...)
		cmd.Env = env

		out, err := cmd.Output()
		if err != nil {
			return nil, fmt.Errorf("git %s: %w", args[0], err)
		}

		return out, nil
	}

	if _, err := run("add", "-A", "--intent-to-add"); err != nil {
		return nil, err
	}

	if start == "" {
		return nil, errors.New("the run's repo has no initial commit")
	}

	return run("diff", "--binary", "--no-ext-diff", "--no-color", "--no-textconv", "--no-relative",
		"--src-prefix=a/", "--dst-prefix=b/", start)
}

func (f *runFolder) close() error {
	if f == nil {
		return nil
	}

	return f.tr.close()
}

// copyTree copies src to dst without .git. A symlink is copied as a link,
// never followed out of the repo.
func copyTree(src, dst string) error {
	return filepath.WalkDir(src, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}

		rel, err := filepath.Rel(src, path)
		if err != nil {
			return err
		}

		if d.IsDir() && d.Name() == ".git" {
			return filepath.SkipDir
		}

		target := filepath.Join(dst, rel)

		switch {
		case d.IsDir():
			return os.MkdirAll(target, 0o750)
		case d.Type()&fs.ModeSymlink != 0:
			link, err := os.Readlink(path)
			if err != nil {
				return err
			}

			return os.Symlink(link, target) //nolint:gosec // writes the link itself, never follows it
		case d.Type().IsRegular():
			return copyFile(path, target)
		}

		return nil
	})
}

func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()

	info, err := in.Stat()
	if err != nil {
		return err
	}

	out, err := os.OpenFile(dst, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, info.Mode().Perm())
	if err != nil {
		return err
	}

	_, err = io.Copy(out, in)

	return errors.Join(err, out.Close())
}

// readTranscript is a run folder's events, each with its arrival in
// milliseconds. A line that is no event is skipped.
func readTranscript(dir string) ([]event, []int64, error) {
	lines, err := lab.ReadTranscript(dir)
	if err != nil {
		return nil, nil, err
	}

	var (
		events []event
		at     []int64
	)

	for _, l := range lines {
		var e event
		if l.Text == "" || json.Unmarshal([]byte(l.Text), &e) != nil {
			continue
		}

		events, at = append(events, e), append(at, l.AtMS)
	}

	return events, at, nil
}
