package layout

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/amberpixels/f10/cli/internal/edition"
)

// bakedPlugin is a built plugin of the acme edition that bakes a project.md,
// with the loader script in its bin/.
func bakedPlugin(t *testing.T) string {
	t.Helper()

	root := t.TempDir()
	mkdir(t, filepath.Join(root, "instructions"))
	mkdir(t, filepath.Join(root, "bin"))

	script, err := os.ReadFile(scriptPath(t))
	must(t, err)

	for path, body := range map[string]string{
		".edition":                "name: acme\nbaked: true\n",
		"instructions/project.md": "---\nmerge_method: squash\n---\n## Guardrails\n\nNever log a token.\n",
		"bin/f10-load-project.sh": string(script),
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
		edition.RecordRoot(home, edition.Of("acme"), plugin)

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

// The loader prints what the edition bakes in before the project's layers,
// found from the script's own place in the plugin.
func TestLoaderPrintsTheEditionLayer(t *testing.T) {
	t.Parallel()

	plugin := bakedPlugin(t)
	repo := mkRepo(t)
	writeInstr(t, repo, map[string]string{"project.md": "- **Verify** - go test ./...\n"})

	out := loadOut(t, filepath.Join(plugin, "bin", "f10-load-project.sh"), repo, t.TempDir(), "plan")

	edLayer := strings.Index(out, "--- layer: edition (")
	mainLayer := strings.Index(out, "--- layer: main (")

	if edLayer < 0 || mainLayer < edLayer || !strings.Contains(out, "Never log a token.") {
		t.Errorf("edition layer at %d, main at %d:\n%s", edLayer, mainLayer, out)
	}

	// the source's own script sits in no built plugin
	if out := loadOut(t, scriptPath(t), repo, t.TempDir(), "plan"); strings.Contains(out, "layer: edition") {
		t.Errorf("a script outside a baked plugin printed an edition layer:\n%s", out)
	}

	// and with no project.md at all
	bare := mkRepo(t)
	if out := loadOut(
		t,
		filepath.Join(plugin, "bin", "f10-load-project.sh"),
		bare,
		t.TempDir(),
	); !strings.Contains(
		out,
		"--- layer: edition (",
	) {
		t.Errorf("no edition layer in a repo with no instructions:\n%s", out)
	}
}

// The repo's own `edition:` key picks the layer, whoever reads the repo: the
// watcher pass and raw f10 run as the default edition.
func TestEditionLayerFollowsTheReposClaim(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)

	plugin := bakedPlugin(t)
	edition.RecordRoot(home, edition.Of("acme"), plugin)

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

// The script follows the repo's claim too: raw f10's own copy prints the
// layer of the edition the repo names, found through that edition's record.
func TestLoaderFollowsTheReposClaim(t *testing.T) {
	t.Parallel()

	home, plugin := t.TempDir(), bakedPlugin(t)
	edition.RecordRoot(home, edition.Of("acme"), plugin)

	repo := mkRepo(t)
	writeInstr(t, repo, map[string]string{"project.md": "---\nedition: acme\n---\n"})

	if out := loadOut(t, scriptPath(t), repo, home, "plan"); !strings.Contains(out, "--- layer: edition ("+plugin) {
		t.Errorf("raw f10's loader prints no edition layer in acme's repo:\n%s", out)
	}

	// the key as YAML allows it, which the binary reads as acme too
	for _, key := range []string{`edition: "acme"`, "edition: acme # the team's"} {
		quoted := mkRepo(t)
		writeInstr(t, quoted, map[string]string{"project.md": "---\n" + key + "\n---\n"})

		out := loadOut(t, filepath.Join(plugin, "bin", "f10-load-project.sh"), quoted, t.TempDir(), "plan")
		if !strings.Contains(out, "--- layer: edition (") {
			t.Errorf("%s: acme's own loader prints no edition layer:\n%s", key, out)
		}
	}

	// a key that is no edition name never becomes a path
	must(t, os.MkdirAll(filepath.Join(home, "elsewhere"), 0o755))
	must(t, os.WriteFile(filepath.Join(home, "elsewhere", "plugin-root"), []byte(plugin+"\n"), 0o600))

	escaping := mkRepo(t)
	writeInstr(t, escaping, map[string]string{"project.md": "---\nedition: ../elsewhere\n---\n"})

	if out := loadOut(t, scriptPath(t), escaping, home, "plan"); strings.Contains(out, "layer: edition") {
		t.Errorf("a key that is no edition name found a plugin:\n%s", out)
	}

	other := mkRepo(t)
	writeInstr(t, other, map[string]string{"project.md": "---\nedition: other\n---\n"})

	out := loadOut(t, filepath.Join(plugin, "bin", "f10-load-project.sh"), other, home, "plan")
	if strings.Contains(out, "layer: edition") {
		t.Errorf("acme's loader lays its facts over another edition's repo:\n%s", out)
	}
}
