package projectload_test

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"testing"

	"github.com/amberpixels/f10/cli/internal/edition"
	"github.com/amberpixels/f10/cli/internal/gitx"
	"github.com/amberpixels/f10/cli/internal/projectload"
	"github.com/amberpixels/f10/cli/internal/state"
	"github.com/amberpixels/f10/cli/internal/testkit"
)

// A loadFixture is one case's directories, all under base so its paths
// normalise to one token.
type loadFixture struct {
	t      *testing.T
	base   string
	home   string
	repo   string
	ctx    context.Context
	hidden []string // values a golden file cannot hold, such as a sha
}

func newLoadFixture(t *testing.T) *loadFixture {
	t.Helper()

	base := gitx.Resolved(t.TempDir())
	fx := &loadFixture{t: t, base: base, home: filepath.Join(base, "home"), ctx: t.Context()}

	fx.mkdir(fx.home)
	t.Setenv("HOME", fx.home)

	// a fixed name, because the load derives the task id prefix from it
	fx.repo = testkit.InitRepo(t, filepath.Join(base, "acme"), "main").Dir
	fx.git(fx.repo, "commit", "--allow-empty", "-q", "-m", "init")

	return fx
}

func (fx *loadFixture) git(dir string, args ...string) string {
	fx.t.Helper()

	return testkit.Git(fx.t, dir, args...)
}

func (fx *loadFixture) mkdir(dir string) {
	fx.t.Helper()

	if err := os.MkdirAll(dir, 0o750); err != nil {
		fx.t.Fatal(err)
	}
}

func (fx *loadFixture) write(path, body string) {
	fx.t.Helper()
	fx.mkdir(filepath.Dir(path))

	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		fx.t.Fatal(err)
	}
}

// instr writes a checkout's instruction files.
func (fx *loadFixture) instr(root string, files map[string]string) {
	fx.t.Helper()

	for name, body := range files {
		fx.write(filepath.Join(root, ".f10", "instructions", name), body)
	}
}

func (fx *loadFixture) worktree() string {
	fx.t.Helper()

	wt := filepath.Join(fx.base, "acme-wt")
	fx.git(fx.repo, "worktree", "add", "-q", wt, "-b", "wt")

	return wt
}

// baked is a built plugin of the acme edition that bakes a project.md.
func (fx *loadFixture) baked() string {
	fx.t.Helper()

	root := filepath.Join(fx.base, "plugin")
	fx.write(filepath.Join(root, ".edition"), "name: acme\nbaked: true\n")
	fx.write(filepath.Join(root, "instructions", "project.md"),
		"---\nmerge_method: squash\n---\n## Guardrails\n\nNever log a token.\n")

	return root
}

// runAs makes the load run as a built plugin of the edition would: the
// process's edition, its plugin root and the context all name it.
func (fx *loadFixture) runAs(name string) {
	fx.t.Helper()

	was := edition.Process()
	fx.t.Cleanup(func() { edition.SetProcess(was) })
	edition.SetProcess(edition.Of(name))

	fx.t.Setenv(edition.RootEnv, fx.baked())
	fx.ctx = edition.With(fx.ctx, edition.Of(name))
}

// conflict leaves the repo with two branches that change one file.
func (fx *loadFixture) conflict() {
	fx.t.Helper()

	file := filepath.Join(fx.repo, "a.txt")
	fx.write(file, "base\n")
	fx.git(fx.repo, "add", "a.txt")
	fx.git(fx.repo, "commit", "-q", "-m", "base")
	fx.git(fx.repo, "checkout", "-q", "-b", "other")
	fx.write(file, "theirs\n")
	fx.git(fx.repo, "commit", "-q", "-am", "theirs")
	fx.git(fx.repo, "checkout", "-q", "-")
	fx.write(file, "ours\n")
	fx.git(fx.repo, "commit", "-q", "-am", "ours")

	fx.hidden = append(fx.hidden, strings.TrimSpace(fx.git(fx.repo, "rev-parse", "--short", "other")))
}

// stops runs a git command that must stop on a conflict.
func (fx *loadFixture) stops(args ...string) {
	fx.t.Helper()

	cmd := exec.CommandContext(fx.t.Context(), "git", args...)
	cmd.Dir = fx.repo

	if out, err := cmd.CombinedOutput(); err == nil {
		fx.t.Fatalf("git %s succeeded, expected a conflict:\n%s", strings.Join(args, " "), out)
	}
}

func (fx *loadFixture) load(cwd string, args ...string) string {
	fx.t.Helper()

	out := projectload.Render(fx.ctx, cwd, projectload.ParseArgs(args))
	out = strings.ReplaceAll(out, fx.base, "<TMP>")

	for _, h := range fx.hidden {
		out = strings.ReplaceAll(out, h, "<sha>")
	}

	return out
}

const plainProject = "---\nvisibility: stealth\n---\n# acme\n\n## Verify\n\n`make lint`\n"

// The golden files were frozen from the shell script that printed the load
// before the binary did, so a difference is fixed in the code. -update is
// for a deliberate change to the load's text.
func TestProjectLoadGolden(t *testing.T) {
	cases := []struct {
		name  string
		args  []string
		setup func(fx *loadFixture) string // returns the dir the load runs in
	}{
		{
			name: "single-layer",
			args: []string{"plan", "review"},
			setup: func(fx *loadFixture) string {
				fx.instr(fx.repo, map[string]string{
					"project.md": plainProject,
					"plan.md":    "Plan in two stages.\n",
					"deploy.md":  "Deploy by hand.\n",
				})
				fx.git(fx.repo, "remote", "add", "origin", "git@github.com:acme/acme.git")
				fx.write(filepath.Join(fx.repo, "go.mod"), "module acme\n")
				fx.write(filepath.Join(fx.repo, "package.json"), "{}\n")
				fx.write(filepath.Join(fx.repo, "acme.gemspec"), "")
				fx.write(filepath.Join(fx.repo, ".f10", "plans", "AC-1.md"), "# plan\n")
				fx.write(filepath.Join(fx.repo, ".f10", "plans", "AC-2.md"), "# plan\n")

				return fx.repo
			},
		},
		{
			name: "worktree-extends",
			args: []string{"plan", "review"},
			setup: func(fx *loadFixture) string {
				fx.instr(fx.repo, map[string]string{"project.md": plainProject, "plan.md": "Main's plan overlay.\n"})
				wt := fx.worktree()
				fx.instr(wt, map[string]string{
					"project.md": "## Verify\n\n`go test ./...`\n",
					"plan.md":    "The worktree's plan overlay.\n",
					"review.md":  "The worktree's review overlay.\n",
				})

				return wt
			},
		},
		{
			name: "worktree-replaces",
			args: []string{"plan"},
			setup: func(fx *loadFixture) string {
				fx.instr(fx.repo, map[string]string{"project.md": plainProject, "plan.md": "Main's plan overlay.\n"})
				wt := fx.worktree()
				fx.instr(wt, map[string]string{"project.md": "---\nlayering: replaces\n---\n# Go rewrite\n"})

				return wt
			},
		},
		{
			name: "worktree-fallback",
			args: []string{"plan"},
			setup: func(fx *loadFixture) string {
				fx.instr(fx.repo, map[string]string{"project.md": plainProject, "plan.md": "Main's plan overlay.\n"})

				return fx.worktree()
			},
		},
		{
			name: "edition-baked",
			args: []string{"plan"},
			setup: func(fx *loadFixture) string {
				fx.runAs("acme")
				fx.instr(fx.repo, map[string]string{"project.md": plainProject})

				return fx.repo
			},
		},
		{
			name: "edition-baked-no-instructions",
			args: []string{"plan"},
			setup: func(fx *loadFixture) string {
				fx.runAs("acme")

				return fx.repo
			},
		},
		{
			name: "edition-claimed",
			args: []string{"plan"},
			setup: func(fx *loadFixture) string {
				edition.RecordRoot(state.DirOf(edition.Of("acme")), edition.Of("acme"), fx.baked())
				fx.instr(fx.repo, map[string]string{"project.md": "---\nedition: acme\n---\n# acme\n"})

				return fx.repo
			},
		},
		{
			name: "overlays",
			args: []string{"--overlays", "standup", "plan", "review"},
			setup: func(fx *loadFixture) string {
				fx.instr(fx.repo, map[string]string{
					"project.md": plainProject,
					"standup.md": "Main's standup overlay.\n",
					"plan.md":    "Main's plan overlay.\n",
				})
				wt := fx.worktree()
				fx.instr(wt, map[string]string{"standup.md": "The worktree's standup overlay.\n"})

				return wt
			},
		},
		{
			name:  "overlays-none",
			args:  []string{"--overlays", "standup"},
			setup: func(fx *loadFixture) string { return fx.repo },
		},
		{
			name: "absent",
			args: []string{"plan"},
			setup: func(fx *loadFixture) string {
				fx.git(fx.repo, "remote", "add", "origin", filepath.Join(fx.base, "bare.git"))

				return fx.repo
			},
		},
		{
			name: "out-of-tree",
			args: []string{"plan"},
			setup: func(fx *loadFixture) string {
				root := filepath.Join(fx.home, ".f10", "acme")
				fx.write(filepath.Join(root, "instructions", "project.md"), plainProject)
				fx.write(filepath.Join(root, "plans", "AC-1.md"), "# plan\n")

				return fx.repo
			},
		},
		{
			name: "nested",
			args: []string{"plan"},
			setup: func(fx *loadFixture) string {
				fx.instr(fx.repo, map[string]string{"project.md": plainProject})
				fx.git(fx.repo, "remote", "add", "origin", "https://git.example.com/acme/acme.git")
				sub := filepath.Join(fx.repo, "svc")
				fx.instr(sub, map[string]string{"project.md": "# nested\n"})
				fx.write(filepath.Join(sub, "Gemfile"), "")

				return sub
			},
		},
		{
			name: "no-steps",
			setup: func(fx *loadFixture) string {
				fx.instr(fx.repo, map[string]string{"project.md": plainProject, "plan.md": "Main's plan overlay.\n"})

				return fx.repo
			},
		},
		{
			name: "stale-flag",
			args: []string{"--conventions", "plan", "-x"},
			setup: func(fx *loadFixture) string {
				fx.instr(fx.repo, map[string]string{"project.md": plainProject})

				return fx.repo
			},
		},
		{
			name: "no-frontmatter",
			args: []string{"plan"},
			setup: func(fx *loadFixture) string {
				fx.instr(fx.repo, map[string]string{"project.md": "# acme\n\nNo frontmatter here."})

				return fx.repo
			},
		},
		{
			name: "merge-in-progress",
			args: []string{"catchup"},
			setup: func(fx *loadFixture) string {
				fx.conflict()
				fx.stops("merge", "other")

				return fx.repo
			},
		},
		{
			name: "rebase-in-progress",
			setup: func(fx *loadFixture) string {
				fx.conflict()
				fx.stops("rebase", "other")

				return fx.repo
			},
		},
		{
			name: "facts-unknown-key",
			args: []string{"plan", "review"},
			setup: func(fx *loadFixture) string {
				fx.instr(fx.repo, map[string]string{"project.md": "---\nbogus: 1\n---\n# acme\n"})
				fx.write(filepath.Join(fx.repo, "justfile"), "lint:\n    true\n")

				return fx.repo
			},
		},
		{
			name: "facts-broken-yaml",
			args: []string{"plan"},
			setup: func(fx *loadFixture) string {
				fx.instr(fx.repo, map[string]string{"project.md": "---\nflows: [\n---\n# acme\n"})
				fx.write(filepath.Join(fx.repo, "justfile"), "lint:\n    true\n")

				return fx.repo
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			fx := newLoadFixture(t)
			got := fx.load(tc.setup(fx), tc.args...)
			golden := filepath.Join("testdata", "load", tc.name+".golden")

			if *testkit.UpdateGolden {
				if err := os.MkdirAll(filepath.Dir(golden), 0o750); err != nil {
					t.Fatal(err)
				}

				if err := os.WriteFile(golden, []byte(got), 0o600); err != nil {
					t.Fatal(err)
				}

				return
			}

			want, err := os.ReadFile(golden)
			if err != nil {
				t.Fatal(err)
			}

			if got != string(want) {
				t.Errorf("the load differs from %s:\n--- got ---\n%s\n--- want ---\n%s", golden, got, want)
			}
		})
	}
}

// hasLine says whether any whole line of out opens with prefix.
func hasLine(out, prefix string) bool {
	for l := range strings.SplitSeq(out, "\n") {
		if strings.HasPrefix(l, prefix) {
			return true
		}
	}

	return false
}

func TestProjectLoadInProgressLine(t *testing.T) {
	t.Run("at rest", func(t *testing.T) {
		fx := newLoadFixture(t)
		fx.conflict()

		if out := fx.load(fx.repo, "catchup"); hasLine(out, "in progress: ") {
			t.Fatalf("a tree at rest printed an in-progress line:\n%s", out)
		}
	})

	// A pull into conflicts merges a remote-tracking branch. origin/HEAD points
	// at the same commit and must not be the name printed.
	t.Run("merge with a remote-tracking branch", func(t *testing.T) {
		fx := newLoadFixture(t)
		fx.conflict()

		clone := filepath.Join(fx.base, "clone")
		fx.git(fx.base, "clone", "-q", fx.repo, clone)

		fx.write(filepath.Join(fx.repo, "a.txt"), "upstream\n")
		fx.git(fx.repo, "commit", "-q", "-am", "upstream")
		fx.write(filepath.Join(clone, "a.txt"), "clone\n")
		fx.git(clone, "-c", "user.name=t", "-c", "user.email=t@t", "commit", "-q", "-am", "clone")
		fx.git(clone, "fetch", "-q")

		// a merge with no committer identity refuses before it starts
		cmd := exec.CommandContext(
			t.Context(),
			"git",
			"-c",
			"user.name=t",
			"-c",
			"user.email=t@t",
			"merge",
			"origin/main",
		)
		cmd.Dir = clone

		if out, err := cmd.CombinedOutput(); err == nil {
			t.Fatalf("the merge succeeded, expected a conflict:\n%s", out)
		}

		upstream := strings.TrimSpace(fx.git(fx.repo, "rev-parse", "--short", "main"))
		want := "in progress: merge with origin/main (" + upstream + "), 1 unmerged file"

		if out := projectload.Render(fx.ctx, clone, projectload.Args{}); !hasLine(out, want) {
			t.Errorf("want the line %q in:\n%s", want, out)
		}
	})
}

// The repo's own `edition:` key picks the baked layer the load prints, as
// YAML allows the key to be written, and only a name that is an edition's.
func TestProjectLoadFollowsTheReposClaim(t *testing.T) {
	for _, tc := range []struct {
		name, key string
		want      bool
	}{
		{"quoted", `edition: "acme"`, true},
		{"commented", "edition: acme # the team's", true},
		{"no edition name", "edition: ../elsewhere", false},
		{"another edition", "edition: other", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fx := newLoadFixture(t)
			plugin := fx.baked()
			edition.RecordRoot(state.DirOf(edition.Of("acme")), edition.Of("acme"), plugin)
			// a key that is no edition name never becomes a path to a record
			fx.write(
				filepath.Join(fx.home, ".claude", "elsewhere", "state", "plugin-root.elsewhere"),
				plugin+"\nbaked\n",
			)
			fx.instr(fx.repo, map[string]string{"project.md": "---\n" + tc.key + "\n---\n"})

			if got := hasLine(fx.load(fx.repo, "plan"), "--- layer: edition ("); got != tc.want {
				t.Errorf("%s: edition layer printed = %v, want %v", tc.key, got, tc.want)
			}
		})
	}
}

// includeStepRe finds the steps a skill's include fences name.
var includeStepRe = regexp.MustCompile(`steps/([a-z][a-z-]*)\.md`)

// Claude Code spills a `!` line's output past 30,000 characters to a file.
// So the project load a skill's facts line prints stays under 25,000 in a
// repo with no instructions, which leaves room for a real project's
// project.md and overlays.
func TestProjectLoadsFitOneOutput(t *testing.T) {
	const budget = 25000

	_, file, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("cannot locate this source file")
	}

	root := filepath.Join(filepath.Dir(file), "..", "..", "..")

	skills, err := filepath.Glob(filepath.Join(root, "skills", "*", "SKILL.md"))
	if err != nil || len(skills) == 0 {
		t.Fatalf("no skills under %s: %v", root, err)
	}

	fx := newLoadFixture(t)

	for _, f := range skills {
		data, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}

		var steps []string

		for line := range strings.SplitSeq(string(data), "\n") {
			if strings.HasPrefix(line, "<!-- edition: include ") {
				for _, m := range includeStepRe.FindAllStringSubmatch(line, -1) {
					steps = append(steps, m[1])
				}
			}
		}

		out := projectload.Render(fx.ctx, fx.repo, projectload.Args{Steps: steps})
		if n := len([]rune(out)); n > budget {
			rel, _ := filepath.Rel(root, f)
			t.Errorf("%s: its project load prints %d characters, over the %d budget", rel, n, budget)
		}
	}
}

// A glob character in the checkout's path is part of the path, so the
// listings still find their files.
func TestProjectLoadInAPathWithGlobCharacters(t *testing.T) {
	fx := newLoadFixture(t)

	repo := testkit.InitRepo(t, filepath.Join(fx.base, "w[ork]", "acme"), "main").Dir
	fx.instr(repo, map[string]string{"project.md": plainProject, "plan.md": "Plan.\n"})
	fx.write(filepath.Join(repo, ".f10", "plans", "AC-1.md"), "# plan\n")
	fx.write(filepath.Join(repo, "acme.gemspec"), "")

	out := fx.load(repo)

	for _, want := range []string{
		"instructions files: main: plan.md, project.md",
		"stack signal: *.gemspec present",
		"existing plans: 1 file(s) in ",
	} {
		if !hasLine(out, want) {
			t.Errorf("want the line %q in:\n%s", want, out)
		}
	}
}
