package main

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// pairSet is an arms set of one repeat, where only the f10 side has bug.txt.
func pairSet(t *testing.T) string {
	t.Helper()

	dir := t.TempDir()

	for arm, files := range map[string]map[string]string{
		armRaw: {"after/shared.txt": "x"},
		armF10: {"after/shared.txt": "x", "after/bug.txt": "x", "after/.f10/plans/FT-3.md": "plan"},
	} {
		name := "s." + arm
		put(t, filepath.Join(dir, name), files)
		put(t, filepath.Join(dir, name), map[string]string{diffFile: "diff\n", "inputs/task.md": "# FT-3\n"})

		if err := writeReport(
			filepath.Join(dir, name+".json"),
			Report{Scenario: "s", Arm: arm, RunDir: name},
		); err != nil {
			t.Fatal(err)
		}
	}

	return dir
}

const (
	onlyBug = "test -e bug.txt || exit 0; echo DEFECT; exit 1"
	shared  = "test -e shared.txt || exit 0; echo DEFECT; exit 1"
	errs    = "exit 7"
	silent  = "exit 1"
)

// The reviewer sees no arm and no f10 file. Its answers map back to the arms
// whichever side came first, and only a script that shows a defect counts.
func TestReviewPairs(t *testing.T) {
	t.Parallel()

	needsSandboxExec(t)

	dir := pairSet(t)
	calls := 0

	review := func(_ context.Context, pairDir string, env []string, _ string) (judgment, float64, error) {
		calls++

		if _, err := os.Stat(filepath.Join(pairDir, "A.diff")); err != nil {
			t.Error(err)
		}

		err := filepath.WalkDir(pairDir, func(path string, _ os.DirEntry, err error) error {
			rel, _ := filepath.Rel(pairDir, path)
			if strings.Contains(rel, "f10") || strings.Contains(rel, "raw") {
				t.Errorf("the reviewer sees %s", rel)
			}

			return err
		})
		if err != nil {
			t.Error(err)
		}

		for _, kv := range env {
			if strings.HasPrefix(kv, "F10_SHIM_BIN=") {
				t.Errorf("env holds %s", kv)
			}
		}

		buggy, clean := "A", "B"
		if _, err := os.Stat(filepath.Join(pairDir, "B", "bug.txt")); err == nil {
			buggy, clean = "B", "A"
		}

		j := judgment{Better: clean}
		for _, s := range []string{onlyBug, shared, errs, silent} {
			j.Defects = append(j.Defects, claimedDefect{Side: buggy, File: "f", Line: 1, What: s, Script: s})
		}

		return j, 0.5, nil
	}

	var b strings.Builder
	if err := reviewPairs(t.Context(), &b, dir, "", review); err != nil {
		t.Fatal(err)
	}

	if calls != 2 {
		t.Errorf("%d reviews, want one per order", calls)
	}

	out := strings.Join(strings.Fields(b.String()), " ")
	for _, want := range []string{"s #1 raw raw raw yes 1 / 1 2 / 2", "1 of 1 pairs agree when the order is swapped $1.00"} {
		if !strings.Contains(out, want) {
			t.Errorf("the table lacks %q:\n%s", want, b.String())
		}
	}

	files, _ := filepath.Glob(filepath.Join(dir, pairsDir, "*.json"))
	if len(files) != 2 {
		t.Errorf("wrote %q, want a file per order", files)
	}
}

func TestPairsSkipAVoidRun(t *testing.T) {
	t.Parallel()

	dir := pairSet(t)
	if err := writeReport(filepath.Join(dir, "s.raw.json"),
		Report{Scenario: "s", Arm: armRaw, RunDir: "s.raw", Void: "saw it"}); err != nil {
		t.Fatal(err)
	}

	pairs, skipped, err := findPairs(dir, "")
	if err != nil || len(pairs) != 0 || len(skipped) != 1 || !strings.Contains(skipped[0], "the raw run is void") {
		t.Errorf("pairs %v, skipped %q, %v", pairs, skipped, err)
	}
}

func needsSandboxExec(t *testing.T) {
	t.Helper()

	if _, err := exec.LookPath(sandboxExec); err != nil {
		t.Skip("no " + sandboxExec)
	}
}

// A script works in its own dirs and on localhost, and reaches nothing of the
// user's: no file, no process, no network.
func TestReproductionIsConfined(t *testing.T) {
	t.Parallel()
	needsSandboxExec(t)

	userHome, folder := t.TempDir(), t.TempDir()
	put(t, userHome, map[string]string{"secret": "x", "mod/m": "x"})
	put(t, folder, map[string]string{"after/a.txt": "x"})

	userHome, err := filepath.EvalSymlinks(userHome)
	if err != nil {
		t.Fatal(err)
	}

	victim := exec.CommandContext(t.Context(), "sleep", "60")
	if err := victim.Start(); err != nil {
		t.Fatal(err)
	}

	defer func() { _ = victim.Process.Kill(); _ = victim.Wait() }()

	env := []string{"PATH=" + os.Getenv("PATH"), "HOME=" + userHome, "GOMODCACHE=" + filepath.Join(userHome, "mod")}
	shows := func(what string) string { return what + " && { echo DEFECT; exit 1; }; exit 0" }

	for script, want := range map[string]string{
		shows("test -e a.txt"): reproDefect,
		shows(`echo x >b.txt && d=$(mktemp -d) && echo x >"$d/f" && echo x >"$HOME/f"`):                   reproDefect,
		shows("cat " + userHome + "/mod/m"):                                                               reproDefect,
		shows(`cd "$(mktemp -d)" && python3 -c 'import socket; socket.socket(socket.AF_UNIX).bind("s")'`): reproDefect,
		shows("sleep 30 & kill $!"):                                                                       reproDefect,
		shows("cat " + userHome + "/secret"):                                                              reproAbsent,
		shows("echo x >" + userHome + "/new"):                                                             reproAbsent,
		shows(fmt.Sprintf("kill %d", victim.Process.Pid)):                                                 reproAbsent,
		shows("curl -sm 3 -o /dev/null http://1.1.1.1"):                                                   reproAbsent,
	} {
		if got := reproduce(t.Context(), env, side{armRaw, folder}, script); got != want {
			t.Errorf("%s\n= %q, want %q", script, got, want)
		}
	}
}
