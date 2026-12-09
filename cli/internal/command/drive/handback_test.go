package drive

import (
	"path/filepath"
	"testing"

	"github.com/amberpixels/f10/cli/internal/branchmeta"
	"github.com/amberpixels/f10/cli/internal/facts"
	"github.com/amberpixels/f10/cli/internal/layout"
	"github.com/amberpixels/f10/cli/internal/runplan"
	"github.com/amberpixels/f10/cli/internal/target"
	"github.com/amberpixels/f10/cli/internal/testkit"
)

// Only a task's own linked worktree hands its task back, named bare or by
// its own id; the main checkout, or another task's id, resumes a batch.
func TestHandBackTask(t *testing.T) {
	main := filepath.Join(t.TempDir(), "repo")
	testkit.InitRepo(t, main, "main")
	testkit.Git(t, main, "commit", "-q", "--allow-empty", "-m", "first")

	wt := filepath.Join(t.TempDir(), "repo.FT-5")
	testkit.Git(t, main, "worktree", "add", "-q", "-b", "FT-5/resume", wt)

	at := func(dir string) *target.Target {
		return &target.Target{
			Dir:       dir,
			Layout:    &layout.Layout{MainRoot: main, CheckoutRoot: dir},
			Effective: &facts.Effective{IDPrefix: "FT"},
		}
	}

	cases := []struct {
		dir, token, want string
	}{
		{wt, "", "FT-5"},
		{wt, "FT-5", "FT-5"},
		{wt, "FT-6", ""},
		{main, "", ""},
	}

	for _, c := range cases {
		id, _, err := handBackTask(t.Context(), at(c.dir), c.token)
		if err != nil || id != c.want {
			t.Errorf("%s, token %q: %q, %v; want %q", filepath.Base(c.dir), c.token, id, err, c.want)
		}
	}
}

// A hand-back records the flow it runs on the branch and drops the skill an
// earlier batch saw done on another flow; a refused batch puts both back.
func TestReflowRecordsTheFlowAndForgetsTheLastSkill(t *testing.T) {
	main := filepath.Join(t.TempDir(), "repo")
	testkit.InitRepo(t, main, "FT-5/resume")
	testkit.Git(t, main, "commit", "-q", "--allow-empty", "-m", "first")

	ctx := t.Context()
	for k, v := range map[branchmeta.Key]string{branchmeta.Flow: "local", branchmeta.Drive: "ship"} {
		if err := branchmeta.Set(ctx, main, "FT-5/resume", k, v); err != nil {
			t.Fatal(err)
		}
	}

	undo, err := reflow(ctx, main, "FT-5/resume", runplan.ShipFlow{})
	if err != nil {
		t.Fatal(err)
	}

	read := func(k branchmeta.Key) string { return branchmeta.Out(ctx, main, "FT-5/resume", k) }

	flow, last := read(branchmeta.Flow), read(branchmeta.Drive)
	if flow != "default" || last != "" {
		t.Errorf("after reflow: flow %q, drive %q; want default and none", flow, last)
	}

	if err := undo(ctx); err != nil {
		t.Fatal(err)
	}

	flow, last = read(branchmeta.Flow), read(branchmeta.Drive)
	if flow != "local" || last != "ship" {
		t.Errorf("after undo: flow %q, drive %q; want local and ship", flow, last)
	}
}
