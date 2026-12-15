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

	"github.com/urfave/cli/v3"

	hookcmd "github.com/amberpixels/f10/cli/internal/command/hook"
	"github.com/amberpixels/f10/cli/internal/edition"
	"github.com/amberpixels/f10/cli/internal/gitx/gitxtest"
)

// nameLiteral is a skill, a CLI command, a message prefix or a bin/ script
// written with f10's own name, which an edition renames: it comes from
// internal/edition instead.
var nameLiteral = regexp.MustCompile(`/f10:|\bf10 [a-z]|\bf10: |\bf10 · |^f10$|\bf10-[a-z-]+\.sh\b`)

// keptLiterals are the literals that stay f10's under every edition, by file
// and text: protocol the steps' prose matches, and package-level values
// built before main reads the edition.
var keptLiterals = map[string][]string{
	// the marker the project load prints, which the hook matches, and the
	// host name a ledger event records, which no edition may change
	"internal/observe/bash.go": {"=== f10 project @", "f10"},
	// dist/f10 is the default edition's build, whoever runs the lab
	"internal/command/lab/skills.go": {"f10"},
	// the MCP server's implementation name, which a client's config keys on
	"internal/mcp/mcp.go": {"f10"},
	// a script by the source's file name, which Part.Render maps to the edition's
	"internal/workbook/shared.go":     {"f10-state.sh"},
	"internal/workbook/steps_ship.go": {"f10-cleanup-check.sh"},
	// the project load's text is the same under every edition: its markers
	// are matched, and each plugin's bin/ holds f10 beside the edition's name
	"internal/projectload/projectload.go": {
		"=== f10 project @ %s ===",
		"=== end f10 project (nothing was fetched, written, or created) ===",
		"=== f10 overlays @ %s (%s) ===",
		"=== end f10 overlays ===",
		"ABSENT - no .f10/instructions/ found. Infer from the signals below; suggest `f10 init`,",
		"--- agent profiles (f10 agents; a step with a kind-scoped key prints a line per kind) ---",
		"note: f10 agents failed (above); every step runs on the kind's default",
		"applies where project.md declares no id format; `f10 init` freezes it)",
	},
	// read from an installed release's skill, which names f10 whatever runs the diff
	"internal/skilldiff/skilldiff.go": {`(?:f10-load-project\.sh|f10 project load)((?: +[a-z][a-z-]*)+)`},
	// sentinel errors, compared with errors.Is
	"internal/drive/batch.go": {"no stopped batch in this project: f10 status --batches lists every batch"},
	// with the daemon's run dir, one for every edition
	"internal/daemon/proto.go":   {"no f10 daemon is running", "f10"},
	"internal/daemon/serve.go":   {"an f10 daemon is already running"},
	"internal/daemon/other.go":   {"the f10 daemon needs a unix system", "an f10 daemon is already running"},
	"internal/remote/service.go": {"f10 remote install supports macOS (launchd) and Linux (systemd)", "[Unit]"},
	"internal/apiclient/apiclient.go": {
		"the running f10 daemon predates this f10's calls: f10 daemon stop replaces it",
		"no f10 daemon runs batches in this process: f10 start runs them",
	},
	// package-level tables of what a tracker capability serves
	"internal/projectload/agentline.go": {"the task's agent (f10 start)"},
	"internal/projectload/verify.go": {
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
	cliDir := filepath.Join(filepath.Dir(file), "..", "..")

	var found []string

	for _, dir := range []string{"internal", filepath.Join("cmd", "f10")} {
		err := filepath.WalkDir(filepath.Join(cliDir, dir), func(path string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}

			rel, _ := filepath.Rel(cliDir, path)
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

// publishRepo is an edition's repo cloned from an empty origin, with a
// manifest and one team step, nothing committed yet.
func publishRepo(t *testing.T) (gitxtest.Repo, string, string) {
	t.Helper()

	root := filepath.Join("..", "..", "..")

	pin, err := edition.SourceVersion(root)
	if err != nil {
		t.Fatal(err)
	}

	r := gitxtest.Clone(t, "acme-edition")
	// the command commits with the developer's git config, so signing is off here
	r.Git("config", "commit.gpgsign", "false")

	write := func(rel, body string) {
		t.Helper()

		path := filepath.Join(r.Dir, rel)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}

		if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	write("prose/e2e.md", "# Step · e2e - run the browser suite\n")
	write("edition.yaml", "name: acme\nf10: "+pin+"\nversion: 9.0.0 # ours\nsteps: [prose/e2e.md]\n")

	return r, root, filepath.Join(r.Dir, "edition.yaml")
}

func publish(t *testing.T, root, manifest string, args ...string) appRun {
	t.Helper()

	return runApp(t, append([]string{"edition", "publish", "--manifest", manifest, "--source", root}, args...)...)
}

func TestEditionPublishLocally(t *testing.T) {
	t.Parallel()

	r, root, manifest := publishRepo(t)

	got := publish(t, root, manifest).must(t)

	// the temp dir may sit behind a symlink, and git names the real path
	top := strings.TrimSpace(r.Git("rev-parse", "--show-toplevel"))

	for _, want := range []string{"/plugin marketplace add " + top, "/plugin install acme@acme"} {
		if !strings.Contains(got, want) {
			t.Errorf("the report has no %q:\n%s", want, got)
		}
	}

	data, err := os.ReadFile(filepath.Join(r.Dir, edition.MarketplaceFile))
	if err != nil || !strings.Contains(string(data), `"source": "./dist/acme"`) {
		t.Errorf("marketplace.json = %s, %v; want the build as its source", data, err)
	}

	if log := r.Git("log", "--all", "--oneline"); strings.TrimSpace(log) != "" {
		t.Errorf("a local publish committed:\n%s", log)
	}
}

func TestEditionPublishPushes(t *testing.T) {
	t.Parallel()

	r, root, manifest := publishRepo(t)
	head := func(ref string) string { return strings.TrimSpace(r.Git("rev-parse", ref)) }
	version := func() string {
		v, err := edition.SourceVersion(filepath.Join(r.Dir, "dist", "acme"))
		if err != nil {
			t.Fatal(err)
		}

		return v
	}

	r.Commit("2026-11-01T08:00:00Z", "AUTHORS", "us\n", "authors")

	// a push that fails leaves the commit made, and the rerun still names the install
	url := strings.TrimSpace(r.Git("remote", "get-url", "origin"))
	r.Git("remote", "remove", "origin")

	if _, err := publish(
		t,
		root,
		manifest,
		"--push",
	).outErr(); err == nil ||
		!strings.Contains(err.Error(), "no origin remote") {
		t.Fatalf("a publish with no origin = %v, want the refusal", err)
	}

	r.Git("remote", "add", "origin", url)

	// a first publish keeps the manifest's version and names the install
	got := publish(t, root, manifest, "--push").must(t)
	if version() != "9.0.0" || head("origin/main") != head("HEAD") {
		t.Fatalf("first publish: version %s, origin/main %s, HEAD %s", version(), head("origin/main"), head("HEAD"))
	}

	if !strings.Contains(got, "/plugin marketplace add ") || !strings.Contains(got, "/plugin install acme@acme") {
		t.Errorf("the first report names no install:\n%s", got)
	}

	// a changed edition is bumped, and only its own files are committed
	if err := os.WriteFile(
		filepath.Join(r.Dir, "prose", "e2e.md"),
		[]byte("# Step · e2e - run both suites\n"),
		0o644,
	); err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(filepath.Join(r.Dir, "notes.txt"), []byte("mine\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	// an unstaged edit opens git's status line with a space, and sorts first
	if err := os.WriteFile(filepath.Join(r.Dir, "AUTHORS"), []byte("us all\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	got = publish(t, root, manifest, "--push").must(t)
	if version() != "9.0.1" {
		t.Errorf("second publish: version %s, want 9.0.1", version())
	}

	if body, _ := os.ReadFile(manifest); !strings.Contains(string(body), "version: 9.0.1 # ours") {
		t.Errorf("the manifest's version line reads:\n%s", body)
	}

	if files := r.Git("show", "--name-only", "--format=", "HEAD"); strings.Contains(files, "notes.txt") ||
		!strings.Contains(files, "dist/acme/.claude-plugin/plugin.json") || !strings.Contains(files, "edition.yaml") {
		t.Errorf("the commit holds:\n%s", files)
	}

	for _, want := range []string{" AUTHORS,", "notes.txt", "claude plugin update acme@acme", "/plugin marketplace update acme"} {
		if !strings.Contains(got, want) {
			t.Errorf("the second report has no %q:\n%s", want, got)
		}
	}

	// nothing changed: no commit, and --stable promotes what is published
	before := head("HEAD")

	got = publish(t, root, manifest, "--push", "--stable").must(t)

	if head("HEAD") != before || head("origin/stable") != before {
		t.Errorf("promote: HEAD %s, origin/stable %s, want both %s", head("HEAD"), head("origin/stable"), before)
	}

	// stable's first publish names its install, though main was published before
	if !strings.Contains(got, "#stable`, then `/plugin install acme@acme`") {
		t.Errorf("the first promote names no install from stable:\n%s", got)
	}

	if again := publish(t, root, manifest, "--push", "--stable").must(t); strings.Contains(again, "#stable") {
		t.Errorf("a second promote names the install again:\n%s", again)
	}

	// --bump and --version name the next version themselves
	for _, c := range []struct{ flag, value, want string }{{"--bump", "minor", "9.1.0"}, {"--version", "12.0.0", "12.0.0"}} {
		if err := os.WriteFile(
			filepath.Join(r.Dir, "prose", "e2e.md"),
			[]byte("# Step · e2e - "+c.want+"\n"),
			0o644,
		); err != nil {
			t.Fatal(err)
		}

		publish(t, root, manifest, "--push", c.flag, c.value).must(t)

		if version() != c.want {
			t.Errorf("%s %s: version %s, want %s", c.flag, c.value, version(), c.want)
		}
	}

	if head("origin/stable") != before {
		t.Errorf("a publish without --stable moved stable to %s", head("origin/stable"))
	}
}

// The keep rule a refusal asks for is committed with the build it keeps, or
// a teammate's clone would ignore part of the plugin again.
func TestEditionPublishCommitsTheKeepRule(t *testing.T) {
	t.Parallel()

	r, root, manifest := publishRepo(t)
	ignore := filepath.Join(r.Dir, ".gitignore")

	if err := os.WriteFile(ignore, []byte("bin/\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	if _, err := publish(t, root, manifest, "--push").outErr(); err == nil ||
		!strings.Contains(err.Error(), "!/dist/acme/**") {
		t.Fatalf("a publish under an ignore rule = %v, want the refusal naming the keep rule", err)
	}

	if err := os.WriteFile(ignore, []byte("bin/\n!/dist/acme/**\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	publish(t, root, manifest, "--push").must(t)

	files := r.Git("show", "--name-only", "--format=", "HEAD")
	if !strings.Contains(files, ".gitignore") || !strings.Contains(files, "dist/acme/bin/acme") {
		t.Errorf("the commit holds:\n%s\nwant .gitignore and the build's bin/", files)
	}

	// once the rule is committed the file is the repo's own again
	head := strings.TrimSpace(r.Git("rev-parse", "HEAD"))

	if err := os.WriteFile(ignore, []byte("bin/\n!/dist/acme/**\ntmp/\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	publish(t, root, manifest, "--push").must(t)

	if now := strings.TrimSpace(r.Git("rev-parse", "HEAD")); now != head {
		t.Errorf(
			"a later edit to .gitignore alone made a commit: %s",
			r.Git("show", "--name-only", "--format=%s", "HEAD"),
		)
	}
}

func TestEditionPublishRefuses(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name, want string
		prepare    func(t *testing.T, r gitxtest.Repo, manifest string)
		args       []string
	}{
		{name: "--version that is no version", want: "is not a version", args: []string{"--push", "--version", "next"}},
		{
			name: "--bump on a first publish",
			want: "nothing is published yet",
			args: []string{"--push", "--bump", "minor"},
		},
		{
			name: "--bump with nothing changed",
			want: "there is nothing to version",
			args: []string{"--push", "--bump", "minor"},
			prepare: func(t *testing.T, _ gitxtest.Repo, manifest string) {
				t.Helper()

				publish(t, filepath.Join("..", "..", ".."), manifest, "--push").must(t)
			},
		},
		{name: "--stable alone", want: "--stable without --push", args: []string{"--stable"}},
		{
			name: "--bump with --version",
			want: "--bump with --version",
			args: []string{"--push", "--bump", "minor", "--version", "9.9.9"},
		},
		{
			name: "a rule that ignores one directory of the build",
			want: "dist/acme/bin/acme",
			args: []string{"--push"},
			prepare: func(t *testing.T, r gitxtest.Repo, _ string) {
				t.Helper()

				if err := os.WriteFile(filepath.Join(r.Dir, ".gitignore"), []byte("bin/\n"), 0o644); err != nil {
					t.Fatal(err)
				}
			},
		},
		{
			name: "a detached HEAD", want: "is on no branch", args: []string{"--push"},
			prepare: func(_ *testing.T, r gitxtest.Repo, _ string) {
				r.Commit("2026-11-01T08:00:00Z", "a", "1", "first")
				r.Git("checkout", "-q", "--detach")
			},
		},
		{
			name: "a version not above the published one", want: "is not above the published 9.0.0",
			args: []string{"--push", "--version", "9.0.0"},
			prepare: func(t *testing.T, r gitxtest.Repo, manifest string) {
				t.Helper()

				publish(t, filepath.Join("..", "..", ".."), manifest, "--push").must(t)

				if err := os.WriteFile(
					filepath.Join(r.Dir, "prose", "e2e.md"),
					[]byte("# Step · e2e - again\n"),
					0o644,
				); err != nil {
					t.Fatal(err)
				}
			},
		},
		{
			name: "a reserved marketplace name", want: "set `marketplace.name`", args: nil,
			prepare: func(t *testing.T, _ gitxtest.Repo, manifest string) {
				t.Helper()

				body, _ := os.ReadFile(manifest)
				if err := os.WriteFile(
					manifest,
					bytes.Replace(body, []byte("name: acme"), []byte("name: inline"), 1),
					0o644,
				); err != nil {
					t.Fatal(err)
				}
			},
		},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()

			r, root, manifest := publishRepo(t)
			if c.prepare != nil {
				c.prepare(t, r, manifest)
			}

			_, err := publish(t, root, manifest, c.args...).outErr()
			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Fatalf("err = %v, want %q", err, c.want)
			}
		})
	}
}

// Another release's binary hands a manifest build to the pinned one, as an
// explicit build line that keeps the out and the source it was given.
func TestEditionBuildHandsOverToThePinnedRelease(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the stub is a shell script")
	}

	_, manifest := manifestRepo(t, "")

	body, err := os.ReadFile(manifest)
	if err != nil {
		t.Fatal(err)
	}

	pin := edition.FirstManifestRelease
	if err := os.WriteFile(
		manifest,
		regexp.MustCompile(`f10: \S+`).ReplaceAll(body, []byte("f10: "+pin)),
		0o644,
	); err != nil {
		t.Fatal(err)
	}

	cache, seen := t.TempDir(), filepath.Join(t.TempDir(), "args")
	stub := "#!/bin/sh\nprintf '%s\\n' \"$@\" > " + seen + "\n"

	if err := os.WriteFile(filepath.Join(cache, "f10-"+pin), []byte(stub), 0o755); err != nil {
		t.Fatal(err)
	}

	t.Setenv("F10_BIN_DIR", cache)

	out := filepath.Join(t.TempDir(), "built")
	runApp(t, "edition", "build", "--manifest", manifest, "--out", out).must(t)

	got, err := os.ReadFile(seen)
	if err != nil {
		t.Fatal(err)
	}

	abs, err := filepath.Abs(manifest)
	if err != nil {
		t.Fatal(err)
	}

	want := strings.Join([]string{"edition", "build", "--manifest", abs, "--out", out}, "\n") + "\n"
	if string(got) != want {
		t.Errorf("the pinned binary ran with:\n%s\nwant:\n%s", got, want)
	}
}

// Everything the binary prints under another edition names that edition: a
// refused flag, and the line that tells an agent its ask was answered, which
// the edition's prose matches by name. Not parallel: it sets the process
// edition.
func TestRefusalsAndTheAnswerLineNameTheEdition(t *testing.T) {
	was := edition.Process()
	t.Cleanup(func() { edition.SetProcess(was) })
	edition.SetProcess(edition.Of("acme"))

	_, err := runApp(t, "config", "--no-such-flag").outErr()
	if err == nil || !strings.HasPrefix(err.Error(), "acme: ") {
		t.Errorf("a flag error = %v, want it to open with acme: ", err)
	}

	if got := hookcmd.AnswerLine("1. merge now"); got != "acme: this reply answers your ask: 1. merge now" {
		t.Errorf("the answer line = %q", got)
	}
}

// --edition is read wherever it stands among the global flags, so a value
// after -C is the edition and is refused when it is no edition name, as it
// is in first position.
func TestEditionArg(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		args []string
		want string
	}{
		{[]string{"--edition", "acme", "config"}, "acme"},
		{[]string{"--edition=acme", "config"}, "acme"},
		{[]string{"-C", "/repo", "--edition", "acme", "--help"}, "acme"},
		{[]string{"--project", "/repo", "--edition=acme", "config"}, "acme"},
		{[]string{"-C=/repo", "--edition", "acme"}, "acme"},
		{[]string{"-C", "/repo", "--edition", "Bad Name", "config"}, "Bad Name"},
		{[]string{"-C", "--edition", "config"}, ""}, // -C's value, however it reads
		{[]string{"config", "--edition", "acme"}, ""},
		{[]string{"--", "--edition", "acme"}, ""},
		{[]string{"--edition"}, ""},
		{nil, ""},
	} {
		if got := editionArg(tc.args); got != tc.want {
			t.Errorf("editionArg(%q) = %q, want %q", tc.args, got, tc.want)
		}
	}

	if _, err := edition.Load(
		editionArg([]string{"-C", "/repo", "--edition", "Bad Name", "config"}),
		"",
		"",
	); err == nil {
		t.Error("a bad edition name after -C was not refused")
	}

	var takesValue []string

	for _, f := range buildApp().Flags {
		if _, isBool := f.(*cli.BoolFlag); !isBool {
			takesValue = append(takesValue, f.Names()...)
		}
	}

	slices.Sort(takesValue)

	if want := slices.Sorted(slices.Values(globalValueFlags)); !slices.Equal(takesValue, want) {
		t.Errorf("the root's value flags are %v, and editionArg skips the values of %v", takesValue, want)
	}
}

// The manifest docs/editions.md prints is one a team copies, so it must
// build: its commands list holds every command its skills run.
func TestTheDocumentedManifestBuilds(t *testing.T) {
	t.Parallel()

	root, manifest := manifestRepo(t, "")

	page, err := os.ReadFile(filepath.Join(root, "docs", "editions.md"))
	if err != nil {
		t.Fatal(err)
	}

	_, rest, found := strings.Cut(string(page), "## Building from a manifest")
	_, rest, fenced := strings.Cut(rest, "```yaml\n")

	example, _, closed := strings.Cut(rest, "```")
	if !found || !fenced || !closed {
		t.Fatal("docs/editions.md has no yaml example under Building from a manifest")
	}

	pin, err := edition.SourceVersion(root)
	if err != nil {
		t.Fatal(err)
	}

	// the example pins a release, and the test builds this checkout's source
	example = regexp.MustCompile(`(?m)^f10: \S+`).ReplaceAllString(example, "f10: "+pin)

	repo := filepath.Dir(manifest)
	for name, body := range map[string]string{
		"edition.yaml":     example,
		"prose/project.md": "# acme\n\n## Verify\n\n`make test`\n",
		"prose/plan.md":    "Plans name the service owner.\n",
	} {
		if err := os.WriteFile(filepath.Join(repo, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	runApp(t, "edition", "build", "--manifest", manifest, "--source", root).must(t)

	if _, err := os.Stat(filepath.Join(repo, "dist", "acme", "bin", "acme")); err != nil {
		t.Errorf("the example built no plugin: %v", err)
	}
}

// An eval run or a test moves the run state with F10_STATE_DIR, and the
// plugin root it records must move with it, or a temporary plugin's path
// lands in the user's own record.
func TestPluginRootIsRecordedInTheStateDir(t *testing.T) {
	home, dir, root := t.TempDir(), t.TempDir(), t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("F10_STATE_DIR", dir)
	t.Setenv(edition.RootEnv, root)

	if err := os.WriteFile(filepath.Join(root, ".edition"), []byte("name: acme\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	recordPluginRoot(edition.Of("acme"))

	if got, err := os.ReadFile(filepath.Join(dir, "acme.plugin-root")); err != nil || string(got) != root+"\n" {
		t.Errorf("the record in the state dir = %q, %v; want %s", got, err, root)
	}

	if entries, _ := os.ReadDir(filepath.Join(home, ".claude")); len(entries) > 0 {
		t.Errorf("the run wrote under the home's .claude: %v", entries)
	}
}
