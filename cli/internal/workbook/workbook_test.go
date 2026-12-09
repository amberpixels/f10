package workbook

import (
	"flag"
	"os"
	"path/filepath"
	"strings"
	"testing"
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

	if strings.Contains(render("pr", notion), "stealth:") {
		t.Error("a public project's pr names the stealth rule")
	}

	if !strings.Contains(render("step:stale", notion), "task stale ABC-1") ||
		!strings.Contains(render("step:stale", gh), "stale_after is off") {
		t.Error("stale does not follow stale_after")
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
