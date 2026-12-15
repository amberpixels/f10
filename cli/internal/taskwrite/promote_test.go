package taskwrite_test

import (
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/amberpixels/f10/cli/internal/branchmeta"
	"github.com/amberpixels/f10/cli/internal/facts"
	"github.com/amberpixels/f10/cli/internal/ref"
	"github.com/amberpixels/f10/cli/internal/target"
	"github.com/amberpixels/f10/cli/internal/tasksource"
	"github.com/amberpixels/f10/cli/internal/taskwrite"
	"github.com/amberpixels/f10/cli/internal/testkit"
	"github.com/amberpixels/f10/cli/internal/transient"
)

// promoteTarget is a files-tracked project in a git repo on main, holding
// one transient task, FT-T1, with a saved plan and a verdict.
func promoteTarget(t *testing.T) (*target.Target, testkit.GitRepo) {
	t.Helper()

	tg := testkit.DeclaredTracker(t, facts.TrackerFiles)
	tg.Effective.TasksDir = tg.Layout.StorageRoot.Tasks()

	repo := testkit.InitRepo(t, tg.Dir, "main")
	repo.Commit("2026-12-01T10:00:00Z", "README.md", "hi\n", "init")

	if _, err := taskwrite.CreateTransient(
		t.Context(),
		tg,
		"Cache the parsed config\n\nso a second read is free",
	); err != nil {
		t.Fatal(err)
	}

	root := tg.Layout.StorageRoot
	write(t, root.Plan("FT-T1"), "# FT-T1: Cache the config between reads\n\n## Stages\n")
	write(t, filepath.Join(root.Verdicts("FT-T1"), "1.md"), "task: FT-T1\nverdict: proceed\n")

	return tg, repo
}

func write(t *testing.T, path, text string) {
	t.Helper()

	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestPromote(t *testing.T) {
	tg, _ := promoteTarget(t)
	root := tg.Layout.StorageRoot

	r, _, err := taskwrite.Promote(t.Context(), io.Discard, tg, taskwrite.Promotion{ID: "FT-T1"})
	if err != nil {
		t.Fatal(err)
	}

	if r.ID != "FT-1" {
		t.Fatalf("promoted to %q, want FT-1", r.ID)
	}

	title, err := tasksource.TasksFor(tg).Title(t.Context(), r)
	if err != nil || title != "Cache the config between reads" {
		t.Errorf("tracker title = %q, %v, want the plan's", title, err)
	}

	if _, err := os.Stat(root.Plan("FT-1")); err != nil {
		t.Errorf("plan not renamed: %v", err)
	}

	if _, err := os.Stat(filepath.Join(root.Verdicts("FT-1"), "1.md")); err != nil {
		t.Errorf("verdicts not renamed: %v", err)
	}

	if got := transient.Promoted(root, "FT-T1"); got != "FT-1" {
		t.Errorf("alias = %q, want FT-1", got)
	}

	if old, err := tg.Reference(t.Context(), "FT-T1"); err != nil || old.ID != "FT-1" {
		t.Errorf("FT-T1 reads %q, %v, want FT-1", old.ID, err)
	}

	// a second promote creates nothing and answers the same task
	again, _, err := taskwrite.Promote(t.Context(), io.Discard, tg, taskwrite.Promotion{ID: "FT-T1"})
	if err != nil || again.ID != "FT-1" {
		t.Errorf("second promote = %q, %v", again.ID, err)
	}

	rows, _ := tasksource.TrackerFor(tg).List(t.Context(), 0)
	if len(rows) != 1 {
		t.Errorf("tracker holds %d tasks, want 1", len(rows))
	}
}

func TestPromoteFromADraft(t *testing.T) {
	tg, _ := promoteTarget(t)

	r, _, err := taskwrite.Promote(t.Context(), io.Discard, tg, taskwrite.Promotion{
		ID: "FT-T1", Doc: "# Cache parsed config\n\nA drafted body.\n",
	})
	if err != nil {
		t.Fatal(err)
	}

	if title, _ := tasksource.TasksFor(tg).Title(t.Context(), r); title != "Cache parsed config" {
		t.Errorf("title = %q, want the draft's", title)
	}
}

// A branch with a commit past its base carries trailers naming the
// transient, so the promotion is refused. A clean branch is renamed.
func TestPromoteAndItsBranch(t *testing.T) {
	tg, repo := promoteTarget(t)

	repo.Git("branch", "cache-the-parsed-config")

	if err := branchmeta.Set(t.Context(), tg.Dir, "cache-the-parsed-config", branchmeta.Task, "FT-T1"); err != nil {
		t.Fatal(err)
	}

	r, _, err := taskwrite.Promote(t.Context(), io.Discard, tg, taskwrite.Promotion{ID: "FT-T1"})
	if err != nil {
		t.Fatal(err)
	}

	branches := repo.Git("branch", "--format=%(refname:short)")
	if strings.Contains(branches, "cache-the-parsed-config") || !strings.Contains(branches, r.ID) {
		t.Errorf("branches after promotion:\n%s", branches)
	}
}

func TestPromoteRefusesABranchWithWork(t *testing.T) {
	tg, repo := promoteTarget(t)

	repo.Git("checkout", "-q", "-b", "cache-the-parsed-config")
	repo.Commit("2026-12-02T10:00:00Z", "a.go", "package a\n", "Cache the parsed config")
	repo.Git("checkout", "-q", "main")

	if err := branchmeta.Set(t.Context(), tg.Dir, "cache-the-parsed-config", branchmeta.Task, "FT-T1"); err != nil {
		t.Fatal(err)
	}

	_, _, err := taskwrite.Promote(t.Context(), io.Discard, tg, taskwrite.Promotion{ID: "FT-T1"})
	if err == nil || !strings.Contains(err.Error(), "has commits") {
		t.Fatalf("err = %v, want a refusal naming the commits", err)
	}

	if got := transient.Promoted(tg.Layout.StorageRoot, "FT-T1"); got != "" {
		t.Errorf("refused promotion left the alias %q", got)
	}
}

// After a create whose outcome is unknown, a rerun refuses until the user
// names the task or clears the mark.
func TestPromoteUnknownOutcome(t *testing.T) {
	tg, _ := promoteTarget(t)

	err := tasksource.Locked(tasksource.TransientSource(tg), func(tx tasksource.Tx) error {
		return tx.SetMeta(tref("FT-T1"), map[string]string{transient.KeyPromoting: transient.Unknown})
	})
	if err != nil {
		t.Fatal(err)
	}

	if _, _, err := taskwrite.Promote(t.Context(), io.Discard, tg, taskwrite.Promotion{ID: "FT-T1"}); err == nil {
		t.Fatal("a rerun after an unknown create promoted")
	}

	write(t, filepath.Join(tg.Effective.TasksDir, "0009-made.md"), "# Made\n\nIt did exist.\n")

	r, _, err := taskwrite.Promote(t.Context(), io.Discard, tg, taskwrite.Promotion{ID: "FT-T1", As: "FT-9"})
	if err != nil || r.ID != "FT-9" {
		t.Errorf("--as FT-9 = %q, %v", r.ID, err)
	}
}

func TestRefuseTransient(t *testing.T) {
	tg := testkit.DeclaredTracker(t, facts.TrackerFiles)

	for text, refused := range map[string]bool{
		"Fixes the cache\n\nsee FT-T12 for the idea": true,
		"Fixes ft-t3.":         true,
		"Fixes FT-12":          false,
		"Uses GPT-T5 to draft": false,
		"body\n<!-- state {\"task\":\"FT-T12\"} -->\n": false,
		"FT-T12a is not an id":                         false,
	} {
		err := taskwrite.RefuseTransient(tg, "the PR text", text)
		if (err != nil) != refused {
			t.Errorf("RefuseTransient(%q) = %v, want refused %v", text, err, refused)
		}
	}
}

func tref(id string) ref.Ref {
	_, n, _ := strings.Cut(id, "-")

	return ref.Ref{ID: id, Number: n}
}

// With lore: committed the lore lives in the checkout, and it moves too.
func TestPromoteMovesCommittedLore(t *testing.T) {
	tg, _ := promoteTarget(t)
	tg.Effective.Lore = "committed"

	write(t, filepath.Join(tg.LoreRoot(), "FT-T1", "01.md"), "---\nchange: FT-T1\nkind: intent\n---\nwhy\n")

	if _, _, err := taskwrite.Promote(t.Context(), io.Discard, tg, taskwrite.Promotion{ID: "FT-T1"}); err != nil {
		t.Fatal(err)
	}

	data, err := os.ReadFile(filepath.Join(tg.LoreRoot(), "FT-1", "01.md"))
	if err != nil || !strings.Contains(string(data), "change: FT-1\n") {
		t.Errorf("committed lore not moved: %q, %v", data, err)
	}
}

// Another project's prefix never reads this project's transient.
func TestPromoteRefusesAForeignPrefix(t *testing.T) {
	tg, _ := promoteTarget(t)

	if _, _, err := taskwrite.Promote(t.Context(), io.Discard, tg, taskwrite.Promotion{ID: "GH-T1"}); err == nil ||
		!strings.Contains(err.Error(), "another project") {
		t.Errorf("GH-T1 in an FT project: %v", err)
	}

	if _, err := tg.Reference(t.Context(), "GH-T1"); err == nil {
		t.Error("GH-T1 resolved in an FT project")
	}
}

// A plan heading shorter than the id is kept whole, never sliced.
func TestPromoteShortPlanHeading(t *testing.T) {
	tg, _ := promoteTarget(t)
	write(t, tg.Layout.StorageRoot.Plan("FT-T1"), "# UI: x\n")

	r, _, err := taskwrite.Promote(t.Context(), io.Discard, tg, taskwrite.Promotion{ID: "FT-T1"})
	if err != nil {
		t.Fatal(err)
	}

	if title, _ := tasksource.TasksFor(tg).Title(t.Context(), r); title != "UI: x" {
		t.Errorf("title = %q, want the heading whole", title)
	}
}
