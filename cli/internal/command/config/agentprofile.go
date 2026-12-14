package config

import (
	"context"
	"fmt"
	"io"
	"maps"
	"slices"
	"strings"

	"github.com/charmbracelet/lipgloss"
	"github.com/urfave/cli/v3"

	"github.com/amberpixels/f10/cli/internal/agentctl"
	"github.com/amberpixels/f10/cli/internal/edition"
	"github.com/amberpixels/f10/cli/internal/facts"
	"github.com/amberpixels/f10/cli/internal/projectload"
	"github.com/amberpixels/f10/cli/internal/runplan"
	"github.com/amberpixels/f10/cli/internal/target"
	"github.com/amberpixels/f10/cli/internal/ui"
)

func AgentsCommand() *cli.Command {
	return &cli.Command{
		Name:      "agents",
		Usage:     "print the agent profile each step runs on, and where each segment came from",
		ArgsUsage: "[<step>...]",
		Description: "With no step, the merged agents map: the user's ~/.f10/agents.md, the project's agents:, " +
			"later winning key by key, each value with its origin; the run's pace (--pace, the branch's, the project's) " +
			"lays its effort dials on top. With steps, one line per step: its profile " +
			"(kind:model:effort), the key and layer each segment came from, and what runs on it; " +
			"a step scoped by task kind prints a line per kind unless --kind picks one.",
		Flags: []cli.Flag{
			&cli.StringFlag{
				Name:  "kind",
				Usage: "the task `KIND` (feature, bug, refactor, spike) a scoped key applies to",
			},
			&cli.StringFlag{
				Name:  "agent",
				Usage: "a run's `PROFILE`, laid over default as " + edition.CLI() + " start --agent does",
			},
			runplan.PaceFlag(),
			ui.JSONFlag("emit the same lines as JSON"),
		},
		Action: runAgents,
	}
}

func runAgents(ctx context.Context, cmd *cli.Command) error {
	kind := strings.ToLower(strings.TrimSpace(cmd.String("kind")))
	if kind != "" && !slices.Contains(facts.TaskKinds, kind) {
		return fmt.Errorf("--kind %s is not a task kind (%s)", kind, strings.Join(facts.TaskKinds, ", "))
	}

	t, err := target.For(ctx, cmd)
	if err != nil {
		return err
	}

	m, err := projectload.AgentMap(ctx, t, cmd.String("pace"), cmd.String("agent"))
	if err != nil {
		return err
	}

	steps := cmd.Args().Slice()
	if len(steps) == 0 {
		return PrintAgentMap(cmd.Writer, m, cmd.Bool("json"))
	}

	lines := projectload.StepAgentLines(m, steps, kind)

	if cmd.Bool("json") {
		return ui.JSON(cmd.Writer, lines)
	}

	for _, l := range lines {
		fmt.Fprintln(cmd.Writer, l.String())
	}

	return nil
}

// PrintAgentMap prints the merged map, one key per line with its origin.
func PrintAgentMap(w io.Writer, m runplan.AgentMap, asJSON bool) error {
	keys := slices.Sorted(maps.Keys(m))

	if asJSON {
		entries := make([]runplan.AgentEntry, 0, len(keys))
		for _, k := range keys {
			entries = append(entries, m[k])
		}

		return ui.JSON(w, entries)
	}

	if len(keys) == 0 {
		fmt.Fprintf(w, "agents: none declared; every step runs on the kind's default (%s, no flag passed)\n",
			agentctl.DefaultKind)

		return nil
	}

	width := 0
	for _, k := range keys {
		width = max(width, len(k)+1)
	}

	for _, k := range keys {
		e := m[k]
		fmt.Fprintf(w, "%-*s %s  %s\n", width, k+":", e.Value, lipgloss.NewStyle().Faint(true).Render(e.Origin))
	}

	return nil
}
