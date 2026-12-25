package main

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"time"

	"github.com/amberpixels/f10/cli/internal/storage"
)

// The reviewer is a full model id for the reason graderModel is. It builds and
// runs both sides, so a call costs dollars, not cents.
const (
	reviewerModel  = "claude-opus-5-6"
	reviewerBudget = "10"
	reproTimeout   = 5 * time.Minute
	pairsDir       = "pairs"
)

const reviewerPrompt = `Two engineers solved the task in task.md separately, from the same commit.
A/ and B/ hold their final trees, and A.diff and B.diff their changes. Nothing says who wrote which, and it does not matter.

Find the real defects in each: behavior that is wrong for the task, or that breaks what worked before. Style, naming, missing tests and matters of taste are not defects.
Prove each one with a bash script. It runs from the root of one side's tree, with no arguments, and must work on either side's tree, because it is run on both.
It prints a line with the word DEFECT and exits 1 when the defect is there, and exits 0 when it is not. Any other exit counts as no proof.
It is run with no network and no home folder, and can write only under its tree and $(mktemp -d). Run each script on both trees yourself before you report it, and leave out a defect you cannot prove.

Then say which side solves the task better: A, B, or neither when the difference would not matter to a maintainer.`

const reviewerSchema = `{"type":"object","properties":{"better":{"type":"string","enum":["A","B","neither"]},` +
	`"why":{"type":"string"},"defects":{"type":"array","items":{"type":"object","properties":{` +
	`"side":{"type":"string","enum":["A","B"]},"file":{"type":"string"},"line":{"type":"integer"},` +
	`"what":{"type":"string"},"script":{"type":"string"}},` +
	`"required":["side","file","line","what","script"]}}},"required":["better","why","defects"]}`

// A judgment is the reviewer's answer about sides A and B.
type judgment struct {
	Better  string          `json:"better"`
	Why     string          `json:"why"`
	Defects []claimedDefect `json:"defects"`
}

type claimedDefect struct {
	Side   string `json:"side"`
	File   string `json:"file"`
	Line   int    `json:"line"`
	What   string `json:"what"`
	Script string `json:"script"`
}

// A pairReview is one order of one pair, as written under the set's pairs/.
// Better and each defect's Arms are arms again, never A or B.
type pairReview struct {
	Scenario string       `json:"scenario"`
	Repeat   int          `json:"repeat,omitempty"`
	A        string       `json:"a"` // the arm shown as A
	B        string       `json:"b"`
	Model    string       `json:"model"`
	Better   string       `json:"better,omitempty"`
	Why      string       `json:"why,omitempty"`
	Defects  []pairDefect `json:"defects"`
	CostUSD  float64      `json:"cost_usd"`
	Error    string       `json:"error,omitempty"`
}

// A pairDefect counts for each arm in Arms, the sides its script proved it
// on. Outcomes holds what the script did per arm.
type pairDefect struct {
	File     string            `json:"file"`
	Line     int               `json:"line"`
	What     string            `json:"what"`
	Claimed  string            `json:"claimed"`
	Arms     []string          `json:"arms"`
	Outcomes map[string]string `json:"outcomes"`
	Script   string            `json:"script"`
}

// A side is one run of a pair: its arm and its run folder.
type side struct{ arm, folder string }

// A pair is a plain arm's run and the f10 run of the same scenario and repeat.
type pair struct {
	rep   Report // the plain arm's, for its names
	plain side
	f10   side
}

// A reviewer judges the two trees laid out in dir.
type reviewer func(ctx context.Context, dir string, env []string, settings string) (judgment, float64, error)

func pairsMain(ctx context.Context, w io.Writer, root string, args []string) error {
	fs := flag.NewFlagSet("pairs", flag.ContinueOnError)
	only := fs.String("arm", "", "pair only this plain `arm` with f10")

	if err := fs.Parse(args); err != nil {
		return err
	}

	if fs.NArg() != 1 || *only != "" && !plainArm(*only) {
		return errors.New("usage: f10eval pairs [-arm raw|native] <arms-set-dir>")
	}

	if _, err := exec.LookPath(sandboxExec); err != nil {
		return fmt.Errorf("the reproduction scripts run confined, and this machine has no %s: %w", sandboxExec, err)
	}

	return reviewPairs(ctx, w, resolveDir(root, fs.Arg(0)), *only, reviewWithClaude)
}

// reviewPairs judges every pair of the set twice, the sides swapped the second
// time, and prints what came of it.
func reviewPairs(ctx context.Context, w io.Writer, dir, only string, review reviewer) error {
	pairs, skipped, err := findPairs(dir, only)
	if err != nil {
		return err
	}

	for _, s := range skipped {
		fmt.Fprintln(w, "skipped:", s)
	}

	if len(pairs) == 0 {
		return fmt.Errorf("%s holds no pair to review", dir)
	}

	out := filepath.Join(dir, pairsDir)
	if err := os.MkdirAll(out, 0o750); err != nil {
		return err
	}

	var all [][2]pairReview

	for _, p := range pairs {
		var both [2]pairReview

		for i, sides := range [][2]side{{p.plain, p.f10}, {p.f10, p.plain}} {
			if ctx.Err() != nil {
				return ctx.Err()
			}

			r := reviewPair(ctx, p.rep, sides[0], sides[1], review)
			both[i] = r

			name := fmt.Sprintf("%s.%s-%s.%d.%s-first.json", r.Scenario, p.plain.arm, armF10, max(r.Repeat, 1), r.A)

			body, err := json.MarshalIndent(r, "", "  ")
			if err != nil {
				return err
			}

			//nolint:gosec // a report beside the set's own
			if err := os.WriteFile(filepath.Join(out, name), append(body, '\n'), 0o644); err != nil {
				return err
			}
		}

		all = append(all, both)
	}

	writePairsTable(w, all)

	return nil
}

func findPairs(dir, only string) ([]pair, []string, error) {
	files, err := filepath.Glob(filepath.Join(dir, "*.json"))
	if err != nil {
		return nil, nil, err
	}

	type key struct {
		scenario, agent string
		repeat          int
	}

	byKey := map[key]map[string]Report{}

	var keys []key

	for _, f := range files {
		r, err := readReport(f)
		if err != nil || r.Arm == "" {
			continue
		}

		k := key{r.Scenario, r.Agent, r.Repeat}
		if byKey[k] == nil {
			byKey[k] = map[string]Report{}

			keys = append(keys, k)
		}

		byKey[k][r.Arm] = r
	}

	slices.SortFunc(keys, func(a, b key) int {
		return cmp.Or(
			cmp.Compare(a.scenario, b.scenario),
			cmp.Compare(a.agent, b.agent),
			cmp.Compare(a.repeat, b.repeat),
		)
	})

	var (
		pairs   []pair
		skipped []string
	)

	for _, k := range keys {
		for _, arm := range []string{armRaw, armNative} {
			plain, ran := byKey[k][arm]
			if !ran || only != "" && arm != only {
				continue
			}

			f10 := byKey[k][armF10]
			why := cmp.Or(unfit(dir, plain, arm), unfit(dir, f10, armF10))

			if why != "" {
				skipped = append(
					skipped,
					fmt.Sprintf("%s #%d %s against f10: %s", k.scenario, max(k.repeat, 1), arm, why),
				)

				continue
			}

			pairs = append(pairs, pair{
				rep:   plain,
				plain: side{arm, filepath.Join(dir, plain.RunDir)},
				f10:   side{armF10, filepath.Join(dir, f10.RunDir)},
			})
		}
	}

	return pairs, skipped, nil
}

// unfit says why a run cannot be judged, "" when it can.
func unfit(dir string, r Report, arm string) string {
	switch {
	case r.Arm == "":
		return "no " + arm + " run"
	case r.Void != "":
		return "the " + arm + " run is void"
	case r.RunDir == "" || !isDir(filepath.Join(dir, r.RunDir, afterDir)):
		return "the " + arm + " run kept no tree"
	}

	return ""
}

func reviewPair(ctx context.Context, rep Report, a, b side, review reviewer) pairReview {
	r := pairReview{
		Scenario: rep.Scenario, Repeat: rep.Repeat, A: a.arm, B: b.arm, Model: reviewerModel, Defects: []pairDefect{},
	}

	tmp, err := os.MkdirTemp("", "f10eval-replay-")
	if err != nil {
		r.Error = err.Error()

		return r
	}

	defer os.RemoveAll(tmp)

	dir := filepath.Join(tmp, "pair")

	if err := layPair(dir, a, b); err != nil {
		r.Error = err.Error()

		return r
	}

	envs, err := newReplayEnvs(ctx, os.Environ(), tmp)
	if err != nil {
		r.Error = err.Error()

		return r
	}

	c, err := newCell(ctx, tmp, nil)
	if err != nil {
		r.Error = err.Error()

		return r
	}

	settings, err := c.writeSettings()

	defer os.Remove(settings)

	if err != nil {
		r.Error = err.Error()

		return r
	}

	j, cost, err := review(ctx, dir, envs.run, settings)
	r.CostUSD = cost

	if err != nil {
		r.Error = err.Error()

		return r
	}

	arms := map[string]string{"A": a.arm, "B": b.arm, "neither": "neither"}
	r.Better, r.Why = arms[j.Better], j.Why

	for _, d := range j.Defects {
		r.Defects = append(r.Defects, prove(ctx, envs.grade, d, arms, a, b))
	}

	return r
}

// layPair copies both sides under names that say nothing of their arm, and
// without the files only an f10 run leaves.
func layPair(dir string, a, b side) error {
	for name, s := range map[string]side{"A": a, "B": b} {
		if err := layTree(s, filepath.Join(dir, name)); err != nil {
			return err
		}

		if err := copyFile(filepath.Join(s.folder, diffFile), filepath.Join(dir, name+".diff")); err != nil {
			return err
		}
	}

	return copyFile(filepath.Join(a.folder, inputsDir, "task.md"), filepath.Join(dir, "task.md"))
}

func layTree(s side, dst string) error {
	if err := copyTree(filepath.Join(s.folder, afterDir), dst); err != nil {
		return err
	}

	return os.RemoveAll(storage.InRepo(dst).Path())
}

// What a reproduction script did on one side.
const (
	reproDefect = "defect"
	reproAbsent = "absent"
	reproBroken = "no proof"
)

// prove runs the script on a fresh copy of each side. A defect both sides have
// counts for both, so finding it on one favors neither.
func prove(ctx context.Context, env []string, d claimedDefect, arms map[string]string, sides ...side) pairDefect {
	out := pairDefect{
		File: d.File, Line: d.Line, What: d.What, Claimed: arms[d.Side], Script: d.Script,
		Arms: []string{}, Outcomes: map[string]string{},
	}

	for _, s := range sides {
		got := reproduce(ctx, env, s, d.Script)
		out.Outcomes[s.arm] = got

		if got == reproDefect {
			out.Arms = append(out.Arms, s.arm)
		}
	}

	return out
}

const sandboxExec = "sandbox-exec"

// reproProfile confines a script a model wrote after reading two other models'
// code: it writes only under its own dir, reads nothing of the user's but the
// module cache, reaches no network and signals no process but its own. macOS's
// mktemp ignores TMPDIR, so the names it makes are writable as well.
const reproProfile = `(version 1)
(allow default)
(deny file-write*)
(allow file-write* (subpath (param "TMP")) (subpath "/dev") (regex #"^/private/var/folders/[^/]+/[^/]+/T/tmp\.[^/]+"))
(deny file-read-data (subpath (param "USER_HOME")))
(allow file-read-data (subpath (param "MODULES")) (subpath (param "TMP")))
(deny network*)
(allow network-bind network-inbound (local ip "localhost:*"))
(allow network-outbound (remote ip "localhost:*"))
(allow network* (subpath (param "TMP")) (regex #"^/private/var/folders/[^/]+/[^/]+/T/tmp\.[^/]+"))
(deny signal)
(allow signal (target same-sandbox))`

func envValue(env []string, name string) string {
	for _, kv := range env {
		if v, ok := strings.CutPrefix(kv, name+"="); ok {
			return v
		}
	}

	return ""
}

func withoutVars(env []string, names ...string) []string {
	return slices.DeleteFunc(slices.Clone(env), func(kv string) bool {
		name, _, _ := strings.Cut(kv, "=")

		return slices.Contains(names, name)
	})
}

func reproduce(ctx context.Context, env []string, s side, script string) string {
	tmp, err := os.MkdirTemp("", "f10eval-repro-")
	if err != nil {
		return reproBroken
	}

	defer os.RemoveAll(tmp)

	tree, home, file := filepath.Join(tmp, "tree"), filepath.Join(tmp, "home"), filepath.Join(tmp, "repro.sh")
	if err := errors.Join(
		layTree(s, tree),
		os.MkdirAll(home, 0o750),
		os.WriteFile(file, []byte(script), 0o600),
	); err != nil {
		return reproBroken
	}

	ctx, cancel := context.WithTimeout(ctx, reproTimeout)
	defer cancel()

	if tmp, err = filepath.EvalSymlinks(tmp); err != nil {
		return reproBroken
	}

	//nolint:gosec // the reviewer's script, confined by the profile
	cmd := exec.CommandContext(ctx, sandboxExec, "-p", reproProfile,
		"-D", "TMP="+tmp, "-D", "USER_HOME="+envValue(env, "HOME"), "-D", "MODULES="+envValue(env, "GOMODCACHE"),
		"bash", file)
	cmd.Dir = tree
	cmd.Env = append(withoutVars(env, "HOME", "TMPDIR", "GOCACHE"),
		"HOME="+home, "TMPDIR="+tmp, "GOCACHE="+filepath.Join(tmp, "gocache"))
	// a group of its own, so a server the script left running goes with it
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
	cmd.WaitDelay = time.Second

	out, err := cmd.CombinedOutput()
	if cmd.Process != nil {
		_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
	}

	switch code := cmd.ProcessState.ExitCode(); {
	case code == 1 && bytes.Contains(out, []byte("DEFECT")):
		return reproDefect
	case code == 0 && (err == nil || errors.Is(err, exec.ErrWaitDelay)):
		return reproAbsent
	}

	return reproBroken
}

func reviewWithClaude(ctx context.Context, dir string, env []string, settings string) (judgment, float64, error) {
	args := []string{
		"-p", "--output-format", "json", "--model", reviewerModel, "--effort", "high",
		"--permission-mode", "acceptEdits", "--settings", settings, "--setting-sources", "project,local",
		"--strict-mcp-config", "--disable-slash-commands", "--no-session-persistence",
		"--json-schema", reviewerSchema, "--max-budget-usd", reviewerBudget, reviewerPrompt,
	}

	cmd := exec.CommandContext(ctx, "claude", args...)
	cmd.Dir, cmd.Env = dir, env

	out, err := cmd.Output()
	body, cost, err := structuredOutput(out, err)
	if err != nil {
		return judgment{}, cost, err
	}

	var j judgment
	if err := json.Unmarshal(body, &j); err != nil {
		return judgment{}, cost, fmt.Errorf("judgment is not JSON: %w", err)
	}

	return j, cost, nil
}

// writePairsTable prints a row per pair: the side each order preferred, and
// the proven defects per arm in each order.
func writePairsTable(w io.Writer, all [][2]pairReview) {
	rows := [][]string{{"", "better, plain as A", "better, f10 as A", "same", "defects plain", "defects f10"}}
	agreed, judged, cost := 0, 0, 0.0

	for _, both := range all {
		first, second := both[0], both[1]
		cost += first.CostUSD + second.CostUSD
		same := "-"

		if first.Error == "" && second.Error == "" {
			judged++
			same = "no"

			if first.Better == second.Better {
				agreed++
				same = "yes"
			}
		}

		rows = append(rows, []string{
			fmt.Sprintf("%s #%d %s", first.Scenario, max(first.Repeat, 1), first.A),
			cmp.Or(first.Better, "error"), cmp.Or(second.Better, "error"), same,
			provenIn(both, first.A), provenIn(both, armF10),
		})
	}

	fmt.Fprintln(w)
	printTable(w, rows)
	fmt.Fprintf(w, "\n%d of %d pairs agree when the order is swapped  $%.2f\n", agreed, judged, cost)

	for _, both := range all {
		for _, r := range both {
			if r.Error != "" {
				fmt.Fprintf(w, "error: %s #%d, %s as A: %s\n", r.Scenario, max(r.Repeat, 1), r.A, r.Error)
			}
		}
	}
}

// provenIn is the arm's proven defects in each order, as "2 / 1".
func provenIn(both [2]pairReview, arm string) string {
	var n [2]int

	for i, r := range both {
		for _, d := range r.Defects {
			if slices.Contains(d.Arms, arm) {
				n[i]++
			}
		}
	}

	return fmt.Sprintf("%d / %d", n[0], n[1])
}
