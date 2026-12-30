package workbook

import (
	"flag"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/amberpixels/f10/cli/internal/edition"
)

var updateGolden = flag.Bool("update", false, "rewrite the golden files")

// TestGolden renders every procedure under two fixtures, so a reviewer sees
// each change to what an agent reads. Rewrite with -update.
func TestGolden(t *testing.T) {
	for _, fixture := range []string{"github-stealth", "driver-public"} {
		f := Fixtures()[fixture]

		for _, args := range []struct {
			name string
			a    Args
		}{
			{"feature", Args{Task: "ABC-1"}},
			{"bug-driven", Args{Task: "ABC-1", Kind: KindBug, Driven: true}},
		} {
			var b strings.Builder

			for _, name := range Names(f.Edition) {
				p, err := Lookup(name, f, args.a)
				if err != nil {
					t.Fatal(err)
				}

				b.WriteString(Render(p, f) + "\n")
			}

			path := filepath.Join("testdata", fixture+"."+args.name+".txt")

			if *updateGolden {
				if err := os.WriteFile(path, []byte(b.String()), 0o600); err != nil {
					t.Fatal(err)
				}

				continue
			}

			want, err := os.ReadFile(path)
			if err != nil {
				t.Fatalf("%v: run go test -update", err)
			}

			if b.String() != string(want) {
				t.Errorf("%s differs from what the procedures render; review the change and run go test -update", path)
			}
		}
	}
}

// Facts settle a branch at build time: a host tracker has no exit-3 path,
// and a public project names no stealth rule.
func TestFactsSettleBranches(t *testing.T) {
	gh, notion := Fixtures()["github-stealth"], Fixtures()["driver-public"]

	render := func(name string, f Facts) string {
		p, err := Lookup(name, f, Args{Task: "ABC-1"})
		if err != nil {
			t.Fatal(err)
		}

		return Render(p, f)
	}

	if strings.Contains(render("step:capture", gh), "Exit 3") {
		t.Error("a host tracker's capture still offers the adapter path")
	}

	if !strings.Contains(render("step:capture", notion), "Exit 3") {
		t.Error("a driver tracker's capture lost the adapter path")
	}

	// capture names every property flag on create, and retries a dropped assignee on a host too
	for name, f := range map[string]Facts{"github-stealth": gh, "driver-public": notion} {
		out := render("step:capture", f)
		if !strings.Contains(out, "--assignee <assignee> --milestone <milestone> --set <key>=<value>") ||
			!strings.Contains(out, "task update <id> --assignee <assignee>") {
			t.Errorf("%s: capture does not pass the assignee and the milestone", name)
		}
	}

	if strings.Contains(render("pr", notion), "stealth:") {
		t.Error("a public project's pr names the stealth rule")
	}

	// a flag after `--` would be read as a word of the skill's argument
	if !strings.Contains(render("plan", gh), "f10 preamble --facts plan -- ABC-1") {
		t.Error("plan's facts rerun does not put --facts before the skill")
	}

	// `debug:` decides whether a bug is handed over
	if !strings.Contains(render("step:investigate", notion), "/f10:debug ABC-1 && <this skill as typed>") ||
		!strings.Contains(render("step:investigate", Fixtures()["bare"]), "debug: off") {
		t.Error("investigate does not follow debug")
	}
}

func TestLookup(t *testing.T) {
	f := Fixtures()["github-stealth"]

	if p, err := Lookup("plan", f, Args{}); err != nil || p.Kind != KindSkill {
		t.Errorf("bare plan = %+v, %v; want the skill", p.Kind, err)
	}

	if p, err := Lookup("step:plan", f, Args{}); err != nil || p.Kind != KindStep {
		t.Errorf("step:plan = %+v, %v; want the step", p.Kind, err)
	}

	if p, err := Lookup("implement", f, Args{}); err != nil || p.Kind != KindStep {
		t.Errorf("implement = %+v, %v; want the step a bare name falls back to", p.Kind, err)
	}

	if _, err := Lookup("nope", f, Args{}); err == nil {
		t.Error("an unknown name built a procedure")
	}
}

// Ship runs each entry through flow next, which prints its step procedure:
// every step a flow entry names has one under step:.
func TestShipEntriesHaveStepProcedures(t *testing.T) {
	f := Fixtures()["github-stealth"]

	for _, e := range f.Flows["default"] {
		if e.Step == "finish" {
			continue // the daemon's
		}

		if _, err := Lookup(StepPrefix+e.Step, f, Args{}); err != nil {
			t.Errorf("entry %s: %v", e.String(), err)
		}
	}

	p, err := Lookup("ship", f, Args{Task: "ABC-1"})
	if err != nil {
		t.Fatal(err)
	}

	// flow next prints each unit's step procedure, so ship runs the loop
	out := Render(p, f)
	if !strings.Contains(out, "flow next --start default --task ABC-1") || !strings.Contains(out, "$ f10 flow next\n") {
		t.Errorf("ship does not run the flow through flow next:\n%s", out)
	}
}

// Report back runs on every tracker; on the host's issues only a PR with
// the closing keyword skips it, and a declared shipped status is set.
func TestShipReportsBack(t *testing.T) {
	for name, f := range map[string]Facts{"github": Fixtures()["github-stealth"], "notion": Fixtures()["driver-public"]} {
		f.Shipped = "In review"

		p, err := Lookup("ship", f, Args{Task: "ABC-1"})
		if err != nil {
			t.Fatal(err)
		}

		out := Render(p, f)
		if !strings.Contains(out, "task comment ABC-1 --closed") ||
			!strings.Contains(out, `task update ABC-1 --status "In review"`) {
			t.Errorf("%s: no report back:\n%s", name, out)
		}

		if got := strings.Contains(out, "closing keyword"); got != (name == "github") {
			t.Errorf("%s: closing-keyword skip = %v", name, got)
		}
	}
}

// A commit line passes the subject's -m before the body's, since git takes
// the first paragraph as the subject.
func TestCommitLineSubjectFirst(t *testing.T) {
	got := commitLine("implement").Render(Fixtures()["github-stealth"].Edition)
	if want := `f10 commit --step implement -m "<subject>" -m "[<body>]"`; got != want {
		t.Errorf("commit line = %s, want %s", got, want)
	}
}

// An untracked chore commits on a branch that names no task, so the commit
// and push procedures name a transient task to f10 commit for its trailer.
// A tracker task's branch names it, and a bundle's would lose its riders.
func TestCommitNamesATransientTask(t *testing.T) {
	f := Fixtures()["github-stealth"]

	for _, step := range []string{"step:commit", "step:push"} {
		for task, want := range map[string]bool{"ABC-T3": true, "ABC-1": false} {
			p, err := Lookup(step, f, Args{Task: task})
			if err != nil {
				t.Fatal(err)
			}

			if got := strings.Contains(Render(p, f), "--task "+task); got != want {
				t.Errorf("%s for %s: --task named = %v, want %v", step, task, got, want)
			}
		}
	}
}

// A driven run never opens an interactive question, so no procedure built
// for one may name AskUserQuestion: every question goes out as an ask.
func TestDrivenProceduresNeverAskInteractively(t *testing.T) {
	each(t, func(label string, f Facts, p Procedure) {
		if !strings.Contains(label, "driven") {
			return
		}

		for _, act := range p.Actions {
			if strings.Contains(Render(Procedure{Actions: []Action{act}}, f), "AskUserQuestion") {
				t.Errorf("%s: %q names AskUserQuestion", label, act.Text)
			}
		}
	})
}

// A driven ask inside a ship run stops and resumes on the flow entry, quoted
// when it carries a label. With no entry the step's own name stands.
func TestDrivenAskNamesTheFlowEntry(t *testing.T) {
	f := Fixtures()["github-stealth"]

	for entry, want := range map[string]string{
		"":              "resolve",
		"review:local":  "review:local",
		"review[local]": "'review[local]'",
	} {
		p, err := Lookup(StepPrefix+"resolve", f, Args{Driven: true, Entry: entry})
		if err != nil {
			t.Fatal(err)
		}

		out := Render(p, f)
		for _, line := range []string{"set ship blocked " + want + "\n", "f10 state set ship running " + want + "\n"} {
			if !strings.Contains(out, line) {
				t.Errorf("entry %q: no %q in:\n%s", entry, strings.TrimSpace(line), out)
			}
		}
	}
}

// Under flow_by_area with no flow named, the start line leaves the flow to
// the model and lists the map, since the binary cannot read an area.
func TestShipStartLineUnderFlowByArea(t *testing.T) {
	f := Fixtures()["github-stealth"]
	f.FlowByArea = map[string]string{"docs": "prose", "api": "default"}

	render := func(a Args) string {
		p, err := Lookup("ship", f, a)
		if err != nil {
			t.Fatal(err)
		}

		return Render(p, f)
	}

	out := render(Args{Task: "FT-1"})
	if !strings.Contains(out, "flow next --start <flow> --task FT-1") ||
		!strings.Contains(out, "api -> default; docs -> prose") {
		t.Errorf("no by-area start line:\n%s", out)
	}

	if out = render(Args{Task: "FT-1", Flow: "prose"}); !strings.Contains(out, "flow next --start prose --task FT-1") {
		t.Errorf("a named flow is not started as named:\n%s", out)
	}
}

// A frontmatter verify list is read at verify time, never printed inline.
func TestVerifyActionReadsADeclaredList(t *testing.T) {
	f := Fixtures()["github-stealth"]
	f.Verify, f.VerifyScoped = "", true

	act := verifyAction(f)
	if got := Render(Procedure{Actions: []Action{act}}, f); !strings.Contains(got, "config verify") ||
		!strings.Contains(act.Text, "declares a list") {
		t.Errorf("verify action = %q", got)
	}
}

// Each skill's Exit offers the skills its built SKILL.md's `Next:` line
// names, in that order, so the workbook and the skill cannot drift apart.
func TestExitOffersTheSkillsNextLine(t *testing.T) {
	skillRe := regexp.MustCompile("`/f10:([a-z]+)")

	for _, name := range Names(edition.Default) {
		if p, err := Lookup(name, Facts{Edition: edition.Default}, Args{}); err != nil || p.Kind != KindSkill {
			continue
		}

		body, err := os.ReadFile(filepath.Join(repoRoot, "dist", "f10", "skills", name, "SKILL.md"))
		if err != nil {
			t.Fatal(err)
		}

		var want []string

		for l := range strings.SplitSeq(string(body), "\n") {
			if next, ok := strings.CutPrefix(l, "- Next: "); ok {
				for _, m := range skillRe.FindAllStringSubmatch(next, -1) {
					want = append(want, m[1])
				}

				break
			}
		}

		var got []string

		for _, o := range nexts[name] {
			if o.Skill != "" && !o.Step {
				got = append(got, o.Skill)
			}
		}

		if !slices.Equal(got, want) {
			t.Errorf("%s: the Exit offers %v, its SKILL.md's Next: line %v", name, got, want)
		}
	}
}

// Agents run the demo procedure, not the prose: the report is written by an
// action of its own, before the action that links and opens it.
func TestDemoWritesReportBeforeOpening(t *testing.T) {
	f := Fixtures()["github-stealth"]

	p, err := Lookup("step:demo", f, Args{Task: "ABC-1"})
	if err != nil {
		t.Fatal(err)
	}

	write, open := -1, -1

	for i, a := range p.Actions {
		if strings.HasPrefix(a.Text, "Write the report") && strings.Contains(a.Text, "report.html") {
			write = i
		}

		if strings.Contains(Render(Procedure{Actions: []Action{a}}, f), "f10 demo open") {
			open = i
		}
	}

	if write < 0 || open < 0 || write > open {
		t.Errorf("report write at action %d, open at %d; want a write before the open", write, open)
	}
}

// A started audit has nobody at its pane, and it says where it is. The
// undriven one keeps its dialogs, which the step's prose carries.
func TestADrivenAuditAsksThroughTheInbox(t *testing.T) {
	f := Fixtures()["github-stealth"]
	text := func(a Args) string {
		var b strings.Builder
		for _, act := range auditStep(f, a) {
			b.WriteString(act.Text + "\n")

			for _, l := range act.Run {
				b.WriteString(l.Render(f.Edition) + "\n")
			}
		}

		return b.String()
	}

	driven, typed := text(Args{Driven: true}), text(Args{})

	for _, want := range []string{
		"state ask", "state step window", "state step map", "state step partition", "state step reviewers",
		"state step merge", "state step report", "state step capture", "undecided",
	} {
		if !strings.Contains(driven, want) {
			t.Errorf("the driven audit lacks %q", want)
		}
	}

	for _, not := range []string{"AskUserQuestion", "audit accept", "state set"} {
		if strings.Contains(driven, not) {
			t.Errorf("the driven audit holds %q", not)
		}
	}

	if strings.Contains(typed, "f10 state") || !strings.Contains(typed, "audit accept") {
		t.Errorf("the undriven audit:\n%s", typed)
	}
}
