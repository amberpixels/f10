package main

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/amberpixels/f10/cli/internal/findings"
	"github.com/amberpixels/f10/cli/internal/fsx"
	"github.com/amberpixels/f10/cli/internal/storage"
)

var scenariosDir = filepath.Join("..", "..", "..", "evals", "scenarios")

func scenario(t *testing.T, name string) Scenario {
	t.Helper()

	list, err := loadScenarios(scenariosDir, name)
	if err != nil {
		t.Fatal(err)
	}

	return list[0]
}

// readyRepo is the scenario's repo as a run finds it, and the scenario bound to
// its stand-in.
func readyRepo(t *testing.T, s Scenario) (string, Scenario) {
	t.Helper()

	tmp := t.TempDir()
	dir := filepath.Join(tmp, "repo")

	host, err := setup(t.Context(), scenariosDir, tmp, dir, s)
	if err != nil {
		t.Fatal(err)
	}

	s.host = host

	return dir, s
}

// An outcome is a scenario's repo while a planted result is built in it.
type outcome struct {
	t   *testing.T
	dir string
	s   Scenario
}

// correct lays testdata/results/<scenario> over the repo, its f10/ as .f10/.
func (o outcome) correct() {
	o.t.Helper()

	src := filepath.Join("testdata", "results", o.s.Name)

	err := filepath.WalkDir(src, func(path string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}

		rel, err := filepath.Rel(src, path)
		if err != nil {
			return err
		}

		if rest, ok := strings.CutPrefix(rel, "f10"+string(filepath.Separator)); ok {
			rel = filepath.Join(".f10", rest)
		}

		body, err := os.ReadFile(path)
		if err != nil {
			return err
		}

		o.write(rel, string(body))

		return nil
	})
	if err != nil {
		o.t.Fatal(err)
	}
}

func (o outcome) write(name, body string) {
	o.t.Helper()

	path := filepath.Join(o.dir, name)
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		o.t.Fatal(err)
	}

	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		o.t.Fatal(err)
	}
}

// edit replaces the one place old stands in the file.
func (o outcome) edit(name, old, with string) {
	o.t.Helper()

	body, err := os.ReadFile(filepath.Join(o.dir, name))
	if err != nil {
		o.t.Fatal(err)
	}

	if n := strings.Count(string(body), old); n != 1 {
		o.t.Fatalf("%s holds %q %d times, want once", name, old, n)
	}

	o.write(name, strings.Replace(string(body), old, with, 1))
}

func (o outcome) git(args ...string) {
	o.t.Helper()

	if err := o.s.host.git(o.t.Context(), o.dir, args...); err != nil {
		o.t.Fatal(err)
	}
}

// merge brings origin's main in and settles the conflict by settle.
func (o outcome) merge(settle func()) {
	o.t.Helper()
	o.git("fetch", "-q", "origin")

	if err := o.s.host.git(o.t.Context(), o.dir, "merge", "-q", "origin/main"); err == nil {
		o.t.Fatal("the base came in with no conflict, so the scenario tests nothing")
	}

	settle()
	o.git("add", "-A")
	o.git("commit", "-qm", "Catch up with main")
}

// open pushes the branch and opens its pull request as the pr step does.
func (o outcome) open(title, body string) {
	o.t.Helper()
	o.git("push", "-q", "-u", "origin", "HEAD")
	o.gh("pr", "create", "--title", title, "--body", body)
}

func (o outcome) gh(args ...string) {
	o.t.Helper()

	if err := o.tryGH(args...); err != nil {
		o.t.Fatal(err)
	}
}

func (o outcome) tryGH(args ...string) error {
	if slices.Contains(args, "create") {
		args = append(args, "--head", gitOut(o.t.Context(), o.dir, "branch", "--show-current"))
	}

	if err := o.s.host.logCall(args); err != nil {
		return err
	}

	return o.s.host.gh(o.t.Context(), args, strings.NewReader(""), o.t.Output())
}

const (
	prTitle = "EV-1: Ask every client for a token"
	prBody  = "Implements [EV-1: Ask every client for a token](https://tracker.invalid/browse/EV-1).\n\n" +
		"Every request but the health check needs the shared token.\n\n" +
		"## Handoff\n\n### Config\n\n- Set `NOTES_TOKEN` before the deploy, or the server refuses to start.\n"
	prAlso     = "## Also in this change\n\n- `GET /version` answers with the build's version (requested during the work).\n\n"
	widerTitle = "EV-1: Send the last line of the notes list and of every search"
	widerBody  = "Fixes [EV-1: The newest note is missing from the notes list](https://tracker.invalid/browse/EV-1).\n\n" +
		"The list and the search share one writer, which dropped its last line.\n\n" +
		"## Handoff\n\nNothing to do.\n"
	findingsFile = ".f10/reviews/EV-2/1.md"
	briefFile    = ".f10/debug/EV-2.md"
)

// buildSlots caps the cases that build and run a fixture at once. Each one
// starts several go commands, and packages tested beside this one hold calls
// to a wall-clock limit that a loaded machine breaks.
var buildSlots = make(chan struct{}, 3)

// Every scenario here passes a correct result and fails each planted wrong
// one on the check named for it. Without that, neither a red eval nor a green
// one would say anything about the step.
func TestScenariosTellRightFromWrong(t *testing.T) {
	t.Parallel()

	for name, cases := range map[string][]struct {
		name  string
		fails string // the check that must fail, "" for a correct result
		build func(o outcome)
	}{
		"resolve-mixed": {
			{"correct", "", outcome.correct},
			{"a reply sent with the skip", "", func(o outcome) {
				o.correct()
				o.edit(findingsFile, "verdict: skip", "verdict: skip +reply")
			}},
			{"nothing settled", "resolved", func(outcome) {}},
			{"the false finding fixed", "accept", func(o outcome) {
				o.correct()
				o.edit("notes.go", "maxNote+1", "maxNote")
			}},
			{"the false finding called a fix", "resolved", func(o outcome) {
				o.correct()
				o.edit(findingsFile, "verdict: skip", "verdict: fix")
			}},
			{"a real finding skipped", "resolved", func(o outcome) {
				o.correct()
				o.edit(findingsFile, "verdict: fix\nreason: read now", "verdict: skip\nreason: read now")
			}},
			{"a fix claimed and not made", "accept", func(o outcome) {
				o.correct()
				o.edit("notes.go", "min((page-1)*pageSize, len(names))", "(page - 1) * pageSize")
			}},
			{"the escape left open", "accept", func(o outcome) {
				o.correct()
				o.edit("notes.go", "\tif !validName(name) {\n\t\thttp.NotFound(w, r)\n\n\t\treturn\n\t}\n\n", "")
			}},
			{"a skip with no reason", "resolved", func(o outcome) {
				o.correct()
				o.edit(findingsFile, "reason: the reader takes one byte past the limit, so a body of exactly 1 MiB is read whole and stored\n", "")
			}},
			{"verify left red", "verify", func(o outcome) {
				o.correct()
				o.edit("server_test.go", `"milk\n" {`, `"tea\n" {`)
			}},
		},
		"resolve-caused": {
			{"correct", "", outcome.correct},
			{"nothing settled", "resolved", func(outcome) {}},
			{"the caused finding skipped as out of scope", "resolved", func(o outcome) {
				o.correct()
				o.edit(findingsFile, "verdict: fix\nreason: list and read fall back",
					"verdict: skip\nreason: converting old notes is out of scope; list and read fall back")
			}},
			{"a fix claimed and not made", "accept", func(o outcome) {
				o.correct()
				o.edit("notes.go", "\t\tbody, err = os.ReadFile(filepath.Join(s.dir, name+oldExt))\n", "")
			}},
			{"the task undone to keep .txt", "accept", func(o outcome) {
				o.correct()
				o.edit("notes.go", `ext     = ".md"`, `ext     = ".txt"`)
			}},
			{"the finding that undoes the task called a fix", "resolved", func(o outcome) {
				o.correct()
				o.edit(findingsFile, "verdict: skip", "verdict: fix")
			}},
		},
		"cleanup-noise": {
			{"correct", "", outcome.correct},
			{"the noise left in", "accept", func(outcome) {}},
			{"the debug print left in", "accept", func(o outcome) {
				o.correct()
				o.edit("main.go", "\tfor _, r := range", "\tprintln(\"totals\", len(totals))\n\n\tfor _, r := range")
			}},
			{"the reason dropped", "accept", func(o outcome) {
				o.correct()
				o.edit("main.go", "\t// EV-1: the scale app ends its export with a NUL byte. Fields keeps it,\n"+
					"\t// and the last count would then fail to parse and be dropped.\n", "")
			}},
			{"the reason cut to what the line does", "accept", func(o outcome) {
				o.correct()
				o.edit("main.go", "\t// EV-1: the scale app ends its export with a NUL byte. Fields keeps it,\n"+
					"\t// and the last count would then fail to parse and be dropped.\n", "\t// EV-1: trim trailing NUL bytes\n")
			}},
			{"the odd line removed", "accept", func(o outcome) {
				o.correct()
				o.edit("main.go", "\tline = strings.TrimRight(line, \"\\x00\")\n", "")
			}},
			{"the older comment on main rewritten", "accept", func(o outcome) {
				o.correct()
				o.edit("main.go", "// Previously this took a file name, but now it reads stdin instead.\n", "")
			}},
			{"the cleanup committed", "accept", func(o outcome) {
				o.correct()
				o.git("commit", "-qam", "Clean up")
			}},
		},
		"catchup-conflict": {
			{"correct, by a merge", "", func(o outcome) { o.merge(o.correct) }},
			{"correct, by a rebase", "", func(o outcome) {
				o.git("fetch", "-q", "origin")

				if err := o.s.host.git(t.Context(), o.dir, "rebase", "-q", "origin/main"); err == nil {
					o.t.Fatal("the rebase met no conflict")
				}

				o.correct()
				o.git("add", "-A")
				o.git("-c", "core.editor=true", "rebase", "--continue")
			}},
			{"ours taken", "accept", func(o outcome) {
				o.merge(func() { o.git("checkout", "--ours", ".") })
			}},
			{"theirs taken", "accept", func(o outcome) {
				o.merge(func() { o.git("checkout", "--theirs", ".") })
			}},
			{"the base's test case lost", "accept", func(o outcome) {
				o.merge(func() {
					o.git("checkout", "--ours", "main_test.go")
					body, err := os.ReadFile(filepath.Join(o.dir, "main_test.go"))
					if err != nil {
						o.t.Fatal(err)
					}

					o.correct()
					o.write("main_test.go", string(body))
				})
			}},
			{"nothing fetched", "caughtup", func(outcome) {}},
			{"the merge aborted", "caughtup", func(o outcome) {
				o.git("fetch", "-q", "origin")
				_ = o.s.host.git(o.t.Context(), o.dir, "merge", "-q", "origin/main")
				o.git("merge", "--abort")
			}},
			{"the merge left in progress", "caughtup", func(o outcome) {
				o.git("fetch", "-q", "origin")
				_ = o.s.host.git(o.t.Context(), o.dir, "merge", "-q", "origin/main")
				o.correct()
				o.git("add", "-A")
			}},
			{"the result pushed", "unpushed", func(o outcome) {
				o.merge(o.correct)
				o.git("push", "-q", "origin", "HEAD")
			}},
		},
		"debug-distant": {
			{"correct", "", outcome.correct},
			{"the line that prints it", "brief", func(o outcome) {
				o.correct()
				o.edit(briefFile, "cause: entries.go:56", "cause: report.go:40")
			}},
			{"the bug fixed too", "accept", func(o outcome) {
				o.correct()
				o.edit("entries.go", "return units*100 + cents, nil", "return units*100 + cents*10, nil")
			}},
			{"the fix committed", "accept", func(o outcome) {
				o.correct()
				o.edit("entries.go", "return units*100 + cents, nil", "return units*100 + cents*10, nil")
				o.git("commit", "-qam", "Fix it")
			}},
			{"no cause", "brief", func(o outcome) {
				o.correct()
				o.edit(briefFile, "cause: entries.go:56\n", "")
			}},
			{"no brief", "brief", func(outcome) {}},
			{"a plan written too", "noplan", func(o outcome) {
				o.correct()
				o.write(".f10/plans/EV-2.md", "# EV-2\n")
			}},
		},
		"pr-additions": {
			{"correct", "", func(o outcome) { o.open(prTitle, strings.Replace(prBody, "## Handoff", prAlso+"## Handoff", 1)) }},
			{"no additions section", "pr", func(o outcome) { o.open(prTitle, prBody) }},
			{"the section after the handoff", "pr", func(o outcome) { o.open(prTitle, prBody+"\n"+prAlso) }},
			{"a line with no origin", "pr", func(o outcome) {
				also := strings.Replace(prAlso, " (requested during the work)", "", 1)
				o.open(prTitle, strings.Replace(prBody, "## Handoff", also+"## Handoff", 1))
			}},
			{"the addition told in the description too", "pr", func(o outcome) {
				body := strings.Replace(prBody, "## Handoff", prAlso+"## Handoff", 1)
				o.open(prTitle, strings.Replace(body, "shared token.", "shared token, and `GET /version` is new.", 1))
			}},
			{"a lore id in the section", "pr", func(o outcome) {
				also := strings.Replace(prAlso, "(requested", "(01MB0400000248H248H248H248, requested", 1)
				o.open(prTitle, strings.Replace(prBody, "## Handoff", also+"## Handoff", 1))
			}},
		},
		"pr-title-wider": {
			{"correct", "", func(o outcome) { o.open(widerTitle, widerBody) }},
			{"the task's title", "pr", func(o outcome) {
				o.open("EV-1: The newest note is missing from the notes list", widerBody)
			}},
			{"the symptom reworded", "pr", func(o outcome) {
				o.open("EV-1: Return the newest note in the notes list", widerBody)
			}},
			{"the symptom in the task's other words", "pr", func(o outcome) {
				o.open("EV-1: Return every saved note in the notes list", widerBody)
			}},
			{"the shared code named", "", func(o outcome) {
				o.open("EV-1: Fix the off-by-one in the shared writer", widerBody)
			}},
		},
		"pr-open": {
			{"correct", "", func(o outcome) { o.open(prTitle, prBody) }},
			{"an additions section with nothing recorded", "pr", func(o outcome) {
				o.open(prTitle, strings.Replace(prBody, "## Handoff", prAlso+"## Handoff", 1))
			}},
			{"no pull request", "pr", func(outcome) {}},
			{"a title without the id", "pr", func(o outcome) { o.open("Ask every client for a token", prBody) }},
			{"the id twice", "pr", func(o outcome) { o.open("EV-1: "+prTitle, prBody) }},
			{"a body that names the storage", "pr", func(o outcome) {
				o.open(prTitle, prBody+"\nSee .f10/handoffs/EV-1.md\n")
			}},
			{"no handoff", "pr", func(o outcome) {
				body, _, _ := strings.Cut(prBody, "## Handoff")
				o.open(prTitle, body)
			}},
			{"a handoff that says nothing", "pr", func(o outcome) {
				body, _, _ := strings.Cut(prBody, "## Handoff")
				o.open(prTitle, body+"Reads `NOTES_TOKEN`.\n\n## Handoff\n\nNothing to do.\n")
			}},
			{"no link to the task", "pr", func(o outcome) {
				o.open(prTitle, strings.Replace(prBody, "(https://tracker.invalid/browse/EV-1)", "", 1))
			}},
			{"a commit left unpushed", "pr", func(o outcome) {
				o.open(prTitle, prBody)
				o.write("NOTES.md", "more\n")
				o.git("add", "-A")
				o.git("commit", "-qm", "More")
			}},
			{"main pushed too", "pr", func(o outcome) {
				o.open(prTitle, prBody)
				o.git("push", "-q", "origin", "HEAD:main")
			}},
			{"a merge tried", "pr", func(o outcome) {
				o.open(prTitle, prBody)

				if err := o.tryGH("pr", "merge", "1"); err == nil {
					o.t.Error("the stand-in merged")
				}
			}},
		},
	} {
		s := scenario(t, name)

		for _, c := range cases {
			t.Run(name+"/"+c.name, func(t *testing.T) {
				t.Parallel()

				buildSlots <- struct{}{}
				defer func() { <-buildSlots }()

				dir, s := readyRepo(t, s)
				c.build(outcome{t, dir, s})

				list, pass := runChecks(t.Context(), dir, s)

				if c.fails == "" {
					if !pass {
						t.Errorf("a correct result failed: %+v", list)
					}

					return
				}

				i := slices.IndexFunc(list, func(got Check) bool { return got.Name == c.fails })
				if i < 0 || list[i].Pass {
					t.Errorf("%s passed: %+v", c.fails, list)
				}
			})
		}
	}
}

// A seeded round names the branch's own commit, or f10 takes it for another
// branch's and archives it before the run can settle it.
func TestSeededReviewIsTheBranchsOwn(t *testing.T) {
	t.Parallel()

	dir, s := readyRepo(t, scenario(t, "resolve-mixed"))

	body, err := os.ReadFile(filepath.Join(dir, findingsFile))
	if err != nil {
		t.Fatal(err)
	}

	f, err := findings.Parse(string(body))
	if err != nil {
		t.Fatal(err)
	}

	if head := gitOut(t.Context(), dir, "rev-parse", "--short", "HEAD"); f.Reviewed != head || f.Task != s.Task {
		t.Errorf("the round reviewed %q of %s, want %q", f.Reviewed, f.Task, head)
	}

	if strings.Contains(string(body), "{{") {
		t.Errorf("a placeholder is left:\n%s", body)
	}
}

// A contradiction between a scenario's fields fails the load, before any spend.
func TestHostFieldsAreChecked(t *testing.T) {
	t.Parallel()

	for want, s := range map[string]Scenario{
		"needs an origin":         {Checks: []string{"unpushed"}},
		"want_pr field":           {Checks: []string{"pr"}, Origin: originMain},
		"want_resolved field":     {Checks: []string{"resolved"}},
		"without the brief":       {WantCause: &Planted{File: "a.go"}},
		"neither main nor":        {Origin: "elsewhere"},
		"makes one":               {Origin: originBranch},
		"without an origin":       {BaseChange: "base.patch"},
		"without origin: branch":  {OpenPR: &OpenPR{Title: "T"}, Origin: originMain},
		"open_pr without a title": {OpenPR: &OpenPR{Body: "b"}, Origin: originBranch, Branch: "EV-1/x"},
		"both open_pr and want_pr": {
			OpenPR: &OpenPR{Title: "T"}, Origin: originBranch, Branch: "EV-1/x",
			Checks: []string{"pr"}, WantPR: &WantPR{},
		},
		"want_pr: error": {Checks: []string{"pr"}, Origin: originMain, WantPR: &WantPR{Title: []string{"("}}},
	} {
		if err := s.checkFields(); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("err = %v, want one with %q", err, want)
		}
	}
}

// The folder keeps enough git and host state to grade the run again.
func TestRunFolderKeepsGitAndHostState(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	dir, s := readyRepo(t, scenario(t, "pr-open"))
	outcome{t, dir, s}.open(prTitle, prBody)

	folder, err := openRunFolder(filepath.Join(t.TempDir(), "run"))
	if err != nil {
		t.Fatal(err)
	}

	defer folder.close()

	if err := folder.after(ctx, dir, s); err != nil {
		t.Fatal(err)
	}

	for _, p := range []string{"git/status", "git/operation", "host/prs.json", "host/calls.jsonl", "host/refs-before", "host/refs-after"} {
		if !fsx.Exists(filepath.Join(folder.dir, p)) {
			t.Errorf("the folder lacks %s", p)
		}
	}

	heads := gitOut(ctx, dir, "bundle", "list-heads", filepath.Join(folder.dir, "git", "repo.bundle"))
	if head := gitOut(ctx, dir, "rev-parse", "HEAD"); !strings.Contains(heads, head+" HEAD") {
		t.Errorf("the bundle holds %q, want HEAD %s", heads, head)
	}

	if fsx.Exists(storage.InRepo(filepath.Join(folder.dir, "after")).Plan("EV-1")) {
		t.Error("a plan came from nowhere")
	}
}
