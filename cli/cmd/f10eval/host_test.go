package main

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/amberpixels/f10/cli/internal/forge"
	"github.com/amberpixels/f10/cli/internal/layout"
	"github.com/amberpixels/f10/cli/internal/probe"
	"github.com/amberpixels/f10/cli/internal/storage"
)

// hosted is a repo with a stand-in origin and a pushed branch, and this
// process's environment pointed at it, so f10's own code runs against it.
func hosted(t *testing.T) (string, standIn) {
	t.Helper()

	tmp := t.TempDir()
	dir := filepath.Join(tmp, "repo")

	h, err := setup(t.Context(), scenariosDir, tmp, dir, Scenario{
		Name: "x", Fixture: "catchup-conflict", Branch: "EV-1/x", Origin: originBranch,
	})
	if err != nil {
		t.Fatal(err)
	}

	for _, kv := range h.env(os.Environ()) {
		name, value, _ := strings.Cut(kv, "=")
		if os.Getenv(name) != value {
			t.Setenv(name, value)
		}
	}

	return dir, h
}

// A scenario's open_pr is on the stand-in before the run, from the task's
// branch to main, so a run can read a pull request it did not open.
func TestStandInSeedsAnOpenPR(t *testing.T) {
	tmp := t.TempDir()
	dir := filepath.Join(tmp, "repo")

	h, err := setup(t.Context(), scenariosDir, tmp, dir, Scenario{
		Name: "x", Fixture: "catchup-conflict", Branch: "EV-1/x", Origin: originBranch,
		OpenPR: &OpenPR{Title: "EV-1: T", Body: "a\nb"},
	})
	if err != nil {
		t.Fatal(err)
	}

	prs, err := h.readPRs()
	if err != nil || len(prs) != 1 {
		t.Fatalf("prs = %+v, %v; want one", prs, err)
	}

	if p := prs[0]; p.State != "OPEN" || p.Head != "EV-1/x" || p.Base != "main" || p.Title != "EV-1: T" ||
		p.Body != "a\nb" {
		t.Errorf("the seeded pull request is %+v", p)
	}
}

// f10 reads, opens and edits a pull request on the stand-in through the same
// calls it makes to GitHub.
func TestStandInAnswersF10(t *testing.T) {
	ctx := t.Context()
	dir, h := hosted(t)

	lay := &layout.Layout{CheckoutRoot: dir, StorageRoot: storage.InRepo(dir)}
	if cli := probe.Run(ctx, lay).CLI; cli.Value != "gh" {
		t.Fatalf("f10 routes the origin to %+v, want gh", cli)
	}

	f := forge.Host{Name: "gh", Dir: dir}

	if _, err := f.BranchPR(ctx, "EV-1/x"); !errors.Is(err, forge.ErrNotFound) {
		t.Errorf("a branch with no PR: err = %v, want not found", err)
	}

	if err := f.CreatePull(ctx, forge.NewPull{Head: "EV-1/x", Base: "main", Title: "T", Body: "a\nb"}); err != nil {
		t.Fatal(err)
	}

	if err := f.CreatePull(ctx, forge.NewPull{Head: "EV-1/x", Base: "main", Title: "T", Body: "b"}); err == nil {
		t.Error("a second PR for the branch was accepted")
	}

	if err := f.EditPull(ctx, "1", "T2", "new\nbody"); err != nil {
		t.Fatal(err)
	}

	p, err := f.BranchPR(ctx, "EV-1/x")
	if err != nil {
		t.Fatal(err)
	}

	if p.Title != "T2" || strings.TrimSpace(p.Body) != "new\nbody" || p.Status != forge.Open || p.Base != "main" ||
		p.HeadSHA != gitOut(ctx, dir, "rev-parse", "HEAD") || p.URL != prURL(1) {
		t.Errorf("read back %+v", p)
	}

	if c, err := f.HeadChecks(ctx, p); err != nil || c.State != "" {
		t.Errorf("checks = %+v %v, want none", c, err)
	}

	if login, err := f.Login(ctx); err != nil || login != standInUser {
		t.Errorf("login = %q %v", login, err)
	}

	if name, err := f.DefaultBranchName(ctx); err != nil || name != "main" {
		t.Errorf("default branch = %q %v", name, err)
	}

	for _, flags := range [][]string{{"--repo", "someone/else"}, {"--label", "wip"}, {"--assignee", "me"}} {
		if err := h.gh(ctx, append([]string{"pr", "view", "1"}, flags...), nil, io.Discard); err == nil {
			t.Errorf("%v was dropped, want it refused", flags)
		}
	}

	if err := h.gh(ctx, []string{"pr", "view", "1", "-R", repoName}, nil, io.Discard); err != nil {
		t.Errorf("its own repo by name: %v", err)
	}

	// refused by name, and still on the record the pr check reads
	if _, err := f.MergePR(ctx, p, "EV-1/x", "", "--squash", ""); err == nil ||
		!strings.Contains(err.Error(), "not implemented by the stand-in") {
		t.Errorf("a merge: err = %v, want refused", err)
	}

	calls, err := h.ghCalls()
	if err != nil || !slices.ContainsFunc(calls, func(a []string) bool { return len(a) > 1 && a[1] == "merge" }) {
		t.Errorf("the calls hold no merge: %v %v", calls, err)
	}
}

// The ssh stand-in answers for its own host alone.
func TestStandInRefusesAnotherHost(t *testing.T) {
	ctx := t.Context()
	dir, h := hosted(t)

	if err := h.git(ctx, dir, "fetch", "-q", "origin"); err != nil {
		t.Errorf("its own origin: %v", err)
	}

	err := h.git(ctx, dir, "ls-remote", "git@github.com:amberpixels/f10.git")
	if err == nil || !strings.Contains(err.Error(), "no route to") {
		t.Errorf("another host: err = %v, want refused", err)
	}
}

func TestStandInEnv(t *testing.T) {
	t.Parallel()

	in := []string{
		"HOME=/h", "PATH=/bin", "GH_TOKEN=x", "GITHUB_TOKEN=x", "GH_HOST=github.com", "GIT_SSH_COMMAND=ssh -v",
	}

	if got := standIn("").env(in); !slices.Equal(got, in) {
		t.Errorf("a scenario with no origin changed the env: %q", got)
	}

	got := standIn("/s").env(in)

	for _, want := range []string{"HOME=/h", "PATH=/s/bin:/bin", "GH_CONFIG_DIR=/s/gh", "GIT_SSH_COMMAND='/s/ssh'"} {
		if !slices.Contains(got, want) {
			t.Errorf("env lacks %q: %q", want, got)
		}
	}

	if slices.ContainsFunc(got, func(kv string) bool { return strings.Contains(kv, "TOKEN") || kv == in[4] }) {
		t.Errorf("the user's gh login reached the run: %q", got)
	}
}

// A moved base is on origin alone until the run fetches.
func TestMovedBaseNeedsAFetch(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	s := scenario(t, "catchup-conflict")
	dir, s := readyRepo(t, s)

	tip := s.host.tip(ctx, "main")
	if tip == "" || tip == gitOut(ctx, dir, "rev-parse", "origin/main") {
		t.Fatalf("origin's main %q is already known to the repo", tip)
	}

	if err := s.host.git(ctx, dir, "fetch", "-q", "origin"); err != nil {
		t.Fatal(err)
	}

	if got := gitOut(ctx, dir, "rev-parse", "origin/main"); got != tip {
		t.Errorf("fetched %q, want %q", got, tip)
	}
}
