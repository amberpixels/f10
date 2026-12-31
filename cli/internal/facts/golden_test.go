package facts

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/amberpixels/f10/cli/internal/edition"
	"github.com/amberpixels/f10/cli/internal/layout"
	"github.com/amberpixels/f10/cli/internal/probe"
)

var updateGolden = flag.Bool("update", false, "rewrite the golden files")

// everyKey sets every key of project.md once.
const everyKey = `visibility: public
storage: in-repo
tracker:
  kind: files
  id: AB-###
  title: "{id}: {title}"
  dir: tasks
  priority: {high: [p1, urgent], low: p3}
  status: {started: Doing, shipped: Review}
  kinds: {bug: [defect], spike: []}
  create: {status: Todo, labels: [new], assignee: me}
merge_method: rebase
catchup: merge
catchup_stacked: rebase
traces: on
lore: committed
lore_gate: block
stale_after: 14d
driver_timeout: 45s
bundle_max_lines: 500
flows:
  default: plan implement pr review:local+ci? finish
  local: [implement, commit]
untracked: [local]
flow_by_area: {docs: default}
batch_env: [MY_KEY]
watch: report
watch_catchup: on
watch_ci: on
report_back: off
reports: notify
debug: off
debug_costly: ask
review:
  reviewer: bot ` + "`claude[bot]`" + `
  arrives: issue comment
  trigger: automatic
  done: posted, reaction ` + "`eyes`" + `
standup: {upkeep: ["db/schema.rb"]}
panes: {commands: background, demo_script: chat}
verify:
  - run: just lint
    paths: ["cli/**"]
  - run: just test
agents: {default: opus, plan.feature: "claude:opus:high", review: high}
paces:
  brisk: {judge: off, review: {by: local, rounds: 2}}
  plain: {}
pace: brisk
ceiling: {finish: off, review: {rounds: 1}, except: [ultra]}
edition: acme
web:
  theme: {colors: {accent: "#fff"}, dark: {bg: "#000"}, fonts: {body: a.woff2}, logo: logo.svg}
  pages: {now: {blocks: [cards], template: now.html}}
web_finish: on
candidates: {backlog: [Todo], deeper: [], limit: 20}
services:
  web: {command: bin/dev, port: task, ready: http /up, env: {A: b}}
  db: {command: bin/db, port: 5432, scope: shared}
workdays: [mon, tue]
day_starts: "06:00"
`

// The facts, their origins and every problem, for files that use each key
// and break each check. A change here is a change in what f10 config prints.
func TestFactsGolden(t *testing.T) {
	t.Parallel()

	for _, c := range []struct {
		name                  string
		baked, main, worktree string
		user                  map[string]string
	}{
		{name: "nothing", main: "# demo\n"},
		{name: "every-key", main: fm(everyKey)},
		{
			name:  "layers",
			baked: fm("merge_method: squash\ntraces: on\nagents: {plan: opus}\nflows: {default: plan implement pr}\n"),
			main: fm("edition: acme\nmerge_method: merge\nwatch: off\nagents: {review: sonnet}\n" +
				"paces: {fast: {judge: off}}\nceiling: {judge: {effort: high}}\nworkdays: on\n"),
			worktree: fm("watch: report\npanes: {commands: background}\nagents: {review: haiku}\n" +
				"paces: {fast: {demo: off}}\nceiling: {except: [fast]}\nservices: {a: {command: x}}\n"),
			user: map[string]string{
				UserAgentsFile: "agents: {default: sonnet, plan: haiku, nosuch: opus}\n",
				UserPacesFile:  "paces: {mine: {demo: off}}\npace: mine\n",
				UserInboxFile:  "notify: say hi\nreports: pane\n",
			},
		},
		{
			name: "refused-words",
			main: fm("visibility: loud\nstorage: x\nlayering: x\nmerge_method: x\ncatchup: x\ncatchup_stacked: off\n" +
				"traces: yes\nlore: x\nlore_gate: x\nstale_after: soon\ndriver_timeout: -1s\nbundle_max_lines: 0\n" +
				"day_starts: \"13:00\"\nwatch: x\nwatch_catchup: x\nwatch_ci: x\nweb_finish: x\nreports: x\n" +
				"report_back: x\ndebug: x\ndebug_costly: x\npanes: {commands: x, demo_script: x}\npace: Bad\nedition: A B\n"),
			user: map[string]string{
				UserAgentsFile: "agents: {default: \"claude:opus:warp\"}\n",
				UserPacesFile:  "paces: {Bad: {review: {rounds: 9}}}\nceiling: {finish: off}\n",
				UserInboxFile:  "reports: x\n",
			},
		},
		{
			name: "refused-maps",
			main: fm("tracker: {kind: x, id: nope, title: bare, dir: tasks, priority: {top: a}, status: {going: x}, " +
				"kinds: {chore: a}, create: {assignee: \"@me\"}}\n" +
				"flows: {default: finish, next: plan}\nflow_by_area: {docs: nosuch}\nuntracked: [nosuch]\n" +
				"batch_env: [\"a b\"]\nstandup: {upkeep: [\"[\"]}\nverify: [{run: \"\", paths: [\"[\"]}]\n" +
				"agents: {nosuch: opus, plan.x: opus}\npaces: {p: {implement: off, pr: {rounds: 1}}}\n" +
				"ceiling: {judge: off, except: [nosuch]}\nworkdays: [someday]\ncandidates: {limit: -1}\n" +
				"web: {theme: {colors: {x: y}}, pages: {x: {}}}\nservices: {A: {command: x}, b: {port: 1}}\n"),
		},
		{name: "unknown-key", main: fm("nosuch: 1\n")},
		{name: "retired-key", main: fm("drive_env: [A]\nplanless: [x]\n")},
		{name: "status-off", main: fm("tracker: {kind: github, status: off}\ncandidates: {backlog: []}\n")},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()

			lay := &layout.Layout{Project: "demo", StorageRoot: "/repo/.f10", Layering: layout.LayeringExtends}
			hide := []string{}

			add := func(label, body string) {
				if body != "" {
					dir := dirWithProjectMD(t, body)
					lay.Layers = append(lay.Layers, layout.Layer{Label: label, Dir: dir})
					hide = append(hide, dir, "<"+label+">")
				}
			}

			add(edition.BakedLayer, c.baked)
			add("main", c.main)
			add("worktree", c.worktree)

			user := t.TempDir()
			hide = append(hide, user, "<user>")

			for name, block := range c.user {
				if err := os.WriteFile(filepath.Join(user, name), []byte(fm(block)), 0o600); err != nil {
					t.Fatal(err)
				}
			}

			eff := Build(lay, &probe.Probes{CLI: probe.Signal{Value: "gh"}}, user)

			var b strings.Builder
			for _, f := range eff.Facts {
				fmt.Fprintf(&b, "%s = %s  [%s]\n", f.Key, f.Value, f.Origin)
			}

			for _, p := range eff.Problems {
				fmt.Fprintf(&b, "problem error=%t: %s\n", p.Error, p.Message)
			}

			got := strings.NewReplacer(hide...).Replace(b.String())
			path := filepath.Join("testdata", "facts", c.name+".golden")

			if *updateGolden {
				if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
					t.Fatal(err)
				}

				if err := os.WriteFile(path, []byte(got), 0o600); err != nil {
					t.Fatal(err)
				}
			}

			want, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}

			if got != string(want) {
				t.Errorf("facts changed:\n--- got\n%s\n--- want\n%s", got, want)
			}
		})
	}
}
