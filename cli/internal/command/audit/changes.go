package audit

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/urfave/cli/v3"

	"github.com/amberpixels/f10/cli/internal/auditmap"
	"github.com/amberpixels/f10/cli/internal/gitx"
	"github.com/amberpixels/f10/cli/internal/ledger"
	"github.com/amberpixels/f10/cli/internal/proposal"
	"github.com/amberpixels/f10/cli/internal/state"
	"github.com/amberpixels/f10/cli/internal/target"
	"github.com/amberpixels/f10/cli/internal/ui"
)

// runAccept records an accepted proposal. It recomputes the range's
// candidates, so the rows on the ledger are the ones the code counted and
// never a list the caller typed.
func runAccept(ctx context.Context, cmd *cli.Command) error {
	key, file, text := cmd.String("key"), cmd.String("file"), strings.TrimSpace(cmd.String("instruction"))

	if cmd.Args().Len() != 1 || key == "" || file == "" || text == "" {
		return ui.Refuse(ui.ExitUsage, "pass <range | all> --key <key> --file <path> --instruction <text>",
			"audit accept: name one range, the candidate's key, the file edited and the text added")
	}

	t, err := target.For(ctx, cmd)
	if err != nil {
		return err
	}

	m, err := auditmap.Of(ctx, auditmap.SourceOf(t), cmd.Args().First())
	if err != nil {
		return err
	}

	i := slices.IndexFunc(m.Proposals, func(c proposal.Candidate) bool { return c.Key == key })
	if i < 0 {
		return ui.Refuse(ui.ExitUsage, "pass a key audit map lists under proposals for this range",
			"audit accept: %s is not a candidate over its threshold in %s", key, m.Range)
	}

	path := file
	if !filepath.IsAbs(path) {
		path = filepath.Join(t.Dir, path)
	}

	body, err := os.ReadFile(path)
	if err != nil {
		return ui.Refuse(ui.ExitUsage, "pass the instruction file the edit changed", "audit accept: %v", err)
	}

	// the text in the file is what ties the row to an edit that was made
	if !strings.Contains(string(body), text) {
		return ui.Refuse(ui.ExitUsage, "apply the edit first, then pass the text it added as written",
			"audit accept: %s does not hold the --instruction text", file)
	}

	p := changed(m.Proposals[i], relative(ctx, t.Dir, path), text, cmd.String("report"))
	place := ledger.Where(ctx, t.Dir)

	// a step sent again must not double the row
	if old, err := recorded(ctx, place.Project, p); err != nil {
		return err
	} else if old != nil {
		_, err := fmt.Fprintln(cmd.Writer, acceptedLine(old)+", already recorded")

		return err
	}

	e, err := ledger.NewEvent(ledger.ProcessChanged, p)
	if err != nil {
		return err
	}

	e.At, e.Session, e.Source = time.Now(), state.Session(), ledger.Claimed
	e.Project, e.ProjectLocal, e.Checkout = place.Project, place.ProjectLocal, place.Checkout
	e.Branch = gitx.CurrentBranch(ctx, t.Dir)
	ledger.Record(ctx, e)

	// Record drops a failed write, and this row is the command's whole
	// result, so it is read back before the line says recorded
	if got, err := recorded(ctx, place.Project, p); err != nil {
		return err
	} else if got == nil {
		return fmt.Errorf("audit accept: %s was not written to the ledger at %s", key, ledger.Path(ctx))
	}

	_, err = fmt.Fprintln(cmd.Writer, acceptedLine(p))

	return err
}

// recorded is the project's process_changed row for p's key, file and
// instruction, nil when the ledger holds none.
func recorded(
	ctx context.Context,
	project string,
	p *ledger.ProcessChangedPayload,
) (*ledger.ProcessChangedPayload, error) {
	events, err := ledger.ReadEvents(
		ctx,
		ledger.Path(ctx),
		ledger.Filter{Project: project, Kind: ledger.ProcessChanged},
	)
	if err != nil {
		return nil, err
	}

	for _, e := range events {
		if old, err := ledger.Decode[*ledger.ProcessChangedPayload](e); err == nil && old.GetKey() == p.GetKey() &&
			old.GetFile() == p.GetFile() && old.GetInstruction() == p.GetInstruction() {
			return old, nil
		}
	}

	return nil, nil //nolint:nilnil // none recorded is an answer, not an error
}

// changed is the process_changed payload for an accepted candidate.
func changed(c proposal.Candidate, file, text, report string) *ledger.ProcessChangedPayload {
	p := &ledger.ProcessChangedPayload{
		Key: c.Key, Proposal: c.Kind, Class: proposal.Class(c.Kind), Areas: c.Areas,
		ProjectWide: proposal.ProjectWide(c.Kind), Threshold: int32(c.Threshold), //nolint:gosec // a small constant
		Tasks: c.Tasks, File: file, Instruction: text, Report: report,
	}

	for _, r := range c.Rows {
		p.Rows, p.Bugs = append(p.Rows, r.ID), append(p.Bugs, r.Bug)
	}

	return p
}

func acceptedLine(p *ledger.ProcessChangedPayload) string {
	n, what := len(p.GetRows()), "rows"
	if p.GetProposal() == proposal.LighterFlow {
		n, what = len(p.GetTasks()), "tasks"
	}

	return fmt.Sprintf("recorded %s in %s over %d %s", p.GetKey(), p.GetFile(), n, what)
}

// relative is path from the repository's top when it is inside it.
func relative(ctx context.Context, dir, path string) string {
	top, err := gitx.Toplevel(ctx, dir)
	if err != nil {
		return path
	}

	// the top is resolved, so the path must be too for Rel to see inside it
	if resolved, err := filepath.EvalSymlinks(path); err == nil {
		path = resolved
	}

	if rel, err := filepath.Rel(top, path); err == nil && filepath.IsLocal(rel) {
		return filepath.ToSlash(rel)
	}

	return path
}

func runChanges(ctx context.Context, cmd *cli.Command) error {
	t, err := target.For(ctx, cmd)
	if err != nil {
		return err
	}

	project := ledger.Where(ctx, t.Dir).Project

	events, err := ledger.ReadEvents(
		ctx,
		ledger.Path(ctx),
		ledger.Filter{Project: project, Kind: ledger.ProcessChanged},
	)
	if err != nil {
		return err
	}

	measures := []proposal.Measure{}

	if len(events) > 0 {
		if measures, err = measured(ctx, t, project, events); err != nil {
			return err
		}
	}

	if cmd.Bool("json") {
		return ui.JSON(cmd.Writer, measures)
	}

	lines := []string{proposal.NoChange}
	if len(measures) > 0 {
		lines = nil

		for i := range measures {
			lines = append(lines, measures[i].Lines()...)
		}
	}

	_, err = fmt.Fprintln(cmd.Writer, strings.Join(lines, "\n"))

	return err
}

// measured reads what the changes are measured against: the project's
// regressions and finishes, and git's tasks for the directories each touched.
func measured(
	ctx context.Context,
	t *target.Target,
	project string,
	changes []ledger.Event,
) ([]proposal.Measure, error) {
	rest, err := ledger.ReadEvents(ctx, ledger.Path(ctx), ledger.Filter{
		Project: project, Kinds: []string{ledger.RegressionFound, ledger.TaskFinished},
	})
	if err != nil {
		return nil, err
	}

	var tasks []proposal.Task

	// a project-wide change counts every finished task, so git is read only
	// from the lookback ahead of the oldest change that counts by area
	i := slices.IndexFunc(changes, func(e ledger.Event) bool {
		p, err := ledger.Decode[*ledger.ProcessChangedPayload](e)

		return err == nil && !p.GetProjectWide()
	})
	if i >= 0 {
		top, err := gitx.Toplevel(ctx, t.Dir)
		if err != nil {
			return nil, fmt.Errorf("audit changes needs a git repository: %w", err)
		}

		since := changes[i].At.Add(-proposal.Lookback)

		commits, err := auditmap.CommitsOf(
			ctx,
			top,
			t.Effective.IDPrefix,
			"--since="+since.Format(time.RFC3339),
			"HEAD",
		)
		if err != nil {
			return nil, err
		}

		tasks = auditmap.PrimaryAreas(commits, t.Effective.UpkeepPaths)
	}

	return proposal.Measured(
		proposal.MeasureInput{Events: append(changes, rest...), Tasks: tasks, Now: time.Now()},
	), nil
}
