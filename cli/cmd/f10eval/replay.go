package main

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/amberpixels/f10/cli/internal/storage"
)

// A Replay takes a scenario's fixture from a real repo at the commit before a
// task merged. Merged and PR are what the transcript scan looks for, and never
// reach the run.
type Replay struct {
	Repo     string   `json:"repo"`     // "." for this checkout, else a checkout beside the main one
	Base     string   `json:"base"`     // the commit the run starts from
	Merged   string   `json:"merged"`   // the commit that shipped the task
	PR       int      `json:"pr"`       // its pull request
	Release  string   `json:"release"`  // the f10 version the f10 arm runs, older than the task
	Setup    []string `json:"setup"`    // run in the repo before the sandbox starts
	Retest   string   `json:"retest"`   // reruns one failing Go test, from {test} and {package}
	Readable []string `json:"readable"` // paths under home the run's tools need, relative to it

	source string  // the checkout Repo names
	pin    release // the released f10, set once built
}

func (r Replay) check(s Scenario) error {
	switch {
	case r.Repo == "" || r.Base == "" || r.Merged == "" || r.PR == 0:
		return errors.New("replay: needs repo, base, merged and pr")
	case r.Release == "":
		return errors.New("replay: no release, and this checkout's f10 has docs that describe the replayed task")
	case s.Fixture != "" || s.Change != "" || s.BaseChange != "" || len(s.History) > 0 || len(s.Reviews) > 0:
		return errors.New(
			"replay: beside fixture, change, base_change, history or reviews, which build on a small fixture",
		)
	case len(s.Mutants) > 0:
		return errors.New("replay: beside " + mutantsFile + ", whose mutants edit this checkout's plugin")
	case r.Retest != "" && (!strings.Contains(r.Retest, "{test}") || !strings.Contains(r.Retest, "{package}")):
		return errors.New("replay: retest names no {test} or no {package}")
	}

	return nil
}

// bindReplays resolves each replay's repo and commits, and builds the release
// it pins, so a missing one is refused before any spend.
func bindReplays(ctx context.Context, root string, scenarios []Scenario) error {
	for i, s := range scenarios {
		if s.Replay == nil {
			continue
		}

		r, err := s.Replay.bind(ctx, root)
		if err != nil {
			return fmt.Errorf("%s: %w", s.Name, err)
		}

		cache, err := os.UserCacheDir()
		if err != nil {
			return err
		}

		if r.pin, err = pinRelease(ctx, root, filepath.Join(cache, "f10eval"), r.Release); err != nil {
			return fmt.Errorf("%s: %w", s.Name, err)
		}

		scenarios[i].Replay = &r
	}

	return nil
}

// bind is r with its source found and its commits as full shas, which a fetch
// by commit needs.
func (r Replay) bind(ctx context.Context, root string) (Replay, error) {
	r.source = root

	if r.Repo != "." {
		if r.source = os.Getenv(strings.ToUpper(r.Repo) + "_REPO"); r.source == "" {
			// a worktree sits beside the main checkout, so look from that one
			common := gitOut(ctx, root, "rev-parse", "--path-format=absolute", "--git-common-dir")
			r.source = filepath.Join(filepath.Dir(common), "..", r.Repo)
		}
	}

	for _, c := range []*string{&r.Base, &r.Merged} {
		sha := gitOut(ctx, r.source, "rev-parse", "--verify", "--quiet", *c+"^{commit}")
		if sha == "" {
			return r, fmt.Errorf("replay: no commit %s in %s", *c, r.source)
		}

		*c = sha
	}

	if err := git(ctx, r.source, "merge-base", "--is-ancestor", r.Base, r.Merged).Run(); err != nil {
		return r, fmt.Errorf("replay: base %s is not in the history of merged %s", r.Base, r.Merged)
	}

	return r, nil
}

// checkout builds dir from the base commit and its history alone. The objects
// are fetched and not shared, because a shared store holds the later ones too.
// The overlay stays untracked, so every arm starts on the same commit.
func (r Replay) checkout(ctx context.Context, overlay, dir string, plain bool) error {
	if out, err := exec.CommandContext(ctx, "git", "init", "-q", "-b", "main", dir).CombinedOutput(); err != nil {
		return fmt.Errorf("git init: %w: %s", err, out)
	}

	fetch := []string{"fetch", "-q", "--no-tags", "file://" + r.source, r.Base}
	for tag := range strings.FieldsSeq(gitOut(ctx, r.source, "tag", "--merged", r.Base)) {
		fetch = append(fetch, "refs/tags/"+tag+":refs/tags/"+tag)
	}

	for _, args := range [][]string{
		{"config", "user.email", "eval@f10.invalid"},
		{"config", "user.name", "f10 eval"},
		fetch,
		{"reset", "-q", "--hard", r.Base},
	} {
		if out, err := git(ctx, dir, args...).CombinedOutput(); err != nil {
			return fmt.Errorf("git %s: %w: %s", args[0], err, out)
		}
	}

	// it names the source checkout's path
	if err := os.Remove(filepath.Join(dir, ".git", "FETCH_HEAD")); err != nil {
		return err
	}

	return layOverlay(ctx, overlay, dir, plain)
}

// layOverlay puts the scenario's repo/ over the checkout and excludes it from
// git: f10/ as .f10/, or as CLAUDE.md for a plain arm when the base has none.
func layOverlay(ctx context.Context, overlay, dir string, plain bool) error {
	tmp, err := os.MkdirTemp("", "f10eval-overlay-")
	if err != nil {
		return err
	}

	defer os.RemoveAll(tmp)

	if err := os.CopyFS(tmp, os.DirFS(overlay)); err != nil {
		return err
	}

	if plain {
		if err := plainFixture(tmp); err != nil {
			return err
		}

		if _, err := os.Stat(filepath.Join(dir, "CLAUDE.md")); err == nil {
			_ = os.Remove(filepath.Join(tmp, "CLAUDE.md"))
		}
	} else if err := os.Rename(filepath.Join(tmp, "f10"), storage.InRepo(tmp).Path()); err != nil {
		return err
	}

	entries, err := os.ReadDir(tmp)
	if err != nil {
		return err
	}

	var exclude strings.Builder

	for _, e := range entries {
		if gitOut(ctx, dir, "ls-files", "--", e.Name()) != "" {
			return fmt.Errorf("the base commit already tracks %s, which the scenario's repo/ would cover", e.Name())
		}

		fmt.Fprintf(&exclude, "/%s\n", e.Name())
	}

	if err := copyTree(tmp, dir); err != nil {
		return err
	}

	return os.WriteFile(filepath.Join(dir, ".git", "info", "exclude"), []byte(exclude.String()), 0o600)
}

// prepareTools runs the setup commands outside the sandbox, with the network
// and the run's own caches.
func (r Replay) prepareTools(ctx context.Context, dir string, env []string) error {
	for _, command := range r.Setup {
		cmd := exec.CommandContext(ctx, "sh", "-c", command)
		cmd.Dir, cmd.Env = dir, env

		if out, err := cmd.CombinedOutput(); err != nil {
			return fmt.Errorf("setup %q: %w: %s", command, err, lastLine(string(out)))
		}
	}

	return nil
}

// A release is one f10 version, built once from its tag and kept in the cache.
type release struct{ version, sha, dir string }

func (r release) String() string { return fmt.Sprintf("f10 %s (%.8s)", r.version, r.sha) }

func releaseTag(version string) string { return "f10--v" + version }

// pinRelease exports the plugin the tag's marketplace installs and builds its
// binary as the shim would.
func pinRelease(ctx context.Context, root, cache, version string) (release, error) {
	tag := releaseTag(version)

	r := release{version: version, sha: gitOut(ctx, root, "rev-parse", "--verify", "--quiet", tag+"^{commit}")}
	if r.sha == "" {
		return r, fmt.Errorf("no tag %s in %s: fetch the tags", tag, root)
	}

	r.dir = filepath.Join(cache, r.sha)
	if _, err := os.Stat(r.dir); err == nil {
		return r, r.verify(ctx, r.dir)
	}

	if err := os.MkdirAll(cache, 0o750); err != nil {
		return r, err
	}

	tmp, err := os.MkdirTemp(cache, ".build-")
	if err != nil {
		return r, err
	}

	defer os.RemoveAll(tmp)

	src, out := filepath.Join(tmp, "src"), filepath.Join(tmp, "out")
	if err := exportTree(ctx, root, r.sha, src); err != nil {
		return r, err
	}

	if err := copyTree(filepath.Join(src, filepath.FromSlash(distDir)), filepath.Join(out, "plugin")); err != nil {
		return r, fmt.Errorf("%s holds no %s: %w", tag, distDir, err)
	}

	//nolint:gosec // a version from a scenario, checked against the tag above
	cmd := exec.CommandContext(ctx, "go", "build", "-ldflags", "-X main.stampedVersion="+version,
		"-o", filepath.Join(out, "f10"), "./cmd/f10")
	cmd.Dir = filepath.Join(src, "cli")

	if b, err := cmd.CombinedOutput(); err != nil {
		return r, fmt.Errorf("building %s: %w: %s", tag, err, lastLine(string(b)))
	}

	if err := r.verify(ctx, out); err != nil {
		return r, err
	}

	// moved in whole, so an interrupted build is never taken for a finished one
	return r, os.Rename(out, r.dir)
}

func (r release) verify(ctx context.Context, dir string) error {
	bin := filepath.Join(dir, "f10")

	out, err := exec.CommandContext(ctx, bin, "--version").Output()
	if err != nil {
		return fmt.Errorf("running the pinned f10 %s: %w", r.version, err)
	}

	if !regexp.MustCompile(`\b` + regexp.QuoteMeta(r.version) + `\b`).Match(out) {
		return fmt.Errorf("the pinned f10 prints %q, want version %s", strings.TrimSpace(string(out)), r.version)
	}

	return nil
}

func exportTree(ctx context.Context, repo, sha, dst string) error {
	if err := os.MkdirAll(dst, 0o750); err != nil {
		return err
	}

	tarball := dst + ".tar"
	if out, err := git(ctx, repo, "archive", "-o", tarball, sha).CombinedOutput(); err != nil {
		return fmt.Errorf("git archive: %w: %s", err, out)
	}

	defer os.Remove(tarball)

	if out, err := exec.CommandContext(ctx, "tar", "-xf", tarball, "-C", dst).CombinedOutput(); err != nil {
		return fmt.Errorf("tar: %w: %s", err, out)
	}

	return nil
}

// shimWrapper pins the binary in the plugin's own bin/f10. F10_SHIM_BIN in the
// run's environment would also take over a replayed f10 checkout's bin/f10.
const shimWrapper = `#!/bin/sh
F10_SHIM_BIN='%s' exec "$(dirname "$0")/f10-shim" "$@"
`

// install copies the release under tmp, since the sandbox blocks the cache,
// and returns the plugin's dir.
func (r release) install(tmp string) (string, error) {
	plugin, bin := filepath.Join(tmp, "plugin"), filepath.Join(tmp, "f10-"+r.version)

	if err := errors.Join(copyTree(filepath.Join(r.dir, "plugin"), plugin),
		copyFile(filepath.Join(r.dir, "f10"), bin)); err != nil {
		return "", err
	}

	shim := filepath.Join(plugin, "bin", "f10")
	if err := os.Rename(shim, shim+"-shim"); err != nil {
		return "", err
	}

	//nolint:gosec // a script the run executes
	return plugin, os.WriteFile(shim, fmt.Appendf(nil, shimWrapper, bin), 0o755)
}

// startCommit is the commit the run began on: a replay's base, else the
// fixture's initial commit.
func (s Scenario) startCommit(ctx context.Context, dir string) string {
	if s.Replay != nil {
		return s.Replay.Base
	}

	root, _, _ := strings.Cut(gitOut(ctx, dir, "rev-list", "--max-parents=0", "HEAD"), "\n")

	return root
}

// copyWorking copies a replay's tree without what git ignores, where installed
// tools and packages live, but with .f10/.
func copyWorking(ctx context.Context, repo, dst string) error {
	out, err := git(ctx, repo, "ls-files", "-z", "--cached", "--others", "--exclude-standard").Output()
	if err != nil {
		return fmt.Errorf("git ls-files: %w", err)
	}

	for name := range strings.SplitSeq(strings.TrimSuffix(string(out), "\x00"), "\x00") {
		src, to := filepath.Join(repo, name), filepath.Join(dst, name)

		info, err := os.Lstat(src)
		if errors.Is(err, fs.ErrNotExist) { // deleted by the run
			continue
		} else if err != nil {
			return err
		}

		if err := os.MkdirAll(filepath.Dir(to), 0o750); err != nil {
			return err
		}

		if info.Mode()&fs.ModeSymlink != 0 {
			link, err := os.Readlink(src)
			if err != nil {
				return err
			}

			err = os.Symlink(link, to)
			if err != nil {
				return err
			}
		} else if info.Mode().IsRegular() {
			if err := copyFile(src, to); err != nil {
				return err
			}
		}
	}

	state := storage.InRepo(repo).Path()
	if _, err := os.Stat(state); err != nil {
		return nil // a plain arm has none
	}

	return copyTree(state, storage.InRepo(dst).Path())
}
