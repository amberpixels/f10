// Package layout locates the f10 configuration layers for a working
// directory. bin/f10-load-project.sh is the semantics oracle: the parity test
// runs both against the same fixtures, so a change to either side fails
// until both move.
package layout

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"go.yaml.in/yaml/v3"

	"github.com/amberpixels/f10/cli/internal/edition"
	"github.com/amberpixels/f10/cli/internal/gitx"
	"github.com/amberpixels/f10/cli/internal/storage"
)

// Layering modes: a worktree layer either extends main's instructions or
// replaces them wholesale.
const (
	LayeringExtends  = "extends"
	LayeringReplaces = "replaces"
)

// A Layer is one instructions directory contributing configuration. Layers
// are ordered by precedence: a later layer's field beats an earlier one's.
type Layer struct {
	Label string `json:"label"` // "edition", "main", "checkout", "worktree" or "out-of-tree"
	Dir   string `json:"dir"`
}

// A Layout names where configuration lives for one working directory.
// Path fields are physical (symlinks resolved), matching f10-load-project.sh.
type Layout struct {
	Cwd              string       // where the run started
	CheckoutRoot     string       // root of the checkout the run started in
	MainRoot         string       // root of the main checkout; empty when git cannot name one
	Project          string       // basename of the main checkout, or of the cwd outside git
	StorageRoot      storage.Root // where plans, reviews, verdicts and lore live: main's .f10 for every checkout, or the out-of-tree root
	Layering         string       // LayeringExtends or LayeringReplaces
	LayeringDeclared bool         // a worktree project.md declares Layering
	Layers           []Layer      // precedence order: later wins
	Source           string       // human description; wording matches f10-load-project.sh
	NestedIgnored    string       // a .f10/instructions below the root, noted and ignored
	// EditionProblem says the edition's baked layer could not be read
	EditionProblem string
	// Edition names the edition whose baked layer leads Layers, "" with none
	Edition string
}

// ProjectLayers are the layers the project itself declares: every layer but
// the one the edition bakes in, which holds no overlays and no driver.
func (l *Layout) ProjectLayers() []Layer {
	if len(l.Layers) > 0 && l.Layers[0].Label == edition.BakedLayer {
		return l.Layers[1:]
	}

	return l.Layers
}

// Locate finds the configuration layout for cwd. It never fails -
// absence is a valid result, same charter as the script.
func Locate(ctx context.Context, cwd string) *Layout {
	lay := &Layout{Cwd: cwd, Layering: LayeringExtends}

	here, _ := gitx.Toplevel(ctx, cwd)
	if here == "" {
		here = gitx.Resolved(cwd)
	} else {
		here = gitx.Resolved(here)
	}

	lay.CheckoutRoot = here
	lay.MainRoot = mainWorktree(ctx, cwd)

	// the base layer is main's, or simply this checkout's where git cannot
	// name a main worktree
	baseLabel, baseRoot := "checkout", here
	if lay.MainRoot != "" {
		baseLabel, baseRoot = "main", lay.MainRoot
	}

	lay.Project = filepath.Base(baseRoot)
	// main's .f10 is every checkout's storage, so removing a worktree loses nothing
	lay.StorageRoot = storage.InRepo(baseRoot)

	baseInstr := existingDir(lay.StorageRoot.Instructions())

	var wtInstr string
	if here != baseRoot {
		wtInstr = existingDir(storage.InRepo(here).Instructions())
	}

	// only `replaces` in the worktree's own project.md takes main's place;
	// any other value, or none, extends it
	if wtInstr != "" && baseInstr != "" {
		if decl := layeringDecl(filepath.Join(wtInstr, "project.md")); decl != "" {
			lay.LayeringDeclared = true
			if decl == LayeringReplaces {
				lay.Layering = LayeringReplaces
			}
		}
	}

	switch {
	case baseInstr != "" && wtInstr != "" && lay.Layering == LayeringExtends:
		lay.Layers = []Layer{
			{Label: baseLabel, Dir: baseInstr},
			{Label: "worktree", Dir: wtInstr},
		}
		lay.Source = "layered - " + baseLabel + " (" + baseRoot + ") + worktree (" + here + ")"
	case wtInstr != "":
		lay.Layers = []Layer{{Label: "worktree", Dir: wtInstr}}
		lay.Source = "worktree (" + here + ")"

		if baseInstr != "" {
			lay.Source += " - replaces main"
		}
	case baseInstr != "":
		lay.Layers = []Layer{{Label: baseLabel, Dir: baseInstr}}
		lay.Source = baseLabel + " (" + baseRoot + ")"

		if here != baseRoot {
			lay.Source += " via worktree fallback"
		}
	default:
		// out-of-tree is per-project by construction, so it is a single
		// layer and only a last resort - and finding it moves the whole
		// storage root, plans included
		if home, err := os.UserHomeDir(); err == nil {
			root := storage.OutOfTree(home, lay.Project)
			if oot := existingDir(root.Instructions()); oot != "" {
				lay.Layers = []Layer{{Label: "out-of-tree", Dir: oot}}
				lay.Source = "out-of-tree (" + homeShown(home, string(root)) + ")"
				lay.StorageRoot = root
			}
		}
	}

	if lay.Source == "" {
		lay.Source = "none"
	}

	// What an edition bakes in sits under every project layer, a worktree
	// that replaces main's included. The edition is the one the repo names,
	// so a watcher pass, raw f10 and another edition all read the repo as its
	// own edition does. A repo that names none takes the caller's.
	baker := edition.From(ctx)
	if claimed, ok := edition.Claim(claimedEdition(lay.Layers), baker); ok {
		baker = claimed
	}

	home, _ := os.UserHomeDir()
	if dir, problem := edition.BakedDir(baker, os.Getenv(edition.RootEnv), home); problem != "" {
		lay.EditionProblem = problem
	} else if dir != "" {
		if existingDir(dir) == "" {
			lay.EditionProblem = "the edition's marker says it bakes facts in, and " + dir + " is missing; reinstall the plugin"
		} else {
			lay.Layers = append([]Layer{{Label: edition.BakedLayer, Dir: dir}}, lay.Layers...)
			lay.Edition = baker.Name()
		}
	}

	// a config below the root is not a per-directory config - note it
	// rather than pass it over silently
	if gitx.Resolved(cwd) != here {
		lay.NestedIgnored = existingDir(storage.InRepo(cwd).Instructions())
	}

	return lay
}

// claimedEdition is the `edition:` key of the last layer that declares one.
func claimedEdition(layers []Layer) string {
	for _, layer := range slices.Backward(layers) {
		data, err := os.ReadFile(filepath.Join(layer.Dir, "project.md"))
		if err != nil {
			continue
		}

		block, _, ok := SplitFrontmatter(data)
		if !ok {
			continue
		}

		var fm struct {
			Edition string `yaml:"edition"`
		}

		if yaml.Unmarshal(block, &fm) == nil && strings.TrimSpace(fm.Edition) != "" {
			return fm.Edition
		}
	}

	return ""
}

// mainWorktree returns the main checkout's root: the first worktree git
// lists. Empty outside git.
func mainWorktree(ctx context.Context, cwd string) string {
	porcelain := gitx.Out(ctx, cwd, "worktree", "list", "--porcelain")
	for line := range strings.SplitSeq(porcelain, "\n") {
		if path, ok := strings.CutPrefix(line, "worktree "); ok {
			return gitx.Resolved(path)
		}
	}

	return ""
}

// existingDir returns path when it is a directory, "" otherwise.
func existingDir(path string) string {
	// a checkout's own .f10, or the layer inside the installed plugin
	if fi, err := os.Stat(path); err == nil && fi.IsDir() { //nolint:gosec // see above
		return path
	}

	return ""
}

// layeringDecl is the layering the file's frontmatter declares, "" for none.
func layeringDecl(projectMD string) string {
	data, err := os.ReadFile(projectMD)
	if err != nil {
		return ""
	}

	block, _, ok := SplitFrontmatter(data)
	if !ok {
		return ""
	}

	var fm struct {
		Layering string `yaml:"layering"`
	}

	if yaml.Unmarshal(block, &fm) != nil {
		return ""
	}

	return fm.Layering
}

// homeShown is path with home written ~, as the load script shows it.
func homeShown(home, path string) string {
	if rel, err := filepath.Rel(home, path); err == nil && rel != ".." && !strings.HasPrefix(rel, "../") {
		return "~/" + rel
	}

	return path
}
