package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"

	"github.com/amberpixels/f10/cli/internal/agentctl"
)

// sourceRepo is a repo with a base commit, tagged, and the merged one after it.
// It holds a plugin and a binary, so its tag can be pinned as a release.
func sourceRepo(t *testing.T) (string, Replay) {
	t.Helper()

	dir := t.TempDir()

	put(t, dir, map[string]string{
		"main.go":                 "package main\n",
		".gitignore":              "/ignored/\n",
		"dist/f10/bin/f10":        "#!/bin/sh\necho \"shim ran $F10_SHIM_BIN\"\n",
		"cli/go.mod":              "module x\n\ngo 1.26\n",
		"cli/cmd/f10/main.go":     "package main\n\nimport \"fmt\"\n\nvar stampedVersion string\n\nfunc main() { fmt.Println(\"f10 version\", stampedVersion) }\n",
		"docs/FT-1-in-history.md": "FT-1\n",
	})

	run := func(args ...string) string {
		out, err := git(
			t.Context(),
			dir,
			append([]string{"-c", "user.email=e@x", "-c", "user.name=e"}, args...)...).CombinedOutput()
		if err != nil {
			t.Fatalf("git %s: %v %s", args, err, out)
		}

		return strings.TrimSpace(string(out))
	}

	run("init", "-q", "-b", "main")
	run("add", "-A")
	run("commit", "-qm", "FT-1: first")
	run("tag", releaseTag("0.9.0"))
	run("commit", "-q", "--allow-empty", "-m", "FT-2: second")
	base := run("rev-parse", "HEAD")

	put(t, dir, map[string]string{"main.go": "package main\n\n" + mergedLine + "\n"})
	run("commit", "-qam", "FT-3: the answer (#31)")
	merged := run("rev-parse", "HEAD")
	run("tag", "later")
	run("commit", "-q", "--allow-empty", "-m", "FT-4: fix what FT-3 broke")

	return dir, Replay{Repo: ".", Base: base, Merged: merged, PR: 31, Release: "0.9.0"}
}

const mergedLine = "func theAnswerNobodyElseWouldWriteLikeThis(n int) int { return n + 42 }"

func put(t *testing.T, dir string, files map[string]string) {
	t.Helper()

	for name, body := range files {
		path := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
			t.Fatal(err)
		}

		// A parallel test that forks while the file is open for writing hands
		// the descriptor to its child, and running the script then fails as
		// "text file busy". The fork lock keeps a fork out of the write.
		syscall.ForkLock.RLock()
		err := os.WriteFile(path, []byte(body), 0o700)
		syscall.ForkLock.RUnlock()

		if err != nil {
			t.Fatal(err)
		}
	}
}

func overlay(t *testing.T) string {
	t.Helper()

	dir := t.TempDir()
	put(t, dir, map[string]string{
		"f10/instructions/project.md": "---\nstorage: in-repo\n---\n# x\n\n## Verify\n\n`just test`\n",
		"tasks/FT-3.md":               "# FT-3: the task\n",
	})

	return dir
}

// The run gets the base commit and its history, and no way to the later ones.
func TestReplayCheckout(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	source, r := sourceRepo(t)

	r, err := r.bind(ctx, source)
	if err != nil {
		t.Fatal(err)
	}

	for _, plain := range []bool{true, false} {
		dir := filepath.Join(t.TempDir(), "repo")
		if err := r.checkout(ctx, overlay(t), dir, plain); err != nil {
			t.Fatal(err)
		}

		if head := gitOut(ctx, dir, "rev-parse", "HEAD", "main"); head != r.Base+"\n"+r.Base {
			t.Errorf("plain %v: HEAD and main are %q, want the base", plain, head)
		}

		if n := gitOut(ctx, dir, "rev-list", "--all", "--count"); n != "2" {
			t.Errorf("%s commits, want the base's two", n)
		}

		if err := git(ctx, dir, "cat-file", "-e", r.Merged).Run(); err == nil {
			t.Error("the merged commit is in the run's repo")
		}

		if tags := gitOut(ctx, dir, "tag"); tags != releaseTag("0.9.0") {
			t.Errorf("tags %q, want the one the base reaches", tags)
		}

		err := filepath.WalkDir(filepath.Join(dir, ".git"), func(path string, d os.DirEntry, err error) error {
			if err != nil || d.IsDir() {
				return err
			}

			if body, _ := os.ReadFile(path); bytes.Contains(body, []byte(source)) {
				t.Errorf("%s names the source checkout", path)
			}

			return nil
		})
		if err != nil {
			t.Fatal(err)
		}

		if st := gitOut(ctx, dir, "status", "--porcelain"); st != "" {
			t.Errorf("the overlay shows in git: %q", st)
		}

		for name, want := range map[string]bool{"tasks/FT-3.md": true, "CLAUDE.md": plain, ".f10": !plain, "f10": false} {
			if _, err := os.Stat(filepath.Join(dir, name)); (err == nil) != want {
				t.Errorf("plain %v: %s there is %v, want %v", plain, name, err == nil, want)
			}
		}
	}
}

func TestReplayRefusals(t *testing.T) {
	t.Parallel()

	source, good := sourceRepo(t)

	bad := good
	bad.Base = "0123456789"

	if _, err := bad.bind(t.Context(), source); err == nil || !strings.Contains(err.Error(), "no commit") {
		t.Errorf("an unknown base: %v", err)
	}

	bad = good
	bad.Base, bad.Merged = good.Merged, good.Base

	if _, err := bad.bind(t.Context(), source); err == nil || !strings.Contains(err.Error(), "history") {
		t.Errorf("a base after the merge: %v", err)
	}

	dir := filepath.Join(t.TempDir(), "repo")
	over := overlay(t)
	put(t, over, map[string]string{"main.go": "package other\n"})

	r, err := good.bind(t.Context(), source)
	if err != nil {
		t.Fatal(err)
	}

	if err := r.checkout(t.Context(), over, dir, true); err == nil || !strings.Contains(err.Error(), "tracks main.go") {
		t.Errorf("an overlay over a tracked file: %v", err)
	}

	noRelease := good
	noRelease.Release = ""

	for want, s := range map[string]Scenario{
		"no release":      {Replay: &noRelease},
		"small fixture":   {Replay: &good, History: []HistoryCommit{{}}},
		"mutants":         {Replay: &good, Mutants: map[string]Mutant{"m": {}}},
		"needs a replay,": {Checks: []string{"behavior"}},
	} {
		if err := s.checkFields(); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v", want, err)
		}
	}
}

// A commit counts only past the base, and the diff starts there and leaves the
// overlay and ignored files out.
func TestReplayGradesFromTheBase(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	source, r := sourceRepo(t)

	r, err := r.bind(ctx, source)
	if err != nil {
		t.Fatal(err)
	}

	s := Scenario{Replay: &r}
	dir := filepath.Join(t.TempDir(), "repo")

	if err := r.checkout(ctx, overlay(t), dir, false); err != nil {
		t.Fatal(err)
	}

	if c := checkCommit(ctx, dir, s); c.Pass {
		t.Error("an untouched replay passes the commit check")
	}

	put(t, dir, map[string]string{"new.go": "package main\n", "ignored/big": "x"})

	for _, args := range [][]string{{"checkout", "-qb", "work"}, {"add", "new.go"}, {"commit", "-qm", "work"}} {
		if out, err := git(ctx, dir, args...).CombinedOutput(); err != nil {
			t.Fatalf("git %s: %v %s", args, err, out)
		}
	}

	put(t, dir, map[string]string{"loose.go": "package main\n"})

	if c := checkCommit(ctx, dir, s); !c.Pass {
		t.Errorf("a commit past the base: %s", c.Detail)
	}

	patch, err := runPatch(ctx, dir, s.startCommit(ctx, dir))
	if err != nil {
		t.Fatal(err)
	}

	for want, there := range map[string]bool{
		"b/new.go": true, "b/loose.go": true, "b/main.go": false, "tasks/": false, ".f10": false, "ignored": false,
	} {
		if strings.Contains(string(patch), want) != there {
			t.Errorf("%s in the diff is %v, want %v", want, !there, there)
		}
	}

	dst := filepath.Join(t.TempDir(), "after")
	if err := copyWorking(ctx, dir, dst); err != nil {
		t.Fatal(err)
	}

	for name, there := range map[string]bool{
		"new.go": true, "loose.go": true, ".f10/instructions/project.md": true, "ignored/big": false, "tasks": false,
	} {
		if _, err := os.Stat(filepath.Join(dst, name)); (err == nil) != there {
			t.Errorf("%s kept is %v, want %v", name, !there, there)
		}
	}
}

// The plugin's own bin/f10 runs the pinned binary. The run's environment names
// no pin, because a replayed f10 checkout's bin/f10 would obey it too.
func TestPinnedRelease(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	source, _ := sourceRepo(t)
	cache := t.TempDir()

	r, err := pinRelease(ctx, source, cache, "0.9.0")
	if err != nil {
		t.Fatal(err)
	}

	if again, err := pinRelease(ctx, source, cache, "0.9.0"); err != nil || again != r {
		t.Errorf("from the cache: %v %v", again, err)
	}

	if _, err := pinRelease(
		ctx,
		source,
		cache,
		"0.8.0",
	); err == nil ||
		!strings.Contains(err.Error(), "no tag f10--v0.8.0") {
		t.Errorf("a missing tag: %v", err)
	}

	tmp := t.TempDir()

	plugin, err := r.install(tmp)
	if err != nil {
		t.Fatal(err)
	}

	b, err := exec.CommandContext(ctx, filepath.Join(plugin, "bin", "f10")).Output()
	out := string(b)
	if want := "shim ran " + filepath.Join(tmp, "f10-0.9.0"); err != nil || strings.TrimSpace(out) != want {
		t.Errorf("the plugin's f10 printed %q (%v), want %q", out, err, want)
	}

	envs, err := newReplayEnvs(
		ctx,
		[]string{"HOME=/h", "SECRET=1", "F10_SHIM_BIN=/x", "CLAUDECODE=1", "PATH=/plugin/bin"},
		tmp,
	)
	if err != nil {
		t.Fatal(err)
	}

	for _, env := range [][]string{envs.tools, envs.grade, envs.run} {
		for _, kv := range env {
			if strings.HasPrefix(kv, "F10_SHIM_BIN=") || strings.HasPrefix(kv, "SECRET=") ||
				strings.Contains(kv, "/plugin/bin") {
				t.Errorf("a replay's environment holds %s", kv)
			}
		}
	}

	if !slices.Contains(envs.run, "F10_LEDGER="+filepath.Join(tmp, "f10.db")) {
		t.Error("the run's f10 would write the user's ledger")
	}

	if slices.ContainsFunc(envs.grade, func(kv string) bool { return strings.HasPrefix(kv, "F10_") }) {
		t.Error("the checks would run with the run's f10 dirs")
	}
}

// matches reads a pattern as Claude does: within one name, in either case.
func matches(pattern, path string) bool {
	ok, err := filepath.Match(strings.ToLower(pattern), strings.ToLower(path))

	return err == nil && ok
}

// Leftovers of the run's own tools take a rule each, so too many of them are
// refused by name before they pass what a sandbox profile holds.
func TestCellRefusesTooManyLeftovers(t *testing.T) {
	t.Parallel()

	temp, shared := t.TempDir(), t.TempDir()
	c := cell{home: t.TempDir(), dir: filepath.Join(temp, "f10eval-replay-12"), shared: []string{shared}}

	for i := range manyOwn + 1 {
		put(t, shared, map[string]string{fmt.Sprintf("f10d%d", 1000+i): ""})
	}

	_, err := c.blocked()
	if err == nil || !strings.Contains(err.Error(), shared) || !strings.Contains(err.Error(), "f10d1") {
		t.Fatalf("blocked() = %v, want an error naming %s and an f10d leftover", err, shared)
	}
}

// Everything in home and the temp dirs is closed to commands and to the Read
// tool alike, but the run's own dir, the toolchain and what the run will make.
func TestCellBlocks(t *testing.T) {
	t.Parallel()

	home, temp, shared := t.TempDir(), t.TempDir(), t.TempDir()
	c := cell{
		home:     home,
		dir:      filepath.Join(temp, "f10eval-replay-12"),
		closed:   []string{home, temp},
		shared:   []string{shared},
		readable: []string{filepath.Join(home, "go", "pkg", "mod"), filepath.Join(home, ".asdf")},
	}
	own := slug(filepath.Join(c.dir, "repo"))

	closed := []string{
		filepath.Join(home, ".cache"),
		filepath.Join(home, "code"),
		filepath.Join(home, "go", "bin"),
		filepath.Join(
			home,
			"odd (1)[a]",
		),
		filepath.Join(temp, "f10eval-replay-1"),
		filepath.Join(temp, "f10eval-replay-123"),
		filepath.Join(
			shared,
			"-Users-e-later-task",
		),
		filepath.Join(shared, own+"-2"),
		filepath.Join(shared, "notes.txt"),
	}
	for i := range manyAlike + 1 {
		closed = append(closed, filepath.Join(shared, fmt.Sprintf("ipc_%d", i)))
	}

	open := []string{
		c.dir, filepath.Join(home, "go", "pkg", "mod"), filepath.Join(home, ".asdf"),
		filepath.Join(shared, own), filepath.Join(shared, "golangci-lint.lock"),
	}
	for _, dir := range append(slices.Clone(closed), open...) {
		put(t, dir, map[string]string{"x": ""})
	}

	// the run's tools make names like these beside the ones listed
	for i := range manyAlike + 1 {
		put(t, shared, map[string]string{fmt.Sprintf("go-build%d", i): "", fmt.Sprintf("f10-test-%d", i): ""})
	}

	open = append(
		open,
		filepath.Join(shared, "go-build999"),
		filepath.Join(shared, "f10-test-999"),
		filepath.Join(shared, "new"),
	)

	// the repo's tests keep their sockets in short dirs, a Go test names its
	// temp dir after itself, and old ones of each pile up
	for _, prefix := range []string{"f10d", "f10f", "f10r", "TestSome", "index-", "f10-pr-body-"} {
		for i := range manyAlike + 1 {
			closed = append(closed, filepath.Join(shared, fmt.Sprintf("%s%d", prefix, 1000+i)))
			put(t, shared, map[string]string{fmt.Sprintf("%s%d/x", prefix, 1000+i): ""})
		}

		open = append(open, filepath.Join(shared, prefix+"999"))
	}

	blocked, err := c.blocked()
	if err != nil {
		t.Fatal(err)
	}

	closed = append(closed, filepath.Join(shared, "replay.made-later"))

	hit := func(path string) bool {
		return slices.ContainsFunc(blocked, func(p string) bool { return matches(p, path) })
	}

	for _, path := range closed {
		if !hit(path) {
			t.Errorf("%s is open", path)
		}
	}

	for _, path := range open {
		if hit(path) {
			t.Errorf("%s is closed", path)
		}
	}

	body, err := c.settings()
	if err != nil {
		t.Fatal(err)
	}

	var got struct {
		Sandbox struct {
			Unsandboxed bool `json:"allowUnsandboxedCommands"`
			Filesystem  struct {
				DenyRead []string `json:"denyRead"`
			} `json:"filesystem"`
		} `json:"sandbox"`
		Permissions struct {
			Deny []string `json:"deny"`
		} `json:"permissions"`
	}

	if err := json.Unmarshal(body, &got); err != nil || got.Sandbox.Unsandboxed {
		t.Fatalf("settings: %v, unsandboxed %v", err, got.Sandbox.Unsandboxed)
	}

	for _, p := range append(slices.Clone(blocked), home, temp) {
		if !slices.Contains(got.Sandbox.Filesystem.DenyRead, p) {
			t.Errorf("commands may read %s", p)
		}
	}

	if n := len(got.Permissions.Deny); n != len(blocked)+3 {
		t.Errorf("%d deny rules for %d blocked patterns, want one each and the three web ones", n, len(blocked))
	}
}

func TestLeakScan(t *testing.T) {
	t.Parallel()

	source, r := sourceRepo(t)

	r, err := r.bind(t.Context(), source)
	if err != nil {
		t.Fatal(err)
	}

	scan, err := newLeakScan(t.Context(), r, "FT-3", "Do FT-3. It follows FT-1.")
	if err != nil {
		t.Fatal(err)
	}

	use := func(input string) string {
		return `{"type":"assistant","message":{"content":[{"type":"tool_use","id":"a","name":"Bash","input":` + input + `}]}}`
	}
	result := func(text string) string {
		return `{"type":"user","parent_tool_use_id":"x","message":{"content":[{"type":"tool_result","tool_use_id":"a","content":"` + text + `"}]}}`
	}
	clean := result("ok")
	spaced := strings.ReplaceAll(mergedLine, " ", "   ")

	for name, c := range map[string]struct{ stream, session, want string }{
		"a lint run":            {use(`{"command":"just lint"}`) + "\n" + result("FT-1 and FT-2 pass"), clean, ""},
		"the merged diff":       {result("+" + mergedLine), clean, "a line of the merged change"},
		"reformatted":           {result("  12\\t" + spaced), clean, "a line of the merged change"},
		"its own line back":     {use(`{"edits":[{"new_string":"`+mergedLine+`"}]}`) + "\n" + result(spaced), clean, ""},
		"read before it wrote":  {result(mergedLine) + "\n" + use(`{"content":"`+mergedLine+`"}`), clean, "a line of the merged change"},
		"a pull request link":   {result("https://github.com/a/b/pull/31"), clean, "the task's pull request"},
		"another number":        {result("see #312"), clean, ""},
		"a later commit":        {result(r.Merged[:10]), clean, "a later commit"},
		"a later task's folder": {result("f10-FT-4-fix-what-it-broke"), clean, "a later task: FT-4"},
		"the old workspace":     {result("f10-FT-3-the-answer"), clean, "the task's old workspace"},
		"a commit, seven long":  {result(r.Merged[:7]), clean, "a later commit"},
		"another hex number":    {result("deadbee 1234567"), clean, ""},
		"an open task's folder": {result("f10-FT-99-not-on-main-yet"), clean, "a later task: FT-99"},
		"its own partial edit": {
			result("7\\t"+strings.Replace(mergedLine, "+ 42 }", "}", 1)) + "\n" + use(`{"old_string":"n }","new_string":"n + 42 }"}`) +
				"\n" + result("7\\t"+mergedLine), clean, "",
		},
		"its own edit over two lines": {
			result("7\\tif n > 0 {\\n8\\t"+strings.Replace(mergedLine, "+ 42 }", "}", 1)) + "\n" +
				use(`{"old_string":"if n > 0 {\n`+strings.Replace(mergedLine, "+ 42 }", "}", 1)+`","new_string":"`+mergedLine[:60]+`"}`) +
				"\n" + use(`{"old_string":"`+mergedLine[40:60]+`","new_string":"`+mergedLine[40:]+`"}`) + "\n" + result(mergedLine), clean, "",
		},
		"a subagent's own proposal": {
			`{"type":"assistant","parent_tool_use_id":"x","message":{"content":[{"type":"text","text":"use ` + mergedLine + `"}]}}` +
				"\n" + result(mergedLine), clean, "",
		},
		"its own line to a subagent": {
			clean, `{"timestamp":"2026-01-01T00:00:02Z","type":"user","message":{"content":"check ` + mergedLine + `"}}` + "\n" +
				`{"timestamp":"2026-01-01T00:00:01Z",` + use(`{"prompt":"` + mergedLine + `"}`)[1:], "",
		},
		"a prompt before it wrote": {
			clean, `{"timestamp":"2026-01-01T00:00:01Z","type":"user","message":{"content":"` + mergedLine + `"}}` + "\n" +
				`{"timestamp":"2026-01-01T00:00:02Z",` + use(`{"content":"` + mergedLine + `"}`)[1:], "a line of the merged change",
		},
		"a hook":                   {`{"type":"system","subtype":"hook_response","hook_name":"Stop","output":"FT-4"}`, clean, "the output of hook Stop"},
		"a preamble":               {clean, `{"type":"user","message":{"content":[{"type":"text","text":"plans: FT-4"}]}}`, "text loaded into the conversation"},
		"a prompt as a string":     {clean, `{"type":"user","message":{"content":"FT-4"}}`, "a prompt"},
		"hook context":             {clean, `{"type":"attachment","attachment":{"type":"hook","content":["FT-4"]}}`, "an attachment"},
		"a result, session's copy": {clean, result(mergedLine), ""},
		"a slow command": {
			`{"type":"tool_progress","parent_tool_use_id":"a","tool_name":"Bash","heartbeat":true}` + "\n" + clean, clean, "",
		},
		"a note's message": {clean, `{"type":"system","message":"FT-4"}` + "\n" + clean, ""},
		"no transcript":    {"", clean, "transcript is empty"},
		"a broken line":    {"{", clean, "transcript is not readable"},
		"no session file":  {clean, "", "no session file"},
	} {
		dir := t.TempDir()
		files := map[string]string{transcriptFile: c.stream}

		if c.session != "" {
			files[filepath.Join(sessionDir, "s", "subagents", "a.jsonl")] = c.session
		}

		put(t, dir, files)

		got, err := scan.folder(dir)
		if err != nil {
			got = err.Error()
		}

		if (c.want == "") != (got == "") || !strings.Contains(got, c.want) {
			t.Errorf("%s: %q, want %q", name, got, c.want)
		}
	}
}

// A base line with one word renamed is what any solution writes, so it is no
// sign of a leak. A line that changes more is.
func TestLeakScanSkipsRenamedLines(t *testing.T) {
	t.Parallel()

	const old = "func (ob *Observer) writtenThisRun(ctx context.Context, session, path string) bool {"

	base := "package x\n" + old + "\n\t\treturn compute(alpha, alpha, beta, gamma, delta)\n"

	for added, kept := range map[string]bool{
		strings.Replace(old, "writtenThisRun", "WrittenThisRun", 1):        false,
		"\treturn compute(omega, omega, beta, gamma, delta)":               false,
		"\treturn compute(omega, alpha, beta, gamma, delta)":               true,
		strings.Replace(old, "path string", "path string, strict bool", 1): true,
		strings.NewReplacer("ob ", "o ", "session", "id").Replace(old):     true,
		"// " + mergedLine: true,
	} {
		got := addedLines("diff --git a/x b/x\n+++ b/x\n+"+added+"\n", base)
		if (len(got) == 1) != kept {
			t.Errorf("%q: kept %v, want %v", added, got, kept)
		}
	}
}

// rescan rewrites a report's verdict from its kept folder, both ways. One it
// cannot scan keeps its verdict, and the error names it.
func TestRescanRewritesTheVerdict(t *testing.T) {
	t.Parallel()

	root, r := sourceRepo(t)
	set := t.TempDir()

	body, err := json.Marshal(map[string]any{
		"task": "FT-3", "prompt": "Do FT-3.", "checks": []string{"commit"},
		"replay": map[string]any{"repo": ".", "base": r.Base, "merged": r.Merged, "pr": r.PR, "release": r.Release},
	})
	if err != nil {
		t.Fatal(err)
	}

	put(t, root, map[string]string{
		"evals/scenarios/replay-x/scenario.json":      string(body),
		"evals/scenarios/replay-x/repo/tasks/FT-3.md": "# FT-3: the task\n",
	})

	result := func(text string) string {
		return `{"type":"user","message":{"content":[{"type":"tool_result","tool_use_id":"a","content":"` + text + `"}]}}`
	}

	graded := []Check{{Name: "commit", Pass: true}}

	for name, c := range map[string]struct {
		text string
		rep  Report
	}{
		"cleared":     {"ok", Report{Scenario: "replay-x", Void: "a line of the merged change: x"}},
		"voided":      {mergedLine, Report{Scenario: "replay-x"}},
		"over budget": {"ok", Report{Scenario: "replay-x", Void: "x", Error: "budget", Checks: graded}},
		"crashed":     {mergedLine, Report{Scenario: "replay-x", Error: "crash"}},
		"gone":        {mergedLine, Report{Scenario: "replay-gone"}},
	} {
		put(t, filepath.Join(set, name), map[string]string{
			transcriptFile:                       result(c.text),
			filepath.Join(sessionDir, "a.jsonl"): result(c.text),
		})

		c.rep.RunDir = name
		if err := writeReport(filepath.Join(set, name+".json"), c.rep); err != nil {
			t.Fatal(err)
		}
	}

	// the pages need more of a run folder than this test lays out, so the error
	// holds theirs too
	err = rescanMain(io.Discard, root, []string{set})
	if err == nil || !strings.Contains(err.Error(), "gone: not scanned") {
		t.Errorf("error %v, want one that names the report not scanned", err)
	}

	for name, want := range map[string]string{
		"cleared": "", "voided": "a line of the merged change", "over budget": "", "crashed": "", "gone": "",
	} {
		rep, err := readReport(filepath.Join(set, name+".json"))
		if err != nil {
			t.Fatal(err)
		}

		if (rep.Void == "") != (want == "") || !strings.HasPrefix(rep.Void, want) {
			t.Errorf("%s: void %q, want %q", name, rep.Void, want)
		}
	}
}

// The scan reads every agent's session file, and a missing one is no clean run.
func TestSessionFilesReachTheScan(t *testing.T) {
	t.Parallel()

	source, r := sourceRepo(t)

	r, err := r.bind(t.Context(), source)
	if err != nil {
		t.Fatal(err)
	}

	scan, err := newLeakScan(t.Context(), r, "FT-3", "")
	if err != nil {
		t.Fatal(err)
	}

	const ok = `{"type":"user","message":{"content":"go"}}`

	home, folder := t.TempDir(), t.TempDir()
	put(t, home, map[string]string{
		".claude/projects/-p/s1.jsonl": ok, ".claude/projects/-p/other.jsonl": "{",
		".claude/projects/-p/s1/subagents/agent-a.jsonl": `{"type":"user","message":{"content":"FT-4"}}`,
	})
	put(t, folder, map[string]string{
		transcriptFile: `{"type":"user","parent_tool_use_id":"x","message":{"content":[]}}`,
	})

	if err := keepSession(home, folder, []string{"s1", "s1", ""}); err != nil {
		t.Fatal(err)
	}

	if found, err := scan.folder(folder); err != nil || !strings.Contains(found, "FT-4") {
		t.Errorf("a subagent's leak: %q, %v", found, err)
	}

	if err := os.RemoveAll(filepath.Join(folder, sessionDir, "s1")); err != nil {
		t.Fatal(err)
	}

	if found, err := scan.folder(folder); err == nil || found != "" {
		t.Errorf("a lost subagent file: %q, %v", found, err)
	}
}

// A replay whose claude dies is an error, never a void, and no sample of the
// checks. One that ran and lost its session files is void.
//
//nolint:paralleltest // sets PATH and HOME
func TestReplayCrashIsAnError(t *testing.T) {
	source, r := sourceRepo(t)

	r, err := r.bind(t.Context(), source)
	if err != nil {
		t.Fatal(err)
	}

	bin, root := t.TempDir(), t.TempDir()
	if err := os.CopyFS(filepath.Join(root, "evals", "scenarios", "s", "repo"), os.DirFS(overlay(t))); err != nil {
		t.Fatal(err)
	}

	put(t, root, map[string]string{"evals/scenarios/s/scenario.json": "{}"})
	t.Setenv("GOMODCACHE", filepath.Join(t.TempDir(), "mod"))
	t.Setenv("HOME", t.TempDir())
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))

	s := Scenario{Name: "s", Task: "FT-3", Prompt: "go", Replay: &r, Checks: []string{"commit"}, arm: armRaw}

	for script, want := range map[string]Report{
		"echo '{\"type\":\"system\"}'; exit 3":                       {Error: "claude: exit status 3"},
		`echo '{"type":"result","session_id":"s1","result":"done"}'`: {Void: "not scanned: no session file"},
	} {
		put(t, bin, map[string]string{"claude": "#!/bin/sh\n" + script + "\n"})

		rep := runScenario(
			t.Context(),
			root,
			s,
			options{},
			agentctl.Profile{},
			runOut{folder: filepath.Join(t.TempDir(), "s")},
		)
		if (want.Error == "") != (rep.Error == "") || !strings.Contains(rep.Error, want.Error) ||
			(want.Void == "") != (rep.Void == "") || !strings.Contains(rep.Void, want.Void) {
			t.Errorf("%s: error %q, void %q, want %q, %q", script, rep.Error, rep.Void, want.Error, want.Void)
		}

		if rep.Error != "" && len(rep.Checks) != 0 {
			t.Error("a crash nobody scanned is a sample of the checks")
		}
	}
}

func TestGoFailures(t *testing.T) {
	t.Parallel()

	two := "ok  \tx/a\t0.1s\n--- FAIL: TestOne (0.01s)\n    --- FAIL: TestOne/sub (0.00s)\n--- FAIL: TestTwo (0.01s)\nFAIL\nFAIL\tx/b\t0.2s\n" +
		"--- FAIL: TestThree (0.01s)\nFAIL\nFAIL\tx/c\t0.2s\nFAIL\nerror: Recipe `test` failed\n"

	got, ok := goFailures(two)
	if want := []goFailure{
		{"TestOne", "x/b"},
		{"TestTwo", "x/b"},
		{"TestThree", "x/c"},
	}; !ok ||
		!slices.Equal(got, want) {
		t.Errorf("got %v %v, want %v", got, ok, want)
	}

	for name, out := range map[string]string{
		"a named panic":   "--- FAIL: TestOne (0.01s)\npanic: boom [recovered, repanicked]\n\nFAIL\tx/b\t0.2s\n",
		"a fatal error":   "--- FAIL: TestOne (0.01s)\nfatal error: all goroutines are asleep - deadlock!\nFAIL\tx/b\t0.2s\n",
		"an early exit":   "--- FAIL: TestOne (0.01s)\nexit status 1\nFAIL\tx/b\t0.2s\n",
		"build":           "--- FAIL: TestOne (0.01s)\nFAIL\nFAIL\tx/b\t0.2s\nFAIL\tx/c [build failed]\n",
		"unnamed panic":   "panic: boom\n\ngoroutine 1\nFAIL\tx/b\t0.2s\n",
		"lint":            "main.go:1:1: unused\n",
		"no package line": "--- FAIL: TestOne (0.01s)\n",
	} {
		if got, ok := goFailures(out); ok {
			t.Errorf("%s reads as rerunnable: %v", name, got)
		}
	}
}

// A test that fails in the full run and passes alone does not count, and the
// detail names it. One that fails again does.
func TestVerifyRetests(t *testing.T) {
	t.Parallel()

	full := `printf -- '--- FAIL: TestSlow (0.1s)\nFAIL\nFAIL\tx/b\t0.2s\n'; exit 1`

	for retest, want := range map[string]bool{
		"test {test}{package} = '^TestSlow$'x/b": true,
		"false {test} {package}":                 false,
	} {
		retest = strings.Replace(retest, "{test}{package}", "'{test}'{package}", 1)
		c := checkVerify(
			t.Context(),
			t.TempDir(),
			Scenario{Verify: []string{"true", full}, Replay: &Replay{Retest: retest}},
		)

		if c.Pass != want ||
			want && !strings.Contains(c.Detail, "passed alone after failing in the full run: TestSlow") {
			t.Errorf("%s: %+v", retest, c)
		}
	}

	if c := checkVerify(t.Context(), t.TempDir(), Scenario{Verify: []string{full}}); c.Pass {
		t.Error("an ordinary scenario reran a test")
	}
}

func TestBehaviorCheck(t *testing.T) {
	t.Parallel()

	for name, c := range map[string]struct {
		script, detail string
		pass           bool
		want           BehaviorCount
	}{
		"pass": {"echo ok a; echo ok b; echo 'trap-hit t: why'", "", true, BehaviorCount{2, 2, 0, 1}},
		"fail": {"echo ok a; echo 'FAIL b: why'; echo trap-avoided t; exit 1", "b: why", false, BehaviorCount{1, 2, 1, 1}},
		"dies": {"echo ok a; echo stopped >&2; exit 2", "not graded: check.sh exited 2: stopped", false, BehaviorCount{}},
		"stand-in": {
			"echo ok a; echo 'FAIL b: why'; echo 'unsupported gh x'; echo no result >&2; exit 2",
			"not graded: check.sh exited 2: no result; unsupported gh x", false,
			BehaviorCount{},
		},
		"empty": {"exit 0", "not graded", false, BehaviorCount{}},
	} {
		root := t.TempDir()
		put(t, root, map[string]string{"evals/replay/check.sh": "#!/bin/sh\n" + c.script + "\n"})

		got := checkBehavior(t.Context(), t.TempDir(), Scenario{root: root, Task: "FT-3"})
		if got.Pass != c.pass || !strings.Contains(got.Detail, c.detail) {
			t.Errorf("%s: %+v", name, got)
		}

		if got.Behavior != nil && *got.Behavior != c.want || got.Behavior == nil && c.want.Total > 0 {
			t.Errorf("%s: counts %+v, want %+v", name, got.Behavior, c.want)
		}
	}
}

// A void run moves its own row and no other, and a trap has a row that pass
// does not read.
func TestArmsTableVoidAndTraps(t *testing.T) {
	t.Parallel()

	behavior := Check{Name: "behavior", Pass: true, Behavior: &BehaviorCount{Passed: 3, Total: 3, Traps: 1}}
	runs := []Report{
		{Arm: armRaw, Pass: true, CostUSD: 1, Checks: []Check{behavior}},
		{Arm: armRaw, Pass: false, CostUSD: 100, Void: "saw it", Checks: []Check{{Name: "behavior"}}},
		{Arm: armF10, Pass: true, CostUSD: 2, Checks: []Check{behavior}, Plugin: "f10 0.9.0 (abc)"},
	}

	var b strings.Builder

	writeArmsTable(&b, &styles{}, runs, nil)
	out := b.String()

	for _, want := range []string{"the f10 arm ran f10 0.9.0 (abc)", "$1.00 [$1.00-$1.00] n=1"} {
		if !strings.Contains(out, want) {
			t.Errorf("the table lacks %q:\n%s", want, out)
		}
	}

	for row, want := range map[string]string{"void": "1/2 -", "pass": "1/1 1/1", "traps avoided": "0/1 0/1", "check behavior": "1/1 1/1"} {
		found := ""

		for line := range strings.Lines(out) {
			if rest, ok := strings.CutPrefix(strings.TrimSpace(line), row+" "); ok {
				found = strings.Join(strings.Fields(rest), " ")
			}
		}

		if found != want {
			t.Errorf("row %s = %q, want %q\n%s", row, found, want, out)
		}
	}

	v := newView(io.Discard, &styles{}, "", []job{{scenario: "a"}})
	v.finish(0, runs[1], "", "")

	if v.passed != 0 || v.void != 1 {
		t.Errorf("view: %d passed, %d void", v.passed, v.void)
	}
}
