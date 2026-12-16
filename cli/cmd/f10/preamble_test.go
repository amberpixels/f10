package main

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	cmdpreamble "github.com/amberpixels/f10/cli/internal/command/preamble"
	"github.com/amberpixels/f10/cli/internal/edition"
	"github.com/amberpixels/f10/cli/internal/preamble"
	"github.com/amberpixels/f10/cli/internal/target"
	"github.com/amberpixels/f10/cli/internal/workbook"
)

// The procedure the preamble prints is `f10 workbook`'s output for the same
// skill and flags. That holds for every skill and every flag mix the preamble
// passes, so building it in process cannot drift from the command.
func TestPreambleProcedureIsTheWorkbook(t *testing.T) {
	repo := paceRepo(t, "flows:\n  default: implement pr\n  prose: implement\n", "")

	var skills []string

	for _, n := range workbook.Names(edition.Default) {
		if p, err := workbook.Lookup(n, workbook.Facts{Edition: edition.Default}, workbook.Args{}); err == nil &&
			p.Kind == workbook.KindSkill {
			skills = append(skills, n)
		}
	}

	type mix struct{ args, want string }

	mixes := []mix{{"", ""}, {"FT-1", "--task FT-1"}, {"FT-1 --driven", "--task FT-1 --driven"}}

	tgt, err := target.At(t.Context(), repo, false, "preamble")
	if err != nil {
		t.Fatal(err)
	}

	build := func(skill, args string) string {
		env := preamble.Env{
			Root: t.TempDir(), Self: "f10", Cwd: repo, Skill: skill, Args: args, Now: time.Now(),
			Load:      func(context.Context, []string) string { return "" },
			Procedure: cmdpreamble.Procedure(tgt),
			Run: func(_ context.Context, _, _ string, argv ...string) (string, int, error) {
				if argv[0] == "forward" {
					return "", 3, nil
				}

				return "", 1, nil
			},
		}

		return preamble.Build(t.Context(), env)
	}

	check := func(skill string, m mix) {
		t.Helper()

		out := build(skill, m.args)

		_, section, ok := strings.Cut(out, "=== f10 procedure (f10 ")
		if !ok {
			t.Errorf("%s %q: no procedure:\n%s", skill, m.args, out)

			return
		}

		header, body, _ := strings.Cut(section, ") ===\n")
		body = strings.TrimSuffix(body, "\n=== end f10 preamble ===\n")

		// debug names a task only once one was read, and the read fails here
		flags := m.want
		if skill == "debug" {
			flags = strings.TrimPrefix(flags, "--task FT-1")
		}

		want := strings.Join(strings.Fields("workbook "+skill+" "+flags), " ")

		if header != want {
			t.Errorf("%s %q: procedure of `f10 %s`, want `f10 %s`", skill, m.args, header, want)
		}

		if wb := runApp(t, append([]string{"-C", repo}, strings.Fields(header)...)...).must(t); body != wb {
			t.Errorf(
				"%s %q: the preamble's procedure differs from `f10 %s`:\n--- preamble ---\n%s\n--- workbook ---\n%s",
				skill,
				m.args,
				header,
				body,
				wb,
			)
		}
	}

	for _, skill := range skills {
		for _, m := range mixes {
			check(skill, m)
		}
	}

	// ship alone passes its flow and pace
	check("ship", mix{"prose: FT-1 --pace fast --driven", "--task FT-1 --driven --flow prose --pace fast"})

	// a flow the project does not declare is refused, so no procedure prints
	if out := build("ship", "nosuch: FT-1"); strings.Contains(out, "procedure (") {
		t.Errorf("an undeclared flow printed a procedure:\n%s", out)
	}

	if !slices.Contains(skills, "ship") || !slices.Contains(skills, "judge") {
		t.Fatalf("skills = %v, want every skill", skills)
	}
}
