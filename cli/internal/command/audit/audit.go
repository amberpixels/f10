// Package audit is the f10 audit command: the map an audit partitions and
// briefs its reviewers from, churn, tasks and pain per area over a range.
package audit

import (
	"context"
	"fmt"
	"io"
	"path"
	"strconv"
	"strings"

	"github.com/urfave/cli/v3"

	f10v1 "github.com/amberpixels/f10/cli/gen/f10/v1"
	"github.com/amberpixels/f10/cli/internal/auditmap"
	recordscmd "github.com/amberpixels/f10/cli/internal/command/records"
	"github.com/amberpixels/f10/cli/internal/edition"
	"github.com/amberpixels/f10/cli/internal/proposal"
	"github.com/amberpixels/f10/cli/internal/records"
	"github.com/amberpixels/f10/cli/internal/target"
	"github.com/amberpixels/f10/cli/internal/textx"
	"github.com/amberpixels/f10/cli/internal/ui"
)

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
				Name: "window",
				Usage: "where an audit's window starts and what it holds: since the last audit (else the last tag), " +
					"a ref, a date, or everything; `range` is what audit map takes",
				ArgsUsage: "[since <ref | yyyy-mm-dd> | all]",
				Flags:     []cli.Flag{ui.JSONFlag("emit the window as JSON")},
				Action:    runWindow,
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

func runMap(ctx context.Context, cmd *cli.Command) error {
	if cmd.Args().Len() != 1 {
		return ui.Refuse(ui.ExitUsage, "pass a range such as <tag>..HEAD, or all",
			"audit map: name one <range>, or all")
	}

	t, err := target.For(ctx, cmd)
	if err != nil {
		return err
	}

	m, err := auditmap.Of(ctx, auditmap.SourceOf(t), cmd.Args().First())
	if err != nil {
		return err
	}

	if cmd.Bool("json") {
		return ui.JSON(cmd.Writer, m)
	}

	return writeMap(cmd.Writer, m)
}

func runWindow(ctx context.Context, cmd *cli.Command) error {
	w, err := auditmap.ParseWindow(strings.Join(cmd.Args().Slice(), " "))
	if err != nil {
		return ui.Refuse(ui.ExitUsage, "pass nothing, since <ref | yyyy-mm-dd>, or all", "audit window: %v", err)
	}

	t, err := target.For(ctx, cmd)
	if err != nil {
		return err
	}

	s, err := auditmap.Settle(ctx, auditmap.SourceOf(t), t.Layout.StorageRoot, w)
	if err != nil {
		return ui.Refuse(ui.ExitUsage, "pass since <ref | yyyy-mm-dd>, or all", "audit window: %v", err)
	}

	if cmd.Bool("json") {
		return ui.JSON(cmd.Writer, s)
	}

	rows := [][2]string{{"range", s.Range}, {"from", strings.TrimSpace(s.From + " " + s.Start)}}
	if s.Base != "" {
		rows = append(rows, [2]string{"base", s.Base})
	}

	rows = append(rows, [2]string{"head", s.Head}, [2]string{"commits", strconv.Itoa(s.Commits)})
	if s.Note != "" {
		rows = append(rows, [2]string{"note", s.Note})
	}

	for _, r := range rows {
		if _, err := fmt.Fprintf(cmd.Writer, "%s: %s\n", r[0], r[1]); err != nil {
			return err
		}
	}

	return nil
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

// writeMap is the text form: churn, tasks, upkeep, the pain map, then the
// proposals.
func writeMap(w io.Writer, m *auditmap.Map) error {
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
