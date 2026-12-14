package main

import (
	"bytes"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/amberpixels/f10/cli/internal/edition"
)

// nameLiteral is a skill or a CLI command written with f10's own name, which
// an edition renames: it comes from internal/edition instead.
var nameLiteral = regexp.MustCompile(`/f10:|\bf10 [a-z]`)

// keptLiterals are the literals that stay f10's under every edition, by file
// and text: protocol the steps' prose matches, and package-level values
// built before main reads the edition.
var keptLiterals = map[string][]string{
	// read by the driven mode's prose as the signal that the daemon finishes
	"internal/drive/driveopen.go": {"f10 finishes it after ship and removes this worktree"},
	// the marker f10-load-project.sh prints, which the hook matches
	"internal/observe/bash.go": {"=== f10 project @"},
	// sentinel errors, compared with errors.Is
	"internal/drive/batch.go":    {"no stopped batch in this project: f10 status --batches lists every batch"},
	"internal/daemon/proto.go":   {"no f10 daemon is running"},
	"internal/daemon/serve.go":   {"an f10 daemon is already running"},
	"internal/daemon/other.go":   {"the f10 daemon needs a unix system", "an f10 daemon is already running"},
	"internal/remote/service.go": {"f10 remote install supports macOS (launchd) and Linux (systemd)", "[Unit]"},
	"internal/apiclient/apiclient.go": {
		"the running f10 daemon predates this f10's calls: f10 daemon stop replaces it",
		"no f10 daemon runs batches in this process: f10 start runs them",
	},
	// package-level tables of what a tracker capability serves
	"internal/command/config/agentprofile.go": {"the task's agent (f10 start)"},
	"internal/command/config/configverify.go": {
		"; run `f10 config verify` again right before verify runs, since the diff grows",
	},
	"internal/facts/declared.go": {
		"declare `ceiling: { finish: off }` to keep f10 start from merging, or `paces.<name>.finish` for one pace",
		"fold its steps into `flows.default`, ending in `finish` if f10 start should merge",
	},
	"internal/tasksource/tasksource.go": {
		"`f10 task read`, `f10 start` needs",
		"`f10 start` needs for a branch name past the bare id",
		"`f10 task open <id>` needs",
		"`f10 task open` with no id needs",
		"`f10 task open --print` and the board's next rows need",
		"`f10 task search` needs",
	},
}

// No new code writes f10's name into a skill or command: every one comes
// from the edition, so an edition's agents and users never see f10's.
func TestNoEditionNameLiterals(t *testing.T) {
	t.Parallel()

	_, file, _, _ := runtime.Caller(0)
	cli := filepath.Join(filepath.Dir(file), "..", "..")

	var found []string

	for _, dir := range []string{"internal", filepath.Join("cmd", "f10")} {
		err := filepath.WalkDir(filepath.Join(cli, dir), func(path string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}

			rel, _ := filepath.Rel(cli, path)
			rel = filepath.ToSlash(rel)

			if d.IsDir() {
				if rel == "internal/edition" || rel == "internal/testkit" || d.Name() == "testdata" {
					return filepath.SkipDir
				}

				return nil
			}

			if !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
				return nil
			}

			fset := token.NewFileSet()

			f, err := parser.ParseFile(fset, path, nil, 0)
			if err != nil {
				return err
			}

			ast.Inspect(f, func(n ast.Node) bool {
				// a workbook anchor quotes the source prose verbatim, so it
				// matches the text it marks, never what an agent reads
				if anchorCall(rel, n) {
					return false
				}

				bl, ok := n.(*ast.BasicLit)
				if !ok || bl.Kind != token.STRING {
					return true
				}

				v, err := strconv.Unquote(bl.Value)
				if err != nil || !nameLiteral.MatchString(v) ||
					slices.Contains(keptLiterals[rel], strings.SplitN(v, "\n", 2)[0]) {
					return true
				}

				found = append(found, fset.Position(bl.Pos()).String()+": "+bl.Value)

				return true
			})

			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}

	for _, f := range found {
		t.Errorf("f10's name written into a skill or command, not taken from internal/edition: %s", f)
	}
}

// anchorCall is a workbook at(file, quotes...) call.
func anchorCall(rel string, n ast.Node) bool {
	call, ok := n.(*ast.CallExpr)
	if !ok || !strings.HasPrefix(rel, "internal/workbook/") {
		return false
	}

	id, ok := call.Fun.(*ast.Ident)

	return ok && id.Name == "at"
}

// Under another edition the tree names its CLI in help: the root and the
// agent reference both say acme. Not parallel: it sets the process edition.
func TestAppTakesTheEditionsName(t *testing.T) {
	was := edition.Process()
	t.Cleanup(func() { edition.SetProcess(was) })
	edition.SetProcess(edition.Of("acme"))

	if app := newApp(); app.Name != "acme" {
		t.Errorf("root name = %q, want acme", app.Name)
	}

	out := runApp(t, "help", "--agent").must(t)
	if !strings.HasPrefix(out, "acme ") || !strings.Contains(out, "\nacme task read") {
		t.Errorf("the agent reference does not name acme:\n%.300s", out)
	}
}

// A cut command is gone from every help an agent or a person reads, and it
// refuses to run. A core command still runs. Not parallel: it sets the
// process edition.
func TestCutCommandsAreHiddenAndRefused(t *testing.T) {
	was := edition.Process()
	t.Cleanup(func() { edition.SetProcess(was) })
	edition.SetProcess(edition.Of("acme").WithCuts(nil, []string{"edition", "lab"}))

	for _, args := range [][]string{{"help", "--agent"}, {"help", "--all"}, {"--help"}} {
		out := runApp(t, args...).must(t)
		for _, gone := range []string{"acme edition", "acme lab", "   edition ", "   lab "} {
			if strings.Contains(out, gone) {
				t.Errorf("%v lists %q:\n%.400s", args, gone, out)
			}
		}
	}

	for _, args := range [][]string{{"edition", "build"}, {"lab"}, {"lab", "--help"}, {"help", "lab"}, {"edition", "-h"}} {
		_, err := runApp(t, args...).outErr()
		if err == nil || !strings.Contains(err.Error(), "is not part of the acme edition") {
			t.Errorf("%v ran under an edition that cuts it: %v", args, err)
		}
	}

	if out := runApp(t, "help", "--agent").must(t); !strings.Contains(out, "\nacme config ") {
		t.Errorf("a core command left the reference:\n%.300s", out)
	}
}

// The core is every command the plugin's scripts and hooks run, so a test
// reads what they call rather than trusting the list.
func TestCoreCoversWhatThePluginRuns(t *testing.T) {
	t.Parallel()

	_, core := commandSets(buildApp())

	root := filepath.Join("..", "..", "..")
	run := regexp.MustCompile(`(?:bin/f10|"\$\(dirname[^)]*\)/f10"|\bf10) ([a-z]+)\b`)

	var texts []string

	scripts, err := filepath.Glob(filepath.Join(root, "bin", "*"))
	if err != nil || len(scripts) < 2 {
		t.Fatalf("bin/ lists %v, %v", scripts, err)
	}

	for _, f := range append(scripts, filepath.Join(root, "hooks", "hooks.json")) {
		data, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}

		for line := range strings.SplitSeq(string(data), "\n") {
			// what a script runs, never what it prints or comments
			if l := strings.TrimSpace(line); strings.HasPrefix(l, "#") || strings.HasPrefix(l, "echo") ||
				strings.HasPrefix(l, "printf") {
				continue
			}

			texts = append(texts, line)
		}
	}

	names := []string{}
	for _, c := range buildApp().Commands {
		names = append(names, c.Name)
	}

	for _, m := range run.FindAllStringSubmatch(strings.Join(texts, "\n"), -1) {
		if slices.Contains(names, m[1]) && !slices.Contains(core, m[1]) {
			t.Errorf("the plugin runs %q, which an edition may cut; add it to coreCommands", m[1])
		}
	}
}

// --edition is read before the tree is built, and only as a global flag.
func TestEditionArg(t *testing.T) {
	t.Parallel()

	for args, want := range map[string]string{
		"--edition acme daemon --service": "acme",
		"--edition=acme mcp":              "acme",
		"-C /x --edition acme board":      "",
		"daemon --edition acme":           "",
		"":                                "",
	} {
		if got := editionArg(strings.Fields(args)); got != want {
			t.Errorf("editionArg(%q) = %q, want %q", args, got, want)
		}
	}
}

func TestEditionBuild(t *testing.T) {
	root, err := filepath.Abs(filepath.Join("..", "..", ".."))
	if err != nil {
		t.Fatal(err)
	}

	// the source is found by walking up from a directory inside it
	t.Chdir(filepath.Join(root, "cli"))

	out := filepath.Join(t.TempDir(), "acme")

	cuttable, _ := commandSets(buildApp())
	keep := slices.DeleteFunc(cuttable, func(c string) bool { return c == "atlas" || c == "lab" || c == "edition" })

	got := runApp(t, "edition", "build", "--name", "acme", "--skills", "plan, ship, ci, catchup, finish",
		"--commands", strings.Join(keep, ","), "--out", out).must(t)

	fields := strings.Join(strings.Fields(got), " ")

	for _, want := range []string{"edition: acme", "out: " + out, "Cut: audit", "Cut commands: atlas, edition, lab"} {
		if !strings.Contains(fields, want) {
			t.Errorf("the report has no %q:\n%s", want, got)
		}
	}

	if _, err := os.Stat(filepath.Join(out, "skills", "ship", "SKILL.md")); err != nil {
		t.Errorf("no kept skill in the build: %v", err)
	}

	if ship, err := os.ReadFile(filepath.Join(out, "skills", "ship", "SKILL.md")); err != nil ||
		bytes.Contains(ship, []byte("acme lab ")) || !bytes.Contains(ship, []byte("acme task read")) {
		t.Errorf("the build does not render under its name, or names a cut command (%v)", err)
	}

	if _, err := os.Stat(filepath.Join(out, "skills", "review")); err == nil {
		t.Error("a cut skill was written")
	}
}

// No built skill carries the command reference: a run reads a command's
// --help when it needs a flag.
func TestEditionBuildCarriesNoCommandReference(t *testing.T) {
	root, err := filepath.Abs(filepath.Join("..", "..", ".."))
	if err != nil {
		t.Fatal(err)
	}

	out := filepath.Join(t.TempDir(), "f10")
	runApp(t, "edition", "build", "--source", root, "--out", out).must(t)

	skills, err := filepath.Glob(filepath.Join(out, "skills", "*", "SKILL.md"))
	if err != nil || len(skills) == 0 {
		t.Fatalf("no built skills (%v)", err)
	}

	for _, path := range skills {
		text, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}

		if strings.Contains(string(text), edition.LabelLine(edition.CommandsInclude)) {
			t.Errorf("%s carries the command reference", path)
		}
	}
}

func TestEditionBuildRefuses(t *testing.T) {
	root, err := filepath.Abs(filepath.Join("..", "..", ".."))
	if err != nil {
		t.Fatal(err)
	}

	out := filepath.Join(t.TempDir(), "out")

	cases := []struct {
		args []string
		want string
	}{
		{[]string{"--source", root, "--name", "Acme"}, `edition name "Acme"`},
		{[]string{"--source", root, "--skills", "plan,deploy"}, `unknown skill "deploy"`},
		{[]string{"--source", root, "--skills", "plan,ship,finish,catchup"}, "ci: the daemon and the watcher"},
		{[]string{"--source", root, "--skills", "ship,ci,catchup,finish"}, "plan: the built-in flow"},
		{[]string{"--source", root, "--commands", "nope"}, `unknown command "nope"`},
		{[]string{"--source", t.TempDir()}, "read the source's skills"},
	}

	for _, c := range cases {
		args := append([]string{"edition", "build", "--out", out}, c.args...)
		if _, err := runApp(t, args...).outErr(); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%v: %v, want %q", c.args, err, c.want)
		}
	}

	t.Chdir(t.TempDir())

	if _, err := runApp(t, "edition", "build").outErr(); err == nil || !strings.Contains(err.Error(), "pass --source") {
		t.Errorf("no source above the working directory: %v", err)
	}
}

// manifestRepo is a team's edition repo: a manifest pinning the checkout's
// own release, and a step of its own.
func manifestRepo(t *testing.T, extra string) (string, string) {
	t.Helper()

	root := filepath.Join("..", "..", "..")

	pin, err := edition.SourceVersion(root)
	if err != nil {
		t.Fatal(err)
	}

	repo := t.TempDir()
	if err := os.MkdirAll(filepath.Join(repo, "prose"), 0o755); err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(filepath.Join(repo, "prose", "e2e.md"),
		[]byte("# Step · e2e - run the browser suite\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	body := "name: acme\nf10: " + pin + "\nversion: 9.0.0\nsteps: [prose/e2e.md]\n" + extra
	if err := os.WriteFile(filepath.Join(repo, "edition.yaml"), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}

	return root, filepath.Join(repo, "edition.yaml")
}

func TestEditionBuildFromAManifest(t *testing.T) {
	t.Parallel()

	root, manifest := manifestRepo(t, "")

	got := runApp(t, "edition", "build", "--manifest", manifest, "--source", root).must(t)

	out := filepath.Join(filepath.Dir(manifest), "dist", "acme")
	fields := strings.Join(strings.Fields(got), " ")

	for _, want := range []string{"edition: acme", "out: " + out, "version: 9.0.0", "Team steps: e2e"} {
		if !strings.Contains(fields, want) {
			t.Errorf("the report has no %q:\n%s", want, got)
		}
	}

	if _, err := os.Stat(filepath.Join(out, "skills", "ship", edition.EntriesDir, "e2e.md")); err != nil {
		t.Errorf("the team step is no ship entry: %v", err)
	}

	m, err := edition.ReadMarker(out)
	if pin, _ := edition.SourceVersion(root); err != nil || m.Runtime != pin {
		t.Errorf("marker = %+v, %v; want runtime %s", m, err, pin)
	}
}

// What a manifest bakes in: the facts and the shared headings become the
// plugin's own project.md, and an overlay is written after its step in every
// file that carries it.
func TestEditionBuildBakes(t *testing.T) {
	t.Parallel()

	root, manifest := manifestRepo(t,
		"facts: {visibility: public, tracker: {kind: github, id: AC-###}}\n"+
			"project: prose/shared.md\noverlays: {plan: prose/plan.md, e2e: prose/e2e-more.md}\n")
	prose := filepath.Join(filepath.Dir(manifest), "prose")

	for name, body := range map[string]string{
		"shared.md":   "## Guardrails\n\nNever log a token.\n",
		"plan.md":     "Name the service each stage touches.\n",
		"e2e-more.md": "Run it against staging.\n",
	} {
		if err := os.WriteFile(filepath.Join(prose, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	got := runApp(t, "edition", "build", "--manifest", manifest, "--source", root).must(t)
	if !strings.Contains(got, "Baked overlays: e2e, plan.") || !strings.Contains(got, "Baked facts") {
		t.Errorf("the report names nothing baked:\n%s", got)
	}

	out := filepath.Join(filepath.Dir(manifest), "dist", "acme")

	project, err := os.ReadFile(filepath.Join(out, "instructions", "project.md"))
	if err != nil {
		t.Fatal(err)
	}

	for _, want := range []string{"---\nvisibility: public\n", "id: AC-###", "---\n## Guardrails\n\nNever log a token.\n"} {
		if !strings.Contains(string(project), want) {
			t.Errorf("the baked project.md has no %q:\n%s", want, project)
		}
	}

	if m, err := edition.ReadMarker(out); err != nil || !m.Baked {
		t.Errorf("marker = %+v, %v; want baked", m, err)
	}

	// after the step's text and before the pointer to a repo's own overlay
	for file, step := range map[string]string{
		filepath.Join("skills", "plan", "SKILL.md"):                   "plan",
		filepath.Join("skills", "ship", edition.EntriesDir, "e2e.md"): "e2e",
	} {
		text, err := os.ReadFile(filepath.Join(out, file))
		if err != nil {
			t.Fatal(err)
		}

		label := bytes.Index(text, []byte("=== steps/"+step+".md ==="))
		overlay := bytes.Index(text, []byte("=== overlay: steps/"+step+".md (acme edition) ==="))
		pointer := bytes.Index(text, []byte("Overlay: a `--- overlay: "+step+".md ---`"))

		// the edition's overlay is not a repo's to override
		if !bytes.Contains(text[max(pointer, 0):], []byte("the edition's stands")) {
			t.Errorf("%s: the pointer after a baked overlay lets the repo's win", file)
		}

		if label < 0 || overlay < label || pointer < overlay {
			t.Errorf("%s: step at %d, baked overlay at %d, pointer at %d", file, label, overlay, pointer)
		}

		if got := edition.CarriedSteps(text); !slices.Contains(got, step) || slices.Contains(got, "overlay") {
			t.Errorf("%s carries %v", file, got)
		}
	}
}

// A baked default flow takes the built-in one's place, so the edition may cut
// a skill only the built-in flow names.
func TestEditionBuildCutsPlanUnderABakedDefaultFlow(t *testing.T) {
	t.Parallel()

	const skills = "skills: [ship, ci, catchup, finish, start, status]\n"

	root, manifest := manifestRepo(t, skills)
	if _, err := runApp(t, "edition", "build", "--manifest", manifest, "--source", root).outErr(); err == nil ||
		!strings.Contains(err.Error(), "the built-in flow") {
		t.Fatalf("with no baked flow: err = %v", err)
	}

	root, manifest = manifestRepo(t, skills+"facts: {flows: {default: implement pr finish}}\n")
	runApp(t, "edition", "build", "--manifest", manifest, "--source", root).must(t)
}

func TestEditionBuildFromAManifestRefuses(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name, extra, want string
		args              func(root, manifest string) []string
	}{
		{
			"a cut flag beside it", "", "--name with --manifest",
			func(root, m string) []string { return []string{"--manifest", m, "--source", root, "--name", "x"} },
		},
		{
			"a fact outside its vocabulary", "facts: {visibility: secret}\n", "visibility",
			func(root, m string) []string { return []string{"--manifest", m, "--source", root} },
		},
		{
			"a fact no edition bakes", "facts: {edition: acme}\n", "each repo's own mark",
			func(root, m string) []string { return []string{"--manifest", m, "--source", root} },
		},
		{
			"a baked flow over a cut skill",
			"skills: [plan, ship, ci, catchup, finish]\nfacts: {flows: {default: plan implement review pr}}\n",
			"review is a skill the edition cuts",
			func(root, m string) []string { return []string{"--manifest", m, "--source", root} },
		},
		{
			"shared headings with frontmatter", "project: prose/e2e.md\n", "opens with frontmatter",
			func(root, m string) []string {
				_ = os.WriteFile(
					filepath.Join(filepath.Dir(m), "prose", "e2e.md"),
					[]byte("---\nvisibility: public\n---\n"),
					0o644,
				)

				return []string{"--manifest", m, "--source", root}
			},
		},
		{
			"a shared heading project.md does not know", "project: prose/shared.md\n", "is not a project.md heading",
			func(root, m string) []string {
				_ = os.WriteFile(
					filepath.Join(filepath.Dir(m), "prose", "shared.md"),
					[]byte("## Gaurdrails\n\nNever log a token.\n"),
					0o644,
				)

				return []string{"--manifest", m, "--source", root}
			},
		},
		{
			"an overlay for a step the edition lacks", "overlays: {nosuch: prose/e2e.md}\n", "no step named nosuch",
			func(root, m string) []string { return []string{"--manifest", m, "--source", root} },
		},
		{
			"an overlay no kept skill carries",
			"skills: [plan, ship, ci, catchup, finish]\noverlays: {brainstorm: prose/e2e.md}\n",
			"carries brainstorm",
			func(root, m string) []string { return []string{"--manifest", m, "--source", root} },
		},
		{
			"an unknown fact", "facts: {visibilty: public}\n", "visibilty",
			func(root, m string) []string { return []string{"--manifest", m, "--source", root} },
		},
		{
			"an out over the manifest", "", "which the build would replace",
			func(root, m string) []string {
				return []string{"--manifest", m, "--source", root, "--out", filepath.Dir(m)}
			},
		},
		{
			// the test binary is a development build, so it would hand the build to the pinned release
			"a pin before manifest builds", "", "cannot build from a manifest",
			func(_, m string) []string {
				body, _ := os.ReadFile(m)
				_ = os.WriteFile(m, regexp.MustCompile(`f10: \S+`).ReplaceAll(body, []byte("f10: 0.77.0")), 0o644)

				return []string{"--manifest", m}
			},
		},
		{
			"a source at another release", "", "the manifest pins 0.0.1",
			func(root, m string) []string {
				body, _ := os.ReadFile(m)
				pin, _ := edition.SourceVersion(root)
				_ = os.WriteFile(m, bytes.Replace(body, []byte("f10: "+pin), []byte("f10: 0.0.1"), 1), 0o644)

				return []string{"--manifest", m, "--source", root}
			},
		},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()

			root, manifest := manifestRepo(t, c.extra)

			_, err := runApp(t, append([]string{"edition", "build"}, c.args(root, manifest)...)...).outErr()
			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Fatalf("err = %v, want %q", err, c.want)
			}
		})
	}
}
