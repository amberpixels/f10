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
// change to the scan then costs no model run. A replay it cannot scan keeps its
// verdict, because that one cost a run.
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

	var (
		n    int
		errs []error
	)

	for _, name := range names {
		rep, err := readReport(name)
		if err != nil || rep.Scenario == "" || rep.RunDir == "" {
			continue
		}

		// a run that failed late, such as over its budget, was graded and scanned
		if rep.Error != "" && len(rep.Checks) == 0 {
			continue
		}

		label := strings.TrimSuffix(filepath.Base(name), ".json")

		found, err := rescan(context.Background(), root, dir, rep)
		if errors.Is(err, errNoReplay) {
			continue
		}

		if err != nil {
			errs = append(errs, fmt.Errorf("%s: not scanned, verdict kept: %w", label, err))

			continue
		}

		n++

		if err := setVoid(name, rep, found); err != nil {
			return err
		}

		fmt.Fprintf(w, "%s: %s -> %s\n", label, voidWord(rep.Void), voidWord(found))
	}

	if n == 0 && len(errs) == 0 {
		return fmt.Errorf("%s holds no replay to scan", args[0])
	}

	return errors.Join(append(errs, htmlMain(io.Discard, root, []string{dir}))...)
}

var errNoReplay = errors.New("not a replay")

func rescan(ctx context.Context, root, dir string, rep Report) (string, error) {
	scenarios, err := loadScenarios(filepath.Join(root, "evals", "scenarios"), rep.Scenario)
	if err != nil {
		return "", err
	}

	s := scenarios[0]
	if s.Replay == nil {
		return "", errNoReplay
	}

	// not bindReplays, which also builds the release only a run needs
	r, err := s.Replay.bind(ctx, root)
	if err != nil {
		return "", err
	}

	s.Replay, s.arm = &r, rep.Arm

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
