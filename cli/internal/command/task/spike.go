package task

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/urfave/cli/v3"

	"github.com/amberpixels/f10/cli/internal/ledger"
	"github.com/amberpixels/f10/cli/internal/target"
)

// SpikeCommand is the spike noun. The binary writes the report, so an agent
// needs no grant on spikes/, and the dir exists only once a spike ran.
func SpikeCommand() *cli.Command {
	return &cli.Command{
		Name:  "spike",
		Usage: "save a spike's report",
		Commands: []*cli.Command{
			{
				Name:      "save",
				Usage:     "write the spike report on stdin for the task, and print its path",
				ArgsUsage: "[task-id]",
				Action:    runSpikeSave,
			},
		},
	}
}

func runSpikeSave(ctx context.Context, cmd *cli.Command) error {
	t, err := target.For(ctx, cmd)
	if err != nil {
		return err
	}

	r, err := t.Reference(ctx, cmd.Args().First())
	if err != nil {
		return err
	}

	body, err := io.ReadAll(cmd.Reader)
	if err != nil {
		return fmt.Errorf("reading the report: %w", err)
	}

	if strings.TrimSpace(string(body)) == "" {
		return errors.New("no report on stdin: nothing was saved")
	}

	// a bundle's report is the lead's, as its plan is
	task := r.Head().ID
	path := t.Layout.StorageRoot.Spike(task)

	if err := os.MkdirAll(t.Layout.StorageRoot.Spikes(), 0o750); err != nil {
		return fmt.Errorf("saving the spike report: %w", err)
	}

	if err := os.WriteFile(path, body, 0o600); err != nil {
		return fmt.Errorf("saving the spike report: %w", err)
	}

	if e, err := ledger.NewEvent(ledger.SpikeSaved, &ledger.SpikeSavedPayload{Path: path, Task: task}); err == nil {
		recordAs(ctx, t, task, ledger.Artifact, e)
	}

	_, err = fmt.Fprintln(cmd.Writer, path)

	return err
}
