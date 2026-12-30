// Package audit is the f10 audit command: the map an audit partitions and
// briefs its reviewers from, churn, tasks and pain per area over a range.
package audit

import (
	"cmp"
	"context"
	"fmt"
	"io"
	"maps"
	"path"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/urfave/cli/v3"

	f10v1 "github.com/amberpixels/f10/cli/gen/f10/v1"
	recordscmd "github.com/amberpixels/f10/cli/internal/command/records"
	"github.com/amberpixels/f10/cli/internal/edition"
	"github.com/amberpixels/f10/cli/internal/gitx"
	"github.com/amberpixels/f10/cli/internal/history"
	"github.com/amberpixels/f10/cli/internal/ledger"
	"github.com/amberpixels/f10/cli/internal/pain"
	"github.com/amberpixels/f10/cli/internal/proposal"
	"github.com/amberpixels/f10/cli/internal/records"
	"github.com/amberpixels/f10/cli/internal/regression"
	"github.com/amberpixels/f10/cli/internal/standup"
	"github.com/amberpixels/f10/cli/internal/target"
	"github.com/amberpixels/f10/cli/internal/textx"
	"github.com/amberpixels/f10/cli/internal/ui"
)

// AllCommits is how far back `all` reads, because the full history would
// crowd out the code.
const AllCommits = 300

// NoLedger is the pain block when the ledger holds nothing for the range.
const NoLedger = "No ledger history for this range."

// Command is the audit noun.
func Command() *cli.Command {
	return &cli.Command{
		Name:  "audit",
		Usage: "list and open the audit reports, and the map an audit is partitioned from",
		Commands: []*cli.Command{
			recordscmd.List(f10v1.RecordKind_RECORD_KIND_AUDIT),
			recordscmd.Show(f10v1.RecordKind_RECORD_KIND_AUDIT),
			{
				Name: "link",
				Usage: "tie a task to the findings of a report it was made from, in the report's Tasks section, " +
					"and print `report: <path>`",
				ArgsUsage: "<report>",
				Flags: []cli.Flag{
					&cli.StringFlag{Name: "task", Usage: "the task made from the findings, as an `ID`"},
					&cli.StringSliceFlag{
						Name:  "finding",
						Usage: "a bug's number or a reviewer's id, as an `ID`; pass it again for each",
					},
				},
				Action: runLink,
			},
			{
				Name: "map",
				Usage: "churn, tasks and pain per area over a range: review rounds, halts, replans, " +
					"recurring fixed findings, regressions and implement time against the project; " +
					"then the process proposals the regressions of the last 90 days support",
				ArgsUsage: "<range | all>",
				Flags:     []cli.Flag{ui.JSONFlag("emit the whole map as JSON, uncapped")},
				Action:    runMap,
			},
			{
				Name: "accept",
				Usage: "record a process proposal the user accepted: the candidate audit map lists " +
					"under --key for the range, with the instruction file the edit changed and the text it added",
				ArgsUsage: "<range | all>",
				Flags: []cli.Flag{
					&cli.StringFlag{Name: "key", Usage: "the candidate's key, as audit map printed it"},
					&cli.StringFlag{Name: "file", Usage: "the instruction file the edit changed"},
					&cli.StringFlag{Name: "instruction", Usage: "the text the edit added, as written in --file"},
					&cli.StringFlag{Name: "report", Usage: "the audit report's file name"},
				},
				Action: runAccept,
			},
			{
				Name: "changes",
				Usage: "each recorded process change with the regressions of its kind per hundred " +
					"finished tasks, before it and after it",
				Flags:  []cli.Flag{ui.JSONFlag("emit the changes and their counts as JSON")},
				Action: runChanges,
			},
		},
	}
}

// Map is what the command prints.
type Map struct {
	Range  string    `json:"range"`
	Churn  []Churn   `json:"churn"`
	Tasks  []Task    `json:"tasks"`
	Upkeep []string  `json:"upkeep"` // commits naming no task
	Pain   *pain.Map `json:"pain"`
	Ledger bool      `json:"ledger"` // the ledger held rows for the range's tasks
	// Proposals are the process changes the lookback's regressions support
	Proposals []proposal.Candidate `json:"proposals"`
}

// Churn is one area's lines over the range.
type Churn struct {
	Dir     string `json:"dir"`
	Added   int    `json:"added"`
	Deleted int    `json:"deleted"`
	Commits int    `json:"commits"`
}

// Task is one task of the range: its commits and the areas they touched.
type Task struct {
	ID      string   `json:"id"`
	Commits []string `json:"commits"`
	Areas   []string `json:"areas"`
}

func runMap(ctx context.Context, cmd *cli.Command) error {
	if cmd.Args().Len() != 1 {
		return ui.Refuse(ui.ExitUsage, "pass a range such as <tag>..HEAD, or all",
			"audit map: name one <range>, or all")
	}

	t, err := target.For(ctx, cmd)
	if err != nil {
		return err
	}

	m, err := mapOf(ctx, t, cmd.Args().First())
	if err != nil {
		return err
	}

	if cmd.Bool("json") {
		return ui.JSON(cmd.Writer, m)
	}

	return m.Write(cmd.Writer)
}

func runLink(ctx context.Context, cmd *cli.Command) error {
	if cmd.Args().Len() != 1 {
		return ui.Refuse(
			ui.ExitUsage,
			"pass a name that "+edition.CLI()+" audit list prints",
			"audit link: name one <report>",
		)
	}

	refs := cmd.StringSlice("finding")
	if cmd.String("task") == "" || len(refs) == 0 {
		return ui.Refuse(ui.ExitUsage, "pass --task <id> and --finding <id>, once for each",
			"audit link: a tie needs a task and its findings")
	}

	t, err := target.For(ctx, cmd)
	if err != nil {
		return err
	}

	task := strings.TrimSpace(cmd.String("task"))

	// the skill has the report's path at hand
	name := strings.TrimSuffix(path.Base(cmd.Args().First()), ".md")

	file, err := records.LinkTask(t.Layout.StorageRoot, name, task, refs)
	if err != nil {
		return ui.Refuse(ui.ExitUsage,
			edition.CLI()+" audit list names the reports, and "+edition.CLI()+" audit show <name> prints one",
			"audit link: %v", err)
	}

	_, err = fmt.Fprintln(cmd.Writer, "report: "+file)

	return err
}

// mapOf is the whole map of rng. accept builds it too, so the candidate it
// records is the one map printed.
func mapOf(ctx context.Context, t *target.Target, rng string) (*Map, error) {
	top, err := gitx.Toplevel(ctx, t.Dir)
	if err != nil {
		return nil, fmt.Errorf("audit map needs a git repository: %w", err)
	}

	commits, err := Commits(ctx, top, t.Effective.IDPrefix, rng)
	if err != nil {
		return nil, err
	}

	m := Build(rng, commits)

	// proposals count over the lookback, or the range when it is longer
	now := time.Now()
	since := now.Add(-proposal.Lookback)

	if first := oldest(commits); !first.IsZero() && first.Before(since) {
		since = first
	}

	back, err := commitsOf(ctx, top, t.Effective.IDPrefix, "--since="+since.Format(time.RFC3339), "HEAD")
	if err != nil {
		return nil, err
	}

	lookback := primaryAreas(back, t.Effective.UpkeepPaths)

	// one read serves both: the range's tasks for pain, the lookback's for proposals
	ids := make([]string, 0, len(m.Tasks)+len(lookback))
	for _, task := range m.Tasks {
		ids = append(ids, task.ID)
	}

	for _, task := range lookback {
		if !slices.ContainsFunc(ids, func(id string) bool { return strings.EqualFold(id, task.ID) }) {
			ids = append(ids, task.ID)
		}
	}

	events, err := history.ReadLedger(ctx, ledger.Path(ctx), ledger.Where(ctx, t.Dir).Project, ids)
	if err != nil {
		return nil, err
	}

	m.Ledger = slices.ContainsFunc(events, func(e ledger.Event) bool { return onTasks(e, m.Tasks) })
	m.Pain = pain.Build(pain.Input{Areas: areaTasks(m.Tasks), Events: events, Since: oldest(commits)})
	m.Proposals = proposal.Build(proposal.Input{Events: events, Tasks: lookback, Since: since, Now: now})

	return m, nil
}

// Commit is one commit of the range, with the task it maps to.
type Commit struct {
	SHA   string
	Task  string // "" for upkeep
	At    time.Time
	Files []FileStat
}

// FileStat is one file's numstat line.
type FileStat struct {
	Path           string
	Added, Deleted int
}

const (
	recordSep = "\x1e"
	fieldSep  = "\x1f"
)

// Commits reads the range in one git log: a commit's task is its Task: or
// Change: trailer, else what regression.CommitTask finds, so audit, history
// and attribution agree on which task owns a commit.
func Commits(ctx context.Context, dir, prefix, rng string) ([]Commit, error) {
	if rng == "all" {
		return commitsOf(ctx, dir, prefix, "-"+strconv.Itoa(AllCommits), "HEAD")
	}

	return commitsOf(ctx, dir, prefix, rng)
}

// commitsOf is Commits over any revision arguments git log takes.
func commitsOf(ctx context.Context, dir, prefix string, revs ...string) ([]Commit, error) {
	args := []string{
		"log", "--no-renames", "--no-merges", "--numstat",
		"--format=" + recordSep + "%H" + fieldSep + "%aI" + fieldSep + "%s" + fieldSep +
			"%(trailers:only,unfold)" + fieldSep,
	}

	args = append(args, revs...)

	out, err := gitx.Exec(ctx, dir, append(args, "--")...)
	if err != nil {
		return nil, fmt.Errorf("audit map: %w", err)
	}

	// the range's commits the default branch does not hold, the short tail
	// that needs CommitTask's branch lookup; the rest need only their subject.
	// Bounded by the range, never by the repository's age.
	offDefault := map[string]bool{}

	revList := append(append([]string{"rev-list"}, revs...), "--not", regression.DefaultRef(ctx, dir), "--")
	if shas, err := gitx.Exec(ctx, dir, revList...); err == nil {
		for sha := range strings.FieldsSeq(shas) {
			offDefault[sha] = true
		}
	}

	var commits []Commit

	for rec := range strings.SplitSeq(out, recordSep) {
		fields := strings.SplitN(rec, fieldSep, 5)
		if len(fields) < 5 {
			continue
		}

		c := Commit{SHA: strings.TrimSpace(fields[0]), Task: history.TrailerTask(fields[3]), Files: numstat(fields[4])}
		c.At, _ = time.Parse(time.RFC3339, strings.TrimSpace(fields[1]))

		switch {
		case c.Task != "":
		case offDefault[c.SHA]:
			if c.Task, err = regression.CommitTask(ctx, dir, prefix, c.SHA); err != nil {
				return nil, err
			}
		default:
			c.Task = regression.SubjectTask(prefix, fields[2])
		}

		commits = append(commits, c)
	}

	return commits, nil
}

func numstat(s string) []FileStat {
	var out []FileStat

	for line := range strings.SplitSeq(s, "\n") {
		cols := strings.SplitN(line, "\t", 3)
		if len(cols) != 3 {
			continue
		}

		added, _ := strconv.Atoi(cols[0]) // a binary file's "-" counts none
		deleted, _ := strconv.Atoi(cols[1])
		out = append(out, FileStat{Path: cols[2], Added: added, Deleted: deleted})
	}

	return out
}

// Area is a file's parent directory, the partition churn sums by.
func Area(file string) string { return path.Dir(file) }

// Build is the churn and the task map; the pain map is added by the caller,
// which reads the ledger.
//
//nolint:lostfield // sums commits into areas and tasks, not a conversion of one
func Build(rng string, commits []Commit) *Map {
	m := &Map{Range: rng, Churn: []Churn{}, Tasks: []Task{}, Upkeep: []string{}, Proposals: []proposal.Candidate{}}
	churn := map[string]*Churn{}
	tasks := map[string]*Task{}

	for _, c := range commits {
		dirs := map[string]bool{}

		for _, f := range c.Files {
			dir := Area(f.Path)
			ch := churn[dir]

			if ch == nil {
				ch = &Churn{Dir: dir}
				churn[dir] = ch
			}

			ch.Added += f.Added
			ch.Deleted += f.Deleted

			if !dirs[dir] {
				ch.Commits++
				dirs[dir] = true
			}
		}

		if c.Task == "" {
			m.Upkeep = append(m.Upkeep, short(c.SHA))

			continue
		}

		key := strings.ToUpper(c.Task)

		task := tasks[key]
		if task == nil {
			task = &Task{ID: c.Task}
			tasks[key] = task
		}

		task.Commits = append(task.Commits, short(c.SHA))

		for dir := range dirs {
			if !slices.Contains(task.Areas, dir) {
				task.Areas = append(task.Areas, dir)
			}
		}
	}

	for _, ch := range churn {
		m.Churn = append(m.Churn, *ch)
	}

	slices.SortFunc(m.Churn, func(a, b Churn) int {
		return cmp.Or(cmp.Compare(b.Added+b.Deleted, a.Added+a.Deleted), cmp.Compare(a.Dir, b.Dir))
	})

	for _, k := range slices.Sorted(maps.Keys(tasks)) {
		task := tasks[k]
		slices.Sort(task.Areas)
		m.Tasks = append(m.Tasks, *task)
	}

	return m
}

// areaTasks inverts the task map: each area and the tasks that touched it.
func areaTasks(tasks []Task) []pain.AreaTasks {
	by := map[string][]string{}

	for _, t := range tasks {
		for _, a := range t.Areas {
			by[a] = append(by[a], t.ID)
		}
	}

	out := make([]pain.AreaTasks, 0, len(by))
	for _, dir := range slices.Sorted(maps.Keys(by)) {
		out = append(out, pain.AreaTasks{Dir: dir, Tasks: by[dir]})
	}

	return out
}

// offArea reports a path that says nothing about what a task is about, so
// it never decides a task's primary area. Those are test data, files nobody
// writes by hand, and the globs the project declares as upkeep.
func offArea(file string, upkeep []string) bool {
	if strings.Contains("/"+file, "/testdata/") || standup.UpkeepPath(file) {
		return true
	}

	return slices.ContainsFunc(upkeep, func(g string) bool { return standup.Glob(g, file) })
}

// primaryAreas is each task of the commits with its newest commit, every
// directory it touched and the one holding most of its changed lines. A task counts toward one
// area, because flow_by_area routes a whole task.
func primaryAreas(commits []Commit, upkeep []string) []proposal.Task {
	type sum struct {
		id      string
		at      time.Time
		lines   map[string]int
		touched []string
	}

	tasks := map[string]*sum{}

	for _, c := range commits {
		if c.Task == "" {
			continue
		}

		key := strings.ToUpper(c.Task)

		s := tasks[key]
		if s == nil {
			s = &sum{id: c.Task, lines: map[string]int{}}
			tasks[key] = s
		}

		if c.At.After(s.at) {
			s.at = c.At
		}

		for _, f := range c.Files {
			if dir := Area(f.Path); !slices.Contains(s.touched, dir) {
				s.touched = append(s.touched, dir)
			}

			if !offArea(f.Path, upkeep) {
				s.lines[Area(f.Path)] += f.Added + f.Deleted
			}
		}
	}

	out := make([]proposal.Task, 0, len(tasks))

	for _, k := range slices.Sorted(maps.Keys(tasks)) {
		s := tasks[k]
		slices.Sort(s.touched)

		task := proposal.Task{ID: s.id, At: s.at, Touched: s.touched}

		for _, dir := range slices.Sorted(maps.Keys(s.lines)) {
			if task.Area == "" || s.lines[dir] > s.lines[task.Area] {
				task.Area = dir
			}
		}

		out = append(out, task)
	}

	return out
}

// onTasks reports a row of one of the range's tasks; a regression_found row
// is the bug's, so it counts only through its origin.
func onTasks(e ledger.Event, tasks []Task) bool {
	id := e.Task

	if e.Kind == ledger.RegressionFound {
		p, _ := ledger.Decode[*ledger.RegressionFoundPayload](e)
		id = p.GetOriginTask()
	}

	return slices.ContainsFunc(tasks, func(t Task) bool { return strings.EqualFold(t.ID, id) })
}

// oldest is the range's first commit time: regressions found since count.
func oldest(commits []Commit) time.Time {
	var t time.Time

	for _, c := range commits {
		if t.IsZero() || c.At.Before(t) {
			t = c.At
		}
	}

	return t
}

func short(sha string) string { return sha[:min(7, len(sha))] }

// Write is the text form: churn, tasks, upkeep, the pain map, then the
// proposals.
func (m *Map) Write(w io.Writer) error {
	var b strings.Builder

	b.WriteString("churn\n")

	for _, c := range m.Churn {
		fmt.Fprintf(
			&b,
			"  %s  +%d -%d  %d %s\n",
			c.Dir,
			c.Added,
			c.Deleted,
			c.Commits,
			textx.Plural(c.Commits, "commit", "commits"),
		)
	}

	b.WriteString("tasks\n")

	for _, t := range m.Tasks {
		fmt.Fprintf(&b, "  %s  %s  %s\n", t.ID, strings.Join(t.Commits, ","), strings.Join(t.Areas, ", "))
	}

	if len(m.Upkeep) > 0 {
		fmt.Fprintf(&b, "upkeep  %s\n", strings.Join(m.Upkeep, ","))
	}

	b.WriteString("pain map\n")

	lines := m.Pain.Lines()
	if !m.Ledger {
		lines = []string{NoLedger}
	}

	for _, l := range lines {
		b.WriteString("  " + l + "\n")
	}

	b.WriteString("proposals\n")

	for _, l := range proposal.Lines(m.Proposals) {
		b.WriteString("  " + l + "\n")
	}

	_, err := io.WriteString(w, b.String())

	return err
}
