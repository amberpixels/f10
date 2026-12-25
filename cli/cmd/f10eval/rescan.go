package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"strings"
)

// rescanMain is `f10eval rescan <set-dir>`: it scans the replays of a set
// again, from their folders, and writes what each saw into its report. A
// change to the scan then costs no model run.
func rescanMain(w io.Writer, root string, args []string) error {
	if len(args) != 1 {
		return errors.New("usage: f10eval rescan <report-dir>")
	}

	root, err := filepath.Abs(root)
	if err != nil {
		return err
	}

	dir := resolveDir(root, args[0])

	names, err := filepath.Glob(filepath.Join(dir, "*.json"))
	if err != nil {
		return err
	}

	n := 0

	for _, name := range names {
		rep, err := readReport(name)
		if err != nil || rep.Scenario == "" || rep.RunDir == "" {
			continue
		}

		found, err := rescan(context.Background(), root, dir, rep)

		switch {
		case errors.Is(err, errNoReplay), rep.Error != "":
			continue
		case err != nil:
			found = "not scanned: " + err.Error()
		}

		n++

		if err := setVoid(name, rep, found); err != nil {
			return err
		}

		fmt.Fprintf(
			w,
			"%s: %s -> %s\n",
			strings.TrimSuffix(filepath.Base(name), ".json"),
			voidWord(rep.Void),
			voidWord(found),
		)
	}

	if n == 0 {
		return fmt.Errorf("%s holds no replay to scan", args[0])
	}

	return htmlMain(io.Discard, root, []string{dir})
}

var errNoReplay = errors.New("not a replay")

func rescan(ctx context.Context, root, dir string, rep Report) (string, error) {
	scenarios, err := loadScenarios(filepath.Join(root, "evals", "scenarios"), rep.Scenario)
	if err != nil {
		return "", err
	}

	if scenarios[0].Replay == nil {
		return "", errNoReplay
	}

	if err := bindReplays(ctx, root, scenarios); err != nil {
		return "", err
	}

	s := scenarios[0]
	s.arm = rep.Arm

	return scanFolder(ctx, s, filepath.Join(dir, rep.RunDir))
}

func setVoid(name string, rep Report, found string) error {
	if rep.Void == found {
		return nil
	}

	rep.Void = found

	return writeReport(name, rep)
}

func voidWord(void string) string {
	if void == "" {
		return "clean"
	}

	return "void (" + void + ")"
}
