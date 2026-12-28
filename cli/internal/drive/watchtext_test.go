package drive

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/amberpixels/f10/cli/internal/agentctl"
	"github.com/amberpixels/f10/cli/internal/asks"
	"github.com/amberpixels/f10/cli/internal/edition"
	"github.com/amberpixels/f10/cli/internal/forge"
	"github.com/amberpixels/f10/cli/internal/state"
	"github.com/amberpixels/f10/cli/internal/testkit"
	"github.com/amberpixels/f10/cli/internal/trace"
)

const (
	describedSHA = "0123456789abcdef0123456789abcdef01234567"
	movedSHA     = "89abcdef0123456789abcdef0123456789abcdef"
	laterSHA     = "fedcba9876543210fedcba9876543210fedcba98"
)

// textWatch is a pass with a state dir for the status line's list, and a
// git that answers the count of commits past the described head.
func textWatch(t *testing.T) (*WatchInput, *collected, *testkit.Fakes, string) {
	t.Helper()

	f := testkit.NewFakes(t)
	f.Script("git fetch origin", "")
	f.Absent = append(f.Absent, "git cat-file -e", "git merge-base --is-ancestor")
	f.Script("git rev-parse -q --verify refs/remotes/origin/main", "ba5e")

	var out collected

	stateDir := t.TempDir()

	return &WatchInput{
		Main: "/code/repo", Mode: "report", Root: t.TempDir(), Out: &out,
		Now:       func() time.Time { return watchNow },
		StateDirs: []state.EditionDir{{Dir: stateDir, Edition: edition.Default}},
	}, &out, f, stateDir
}

// cherry scripts what head holds past the described one.
func cherry(f *testkit.Fakes, head, lines string) {
	f.Script("git cherry -v refs/remotes/origin/main "+head+" "+describedSHA, lines)

	// every listed commit sits on the branch's own line
	var own []string
	for line := range strings.SplitSeq(lines, "\n") {
		if fields := strings.Fields(line); len(fields) > 1 {
			own = append(own, fields[1])
		}
	}

	f.Script("git rev-list --first-parent --no-merges "+describedSHA+".."+head, strings.Join(own, "\n"))
}

// describedTask has an open request whose text was written for describedSHA
// and whose head is head.
func describedTask(t *testing.T, head string) WatchedTask {
	t.Helper()

	title := "FT-1: Add the thing"

	body, err := trace.Rewrite("Adds the thing.\n", trace.Update{Step: "pr", Task: "FT-1", Head: describedSHA})
	if err != nil {
		t.Fatal(err)
	}

	if body, err = trace.StampText(title, body); err != nil {
		t.Fatal(err)
	}

	return WatchedTask{
		ID: "FT-1", Branch: "FT-1", Path: "/code/repo.FT-1", Listed: true, Agent: agentctl.StatusIdle,
		Pr: &forge.PR{
			Number:  9,
			URL:     "https://gh/pr/9",
			Status:  forge.Open,
			Base:    "main",
			HeadSHA: head,
			Title:   title,
			Body:    body,
		},
	}
}

func behindList(t *testing.T, in *WatchInput, stateDir string) string {
	t.Helper()

	b, err := os.ReadFile(state.BehindPath(stateDir, asks.ProjectHash(in.Root)))
	if err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}

	return string(b)
}

// A head past the described one is told once, counted once, and again only
// when the head moves; the status line's list names the task meanwhile.
func TestWatchTellsADescriptionTheHeadMovedPastOnce(t *testing.T) {
	in, out, f, stateDir := textWatch(t)
	cherry(f, movedSHA, "+ aaa1 Fix the edge case\n+ bbb2 Rename it")

	store := map[string]watchReport{}

	for range 3 {
		in.reconcile(t.Context(), []WatchedTask{describedTask(t, movedSHA)}, store)
	}

	if len(*out) != 1 || (*out)[0].Kind != watchStale ||
		(*out)[0].Text != "https://gh/pr/9 has 2 commits newer than its description (Fix the edge case)" ||
		!strings.Contains((*out)[0].Next, "f10 workbook step:pr --task FT-1") {
		t.Fatalf("told %+v, want one stale report with the count", *out)
	}

	if n := cherryCalls(f); n != 1 {
		t.Errorf("counted %d times over three passes on one head, want 1", n)
	}

	if got := behindList(t, in, stateDir); got != "FT-1\n" {
		t.Errorf("the status line's list = %q, want FT-1", got)
	}

	cherry(f, laterSHA, "+ aaa1 Fix the edge case\n+ bbb2 Rename it\n+ ccc3 One more")
	in.reconcile(t.Context(), []WatchedTask{describedTask(t, laterSHA)}, store)

	if len(*out) != 2 || !strings.Contains((*out)[1].Text, "3 commits newer") {
		t.Fatalf("a head moved again: %+v, want a second report", *out)
	}

	// the refresh lands: nothing to say, and the list goes
	in.reconcile(t.Context(), []WatchedTask{describedTask(t, describedSHA)}, store)

	if len(*out) != 2 || behindList(t, in, stateDir) != "" {
		t.Errorf("a description at its head: told %d, list %q", len(*out), behindList(t, in, stateDir))
	}
}

// A head that moved only by a merge of the base holds nothing new.
func TestWatchSaysNothingForABaseMerge(t *testing.T) {
	in, out, f, stateDir := textWatch(t)
	cherry(f, movedSHA, "")

	in.reconcile(t.Context(), []WatchedTask{describedTask(t, movedSHA)}, map[string]watchReport{})

	if len(*out) != 0 || behindList(t, in, stateDir) != "" {
		t.Errorf("told %+v, list %q; want nothing", *out, behindList(t, in, stateDir))
	}
}

// Text a person changed is named in the report.
func TestWatchNamesAnEditedDescription(t *testing.T) {
	in, out, f, _ := textWatch(t)
	cherry(f, movedSHA, "+ aaa1 Fix the edge case")

	task := describedTask(t, movedSHA)
	task.Pr.Body = strings.Replace(task.Pr.Body, "Adds the thing.", "Adds the thing, as I put it.", 1)

	in.reconcile(t.Context(), []WatchedTask{task}, map[string]watchReport{})

	if len(*out) != 1 || !strings.HasSuffix((*out)[0].Text, "1 commit newer than its description (Fix the edge case), "+
		"and its text was edited by hand") {
		t.Fatalf("told %+v", *out)
	}
}

// Nothing is counted or told for a request the watcher cannot speak about.
func TestWatchTextStepStaysQuiet(t *testing.T) {
	cases := map[string]func(*WatchedTask){
		"no block":             func(w *WatchedTask) { w.Pr.Body = "Adds the thing.\n" },
		"a block with no head": func(w *WatchedTask) { w.Pr.Body = "Adds.\n\n<!-- state {\"v\":1,\"step\":\"pr\"} -->\n" },
		"someone's lease":      func(w *WatchedTask) { w.Owner = "drive 3" },
		"handed back":          func(w *WatchedTask) { w.Off = true },
		"merged":               func(w *WatchedTask) { w.Pr.Status = forge.Merged },
		"a run under way": func(w *WatchedTask) {
			w.Run = &state.Run{Ship: "running", Leaf: "judge", Updated: watchNow}
			w.Agent = agentctl.StatusWorking
		},
	}

	for name, change := range cases {
		t.Run(name, func(t *testing.T) {
			in, out, f, stateDir := textWatch(t)

			task := describedTask(t, movedSHA)
			change(&task)

			in.reconcile(t.Context(), []WatchedTask{task}, map[string]watchReport{})

			for _, r := range *out {
				if r.Kind == watchStale {
					t.Errorf("told %+v", r)
				}
			}

			if cherryCalls(f) != 0 || behindList(t, in, stateDir) != "" {
				t.Errorf("counted %d times, list %q", cherryCalls(f), behindList(t, in, stateDir))
			}
		})
	}
}

// A run that was under way says nothing; once it stops, the head is told.
func TestWatchTellsOnceTheRunStops(t *testing.T) {
	in, out, f, _ := textWatch(t)
	cherry(f, movedSHA, "+ aaa1 Fix the edge case")

	store := map[string]watchReport{}

	task := describedTask(t, movedSHA)
	task.Run = &state.Run{Ship: "running", Leaf: "judge", Updated: watchNow}
	task.Agent = agentctl.StatusWorking
	in.reconcile(t.Context(), []WatchedTask{task}, store)

	if len(*out) != 0 {
		t.Fatalf("told %+v while the run was under way", *out)
	}

	task.Run = &state.Run{Ship: "done", Updated: watchNow}
	task.Agent = agentctl.StatusIdle
	in.reconcile(t.Context(), []WatchedTask{task}, store)

	stale := 0

	for _, r := range *out {
		if r.Kind == watchStale {
			stale++
		}
	}

	if stale != 1 {
		t.Errorf("told %+v, want the stale description once the run is done", *out)
	}
}

// A list a stopped watcher left is dropped by the state dir's pruning.
func TestPruneDropsAListLeftBehind(t *testing.T) {
	dir := t.TempDir()

	if err := state.WriteBehind(dir, "abcd1234", []string{"FT-1"}); err != nil {
		t.Fatal(err)
	}

	path := filepath.Join(dir, "abcd1234.behind")

	state.Prune(dir, time.Now().Add(5*time.Minute))

	if _, err := os.Stat(path); err != nil {
		t.Fatalf("a list a pass just wrote was pruned: %v", err)
	}

	state.Prune(dir, time.Now().Add(time.Hour))

	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Errorf("a list an hour old is still there: %v", err)
	}
}

func cherryCalls(f *testkit.Fakes) int {
	n := 0

	for _, c := range f.Calls {
		if strings.HasPrefix(c, "git cherry") {
			n++
		}
	}

	return n
}
