package layout

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/amberpixels/f10/cli/internal/edition"
	"github.com/amberpixels/f10/cli/internal/state"
)

// bakedPlugin is a built plugin of the acme edition that bakes a project.md.
func bakedPlugin(t *testing.T) string {
	t.Helper()

	root := t.TempDir()
	mkdir(t, filepath.Join(root, "instructions"))

	for path, body := range map[string]string{
		".edition":                "name: acme\nbaked: true\n",
		"instructions/project.md": "---\nmerge_method: squash\n---\n## Guardrails\n\nNever log a token.\n",
	} {
		must(t, os.WriteFile(filepath.Join(root, path), []byte(body), 0o755))
	}

	return root
}

func labels(lay *Layout) string {
	var out []string
	for _, l := range lay.Layers {
		out = append(out, l.Label)
	}

	return strings.Join(out, " ")
}

func TestEditionLayer(t *testing.T) {
	acme := edition.With(context.Background(), edition.Of("acme"))

	t.Run("under main and the worktree, from the process's root", func(t *testing.T) {
		t.Setenv("HOME", t.TempDir())

		plugin := bakedPlugin(t)
		t.Setenv(edition.RootEnv, plugin)

		repo := mkRepo(t)
		wt := addWorktree(t, repo)
		writeInstr(t, repo, map[string]string{"project.md": "- **Project** - main\n"})
		writeInstr(t, wt, map[string]string{"project.md": "- **Verify** - go test ./...\n"})

		lay := Locate(acme, wt)
		if got := labels(lay); got != "edition main worktree" {
			t.Fatalf("layers = %q", got)
		}

		if lay.Layers[0].Dir != filepath.Join(plugin, "instructions") || len(lay.ProjectLayers()) != 2 {
			t.Errorf("edition layer = %+v, project layers = %+v", lay.Layers[0], lay.ProjectLayers())
		}

		// another edition's process reads none of it
		if got := labels(Locate(context.Background(), wt)); got != "main worktree" {
			t.Errorf("the default edition's layers = %q", got)
		}
	})

	t.Run("a worktree that replaces main keeps the edition's", func(t *testing.T) {
		t.Setenv("HOME", t.TempDir())
		t.Setenv(edition.RootEnv, bakedPlugin(t))

		repo := mkRepo(t)
		wt := addWorktree(t, repo)
		writeInstr(t, repo, map[string]string{"project.md": "- **Project** - main\n"})
		writeInstr(t, wt, map[string]string{"project.md": "---\nlayering: replaces\n---\n"})

		if got := labels(Locate(acme, wt)); got != "edition worktree" {
			t.Errorf("layers = %q", got)
		}
	})

	// the daemon, the batch child, MCP and the remote service
	t.Run("a process with no root reads the recorded one", func(t *testing.T) {
		home := t.TempDir()
		t.Setenv("HOME", home)

		plugin := bakedPlugin(t)
		edition.RecordRoot(state.DirOf(edition.Of("acme")), edition.Of("acme"), plugin)

		repo := mkRepo(t)

		lay := Locate(acme, repo)
		if got := labels(lay); got != "edition" || len(lay.ProjectLayers()) != 0 {
			t.Fatalf("layers = %q, project layers = %+v", got, lay.ProjectLayers())
		}

		must(t, os.RemoveAll(plugin))

		lay = Locate(acme, repo)
		if len(lay.Layers) != 0 || !strings.Contains(lay.EditionProblem, "is gone") {
			t.Errorf("after the plugin moved: layers = %q, problem = %q", labels(lay), lay.EditionProblem)
		}
	})

	t.Run("the marker says baked and the directory is missing", func(t *testing.T) {
		t.Setenv("HOME", t.TempDir())

		plugin := bakedPlugin(t)
		must(t, os.RemoveAll(filepath.Join(plugin, "instructions")))
		t.Setenv(edition.RootEnv, plugin)

		if lay := Locate(acme, mkRepo(t)); len(lay.Layers) != 0 || !strings.Contains(lay.EditionProblem, "is missing") {
			t.Errorf("layers = %q, problem = %q", labels(lay), lay.EditionProblem)
		}
	})
}

// The repo's own `edition:` key picks the layer, whoever reads the repo: the
// watcher pass and raw f10 run as the default edition.
func TestEditionLayerFollowsTheReposClaim(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)

	plugin := bakedPlugin(t)
	edition.RecordRoot(state.DirOf(edition.Of("acme")), edition.Of("acme"), plugin)

	claimed := mkRepo(t)
	writeInstr(t, claimed, map[string]string{"project.md": "---\nedition: acme\n---\n"})

	if got := labels(Locate(context.Background(), claimed)); got != "edition main" {
		t.Errorf("the default edition in acme's repo reads %q", got)
	}

	// and acme lays nothing over a repo another edition claims
	other := mkRepo(t)
	writeInstr(t, other, map[string]string{"project.md": "---\nedition: other\n---\n"})
	t.Setenv(edition.RootEnv, plugin)

	lay := Locate(edition.With(context.Background(), edition.Of("acme")), other)
	if got := labels(lay); got != "main" || lay.EditionProblem != "" {
		t.Errorf("acme in another edition's repo reads %q, problem %q", got, lay.EditionProblem)
	}
}
