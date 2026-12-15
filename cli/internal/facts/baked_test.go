package facts

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/amberpixels/f10/cli/internal/edition"
	"github.com/amberpixels/f10/cli/internal/layout"
	"github.com/amberpixels/f10/cli/internal/probe"
)

// buildBaked runs Build over an edition layer, main's and, when given, a
// worktree's.
func buildBaked(t *testing.T, baked, main, worktree, userDir string) *Effective {
	t.Helper()

	lay := &layout.Layout{Project: "demo", StorageRoot: "/repo/.f10", Layering: layout.LayeringExtends}
	lay.Layers = append(lay.Layers,
		layout.Layer{Label: edition.BakedLayer, Dir: dirWithProjectMD(t, baked)},
		layout.Layer{Label: "main", Dir: dirWithProjectMD(t, main)})

	if worktree != "" {
		lay.Layers = append(lay.Layers, layout.Layer{Label: "worktree", Dir: dirWithProjectMD(t, worktree)})
	}

	return Build(lay, &probe.Probes{CLI: probe.Signal{Value: "gh"}}, userDir)
}

func fm(body string) string { return "---\n" + body + "---\n" }

func TestBakedFactsAreTheLowestLayer(t *testing.T) {
	t.Parallel()

	eff := buildBaked(
		t,
		fm(
			"visibility: public\ntracker: {kind: gitlab, id: AC-###}\nmerge_method: squash\n",
		)+"## Guardrails\n\nNever log a token.\n",
		fm("traces: on\n")+"## Verify\n\n`just test`\n",
		"",
		"",
	)

	if len(eff.Problems) > 0 {
		t.Fatalf("problems: %+v", eff.Problems)
	}

	if eff.Visibility != "public" || eff.TrackerKind != TrackerGitLab || eff.IDPrefix != "AC" || !eff.Traces {
		t.Errorf("facts = %+v", eff)
	}

	for _, f := range eff.Facts {
		if f.Key == "merge_method" && f.Origin.String() != "declared (edition, frontmatter)" {
			t.Errorf("merge_method origin = %s", f.Origin)
		}
	}

	for _, name := range []string{"visibility", "tracker", "merge_method", "Guardrails"} {
		if !eff.Baked[name] {
			t.Errorf("Baked misses %s: %v", name, eff.Baked)
		}
	}

	if eff.Baked["traces"] || eff.Baked["Verify"] {
		t.Errorf("Baked holds the repo's own: %v", eff.Baked)
	}
}

func TestBakedContradictions(t *testing.T) {
	t.Parallel()

	const baked = "merge_method: squash\ntracker: {kind: github, id: AC-###}\n" +
		"agents: {plan: 'claude:opus:high'}\npaces: {fast: {judge: off}}\nflows: {default: plan implement pr}\n"

	cases := []struct {
		name, main, worktree string
		want                 []string // a part of each problem, in order, or none
	}{
		{name: "nothing restated", main: fm("traces: on\n")},
		{name: "a scalar restated equal", main: fm("merge_method: squash\n")},
		{
			name: "a tracker status prints as project.md writes it",
			main: fm("tracker: {kind: github, id: AC-###, status: {started: Doing}}\n"),
			want: []string{"tracker: {kind: github, id: AC-###, status: {started: Doing}} here, and the edition bakes"},
		},
		{
			name: "status off prints as a scalar, quoted",
			main: fm("tracker: {kind: github, id: AC-###, status: off}\n"),
			want: []string{`status: "off"} here`},
		},
		{
			name: "a scalar changed", main: fm("merge_method: rebase\n"),
			want: []string{"merge_method: rebase here, and the edition bakes squash"},
		},
		{name: "the tracker restated equal", main: fm("tracker: {kind: github, id: AC-###}\n")},
		{name: "the tracker changed", main: fm("tracker: {kind: github, id: ZZ-###}\n"), want: []string{"tracker: "}},
		{name: "an agent key the edition does not bake", main: fm("agents: {implement: 'claude:sonnet:high'}\n")},
		{
			name: "an agent key changed",
			main: fm("agents: {plan: 'claude:sonnet:high'}\n"),
			want: []string{"agents.plan: "},
		},
		{name: "a pace dial restated equal", main: fm("paces: {fast: {judge: off}}\n")},
		{name: "another dial of a baked pace", main: fm("paces: {fast: {cleanup: off}}\n")},
		{name: "the flows changed", main: fm("flows: {default: plan implement}\n"), want: []string{"flows: "}},
		// the key's origin moved to main, and the worktree is still held to the edition
		{
			name: "main restates equal and the worktree changes it",
			main: fm("merge_method: squash\n"), worktree: fm("merge_method: merge\n"),
			want: []string{"merge_method: merge here, and the edition bakes squash"},
		},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()

			eff := buildBaked(t, fm(baked), c.main, c.worktree, "")

			var got []string
			for _, p := range eff.ErrorProblems() {
				got = append(got, p.Message)
			}

			if len(got) != len(c.want) {
				t.Fatalf("problems = %q, want %d", got, len(c.want))
			}

			for i, want := range c.want {
				if !strings.Contains(got[i], want) || !strings.Contains(got[i], "stop baking it") {
					t.Errorf("problem %d = %q, want %q and the remedy", i, got[i], want)
				}
			}
		})
	}
}

func TestBakedHeadingContradiction(t *testing.T) {
	t.Parallel()

	const baked = "## Guardrails\n\nNever log a token.\n"

	if eff := buildBaked(t, baked, "## Guardrails\n\nNever log\na token.\n", "", ""); len(eff.Problems) > 0 {
		t.Errorf("a heading restated with the same text: %+v", eff.Problems)
	}

	eff := buildBaked(t, baked, "## Verify\n\n`just test`\n", "## Guardrails\n\nLog freely.\n", "")
	if errs := eff.ErrorProblems(); len(errs) != 1 ||
		!strings.Contains(errs[0].Message, "the Guardrails heading differs") {
		t.Errorf("problems = %+v", eff.Problems)
	}
}

// The user's files are not a repo: a baked pace wins over them in silence.
func TestBakedWinsOverTheUsersFiles(t *testing.T) {
	t.Parallel()

	user := t.TempDir()
	if err := os.WriteFile(
		filepath.Join(user, UserPacesFile),
		[]byte(fm("paces: {fast: {judge: {effort: high}}}\npace: fast\n")),
		0o600,
	); err != nil {
		t.Fatal(err)
	}

	eff := buildBaked(t, fm("paces: {fast: {judge: off}}\n"), fm("traces: on\n"), "", user)
	if len(eff.Problems) > 0 {
		t.Errorf("problems: %+v", eff.Problems)
	}
}

func TestBakedLayerProblem(t *testing.T) {
	t.Parallel()

	lay := &layout.Layout{
		Project:        "demo",
		StorageRoot:    "/repo/.f10",
		EditionProblem: "the acme edition's plugin at /gone is gone",
	}

	eff := Build(lay, &probe.Probes{}, "")
	if errs := eff.ErrorProblems(); len(errs) != 1 || !strings.Contains(errs[0].Message, "/gone") {
		t.Errorf("problems = %+v", eff.Problems)
	}
}

func TestCheckBaked(t *testing.T) {
	t.Parallel()

	cases := []struct{ name, block, want string }{
		{"good", "visibility: public\nflows: {default: plan implement pr}\n", ""},
		{"an unknown key", "visibilty: public\n", "visibilty"},
		{"a value outside its vocabulary", "merge_method: fast-forward\n", "merge_method"},
		{"the repo's own mark", "edition: acme\n", "each repo's own mark"},
		{"a worktree's key", "layering: replaces\n", "only a worktree"},
		{
			"a flow over a cut skill",
			"flows: {default: plan implement review pr}\n",
			"flows.default: review is a skill the edition cuts",
		},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()

			bakesDefault, err := CheckBaked([]byte(c.block), []string{"review"})
			if c.name == "good" && !bakesDefault {
				t.Error("a baked flows.default is not reported")
			}

			switch {
			case c.want == "" && err != nil:
				t.Errorf("err = %v", err)
			case c.want != "" && (err == nil || !strings.Contains(err.Error(), c.want)):
				t.Errorf("err = %v, want %q", err, c.want)
			}
		})
	}

	if err := CheckBakedProject([]byte("## Guardrails\n\nx\n\n## Gaurdrails\n\ny\n")); err == nil ||
		!strings.Contains(err.Error(), "Gaurdrails") {
		t.Errorf("err = %v", err)
	}
}

// init restates nothing the edition bakes, since a restatement turns into a
// contradiction the day the manifest changes.
func TestScaffoldLeavesOutWhatIsBaked(t *testing.T) {
	t.Parallel()

	lay := &layout.Layout{Project: "demo", StorageRoot: "/repo/.f10", Layering: layout.LayeringExtends}
	lay.Layers = []layout.Layer{{Label: edition.BakedLayer, Dir: dirWithProjectMD(t,
		fm("visibility: public\ntracker: {kind: github, id: AC-###}\n")+"## Hosting & PR\n\nOpen PRs as drafts.\n")}}

	pb := &probe.Probes{CLI: probe.Signal{Value: "gh"}, Host: "github.com"}

	d, err := Scaffold(lay, pb, Build(lay, pb, ""))
	if err != nil {
		t.Fatal(err)
	}

	for _, banned := range []string{"visibility:", "tracker:", "## Hosting & PR"} {
		if strings.Contains(d.Markdown, banned) {
			t.Errorf("init restates %q:\n%s", banned, d.Markdown)
		}
	}

	if !strings.Contains(d.Markdown, "storage:") {
		t.Errorf("init left out a key the edition does not bake:\n%s", d.Markdown)
	}
}

// An out-of-tree project under a baked edition still keeps its driver in its
// own storage root, and never beside the plugin's layer.
func TestDriverPathsUnderABakedEdition(t *testing.T) {
	t.Parallel()

	lay := &layout.Layout{CheckoutRoot: "/repo", StorageRoot: "/home/u/.f10/demo", Layers: []layout.Layer{
		{Label: edition.BakedLayer, Dir: "/plugin/instructions"},
		{Label: "out-of-tree", Dir: "/home/u/.f10/demo/instructions"},
	}}

	got := DriverPaths(lay)
	if len(got) != 1 || got[0] != "/home/u/.f10/demo/driver" {
		t.Errorf("driver paths = %v", got)
	}

	if !OutOfTree(lay) {
		t.Error("an out-of-tree project under a baked edition reads as in-repo")
	}
}

// A repo under a baked edition names it, or the watcher, which runs as no
// edition, would read the repo without the baked layer.
func TestBakedEditionNeedsTheReposMark(t *testing.T) {
	t.Parallel()

	build := func(main string) *Effective {
		lay := &layout.Layout{Project: "demo", StorageRoot: "/repo/.f10", Edition: "acme"}
		lay.Layers = []layout.Layer{
			{Label: edition.BakedLayer, Dir: dirWithProjectMD(t, fm("merge_method: squash\n"))},
			{Label: "main", Dir: dirWithProjectMD(t, main)},
		}

		return Build(lay, &probe.Probes{}, "")
	}

	if errs := build(fm("traces: on\n")).ErrorProblems(); len(errs) != 1 ||
		!strings.Contains(errs[0].Message, "add `edition: acme`") {
		t.Errorf("an unmarked repo: %+v", errs)
	}

	if errs := build(fm("edition: acme\n")).ErrorProblems(); len(errs) != 0 {
		t.Errorf("a marked repo: %+v", errs)
	}
}
