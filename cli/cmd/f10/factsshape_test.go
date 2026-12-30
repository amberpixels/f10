package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	f10v1 "github.com/amberpixels/f10/cli/gen/f10/v1"
	"github.com/amberpixels/f10/cli/internal/ledger"
	"github.com/amberpixels/f10/cli/internal/testkit"
)

// everyScalar declares each scalar frontmatter key, so the config golden
// shows how each one prints.
const everyScalar = `---
visibility: public
storage: in-repo
tracker:
  kind: jira
  id: AB-###
merge_method: merge
catchup: merge
catchup_stacked: rebase
traces: on
lore: committed
lore_gate: block
stale_after: 14d
driver_timeout: 2m
batch_env: [FOO_TOKEN]
watch: report
watch_catchup: on
watch_ci: on
web_finish: on
workdays: [mon, tue, wed]
day_starts: "06:00"
report_back: off
reports: notify
debug: off
debug_costly: ask
panes:
  commands: background
  demo_script: popup
standup:
  upkeep: ["docs/**"]
verify:
  - run: go test ./...
    paths: ["**/*.go"]
pace: medium
edition: acme
---
# demo

## Verify

` + "`just lint` / `just test`" + `
`

// configGolden runs f10 config --json on a fresh repo holding project.md
// (none when empty) and a justfile, with every machine path replaced.
func configGolden(t *testing.T, name, projectMD string) {
	t.Helper()

	home := testkit.IsolateEnv(t)
	t.Setenv("F10_ROOTS", "")

	repo := testkit.MkRepo(t)

	if err := os.WriteFile(
		filepath.Join(repo, "justfile"),
		[]byte("lint:\n\techo\ntest:\n\techo\n"),
		0o600,
	); err != nil {
		t.Fatal(err)
	}

	if projectMD != "" {
		path := filepath.Join(repo, ".f10", "instructions", "project.md")
		if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
			t.Fatal(err)
		}

		if err := os.WriteFile(path, []byte(projectMD), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	out := runApp(t, "-C", repo, "config", "--json").must(t)
	out = strings.ReplaceAll(out, repo, "$REPO")
	out = strings.ReplaceAll(out, testkit.Canonical(t, home), "$HOME")
	out = strings.ReplaceAll(out, home, "$HOME")

	golden(t, filepath.Join("testdata", "config", name+".golden"), out)
}

func golden(t *testing.T, path, got string) {
	t.Helper()

	if *testkit.UpdateGolden {
		if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
			t.Fatal(err)
		}

		if err := os.WriteFile(path, []byte(got), 0o600); err != nil {
			t.Fatal(err)
		}

		return
	}

	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("%v (run with -update to write it)", err)
	}

	if string(want) != got {
		t.Errorf("%s differs (run with -update to rewrite):\n%s", path, got)
	}
}

func TestConfigJSONEveryScalar(t *testing.T) { configGolden(t, "every-scalar", everyScalar) }

func TestConfigJSONNothingDeclared(t *testing.T) { configGolden(t, "nothing-declared", "") }

// A project that saved a Day before the key existed keeps its working days,
// and the config says why. Declaring it off wins.
func TestConfigCalendarFromASavedDay(t *testing.T) {
	testkit.IsolateEnv(t)
	t.Setenv("F10_ROOTS", "")

	repo := testkit.MkRepo(t)
	e := ledger.MustEvent(ledger.DayProposed, &ledger.DayProposedPayload{
		Day: "2026-12-28", Tasks: []*f10v1.DayItem{{Task: "FT-1"}},
	})
	e.Project = ledger.Where(t.Context(), repo).Project
	ledger.Record(t.Context(), e)

	out := runApp(t, "-C", repo, "config").must(t)
	for _, want := range []string{"from a saved Day", "mon, tue, wed, thu, fri", "day_starts", "05:00"} {
		if !strings.Contains(out, want) {
			t.Errorf("the config does not say %q:\n%s", want, out)
		}
	}

	path := filepath.Join(repo, ".f10", "instructions", "project.md")
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(path, []byte("---\nworkdays: off\n---\n# demo\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	if out := runApp(t, "-C", repo, "config", "--json").must(t); strings.Contains(out, "from a saved Day") ||
		strings.Contains(out, `"calendar"`) {
		t.Errorf("declared off, and still on:\n%s", out)
	}
}
