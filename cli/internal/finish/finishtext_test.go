package finish

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/amberpixels/f10/cli/internal/testkit"
	"github.com/amberpixels/f10/cli/internal/trace"
)

const (
	describedHead = "0123456789abcdef0123456789abcdef01234567"
	movedHead     = "89abcdef0123456789abcdef0123456789abcdef"
)

// prDescribedAt is the user's open PR at head movedHead whose title and body
// were written for describedHead.
func prDescribedAt(t *testing.T) string {
	t.Helper()

	body, err := trace.Rewrite("Adds the thing.\n", trace.Update{Step: "pr", Task: "GH-1", Head: describedHead})
	if err != nil {
		t.Fatal(err)
	}

	quoted, err := json.Marshal(body)
	if err != nil {
		t.Fatal(err)
	}

	return `{"state":"OPEN","url":"https://gh/pr/9","number":9,"title":"GH-1: Add the thing","baseRefName":"main",` +
		`"headRefOid":"` + movedHead + `","mergeCommit":null,"author":{"login":"me"},"body":` + string(quoted) + `}`
}

// behindFixture is a finish of that PR, with git answering what its head
// holds past the described one.
func behindFixture(t *testing.T, cherry string) *finishFixture {
	t.Helper()

	fx := newFinishFixture(t)
	fx.openPR()
	fx.f.Script(testkit.GhView, prDescribedAt(t), testkit.PrMerged)
	fx.f.Script(ghUser, `{"login":"me"}`)
	fx.f.Script("git fetch origin", "")
	// the PR names its head and title, so the merge pins both
	fx.f.Absent = append(
		fx.f.Absent,
		"git cat-file -e",
		"git merge-base --is-ancestor "+describedHead,
		"gh pr merge GH-1",
	)
	fx.f.Script("git rev-parse -q --verify refs/remotes/origin/main", "ba5e")
	fx.f.Script("git cherry -v refs/remotes/origin/main "+movedHead+" "+describedHead, cherry)

	// every listed commit sits on the branch's own line
	var own []string
	for line := range strings.SplitSeq(cherry, "\n") {
		if fields := strings.Fields(line); len(fields) > 1 {
			own = append(own, fields[1])
		}
	}

	fx.f.Script("git rev-list --first-parent --no-merges "+describedHead+".."+movedHead, strings.Join(own, "\n"))

	return fx
}

// A person is asked before a merge takes a description the head moved past,
// and nothing changes until they answer.
func TestFinishAsksBeforeMergingAStaleDescription(t *testing.T) {
	fx := behindFixture(t, "+ aaa1 Fix the edge case\n+ bbb2 Rename it")

	_, err := fx.run(t)

	st := StaleTextError{}
	if !errors.As(err, &st) || st.Line != "2 commits behind" || !strings.Contains(err.Error(), "--ignore-text") {
		t.Fatalf("err = %v, want the stale description refusal naming its flag", err)
	}

	if fx.f.Called("gh pr merge") || fx.f.Called("git worktree remove") {
		t.Errorf("finish changed something on a refusal: %v", fx.f.Calls)
	}
}

// --ignore-text merges it as described, and the report says so.
func TestFinishIgnoreTextMergesAStaleDescription(t *testing.T) {
	fx := behindFixture(t, "+ aaa1 Fix the edge case")
	fx.in.Flags.IgnoreText = true

	out, err := fx.run(t)
	if err != nil {
		t.Fatal(err)
	}

	if !fx.f.Called("gh pr merge") || !strings.Contains(out, "merged with a description 1 commit behind") {
		t.Errorf("merge called %v, report:\n%s", fx.f.Called("gh pr merge"), out)
	}
}

// A batch is never asked: a flow that pushes after its last pr entry would
// halt every time. It merges, and the report carries the note.
func TestFinishBatchNotesAStaleDescription(t *testing.T) {
	fx := behindFixture(t, "+ aaa1 Fix the edge case")
	fx.in.Caller = CallerBatch

	out, err := fx.run(t)
	if err != nil {
		t.Fatal(err)
	}

	if !fx.f.Called("gh pr merge") || !strings.Contains(out, "merged with a description 1 commit behind") {
		t.Errorf("merge called %v, report:\n%s", fx.f.Called("gh pr merge"), out)
	}
}

// A head that moved only by a merge of the base asks nothing and notes nothing.
func TestFinishMergesPastABaseMerge(t *testing.T) {
	fx := behindFixture(t, "")

	out, err := fx.run(t)
	if err != nil {
		t.Fatal(err)
	}

	if !fx.f.Called("gh pr merge") || strings.Contains(out, "description") {
		t.Errorf("merge called %v, report:\n%s", fx.f.Called("gh pr merge"), out)
	}
}

func TestStaleTextNeverRefusesOnAFailedRead(t *testing.T) {
	t.Parallel()

	var d finishDecision

	err := staleText(finishFacts{textErr: errors.New("fetching origin: no route")}, FinishInput{}, &d)
	if err != nil || !strings.Contains(d.textNote, "not checked") {
		t.Errorf("a failed read: %v, note %q; want a note and no refusal", err, d.textNote)
	}
}

// Finish rewriting a kept rider's closing keyword is its own write: the text
// still reads as written, so a merge that then fails leaves no false edit.
func TestFinishKeepingARiderOpenStaysAsWritten(t *testing.T) {
	title := "GH-1 (+GH-2): Add the thing"

	body, err := trace.StampText(
		title,
		"Closes #1\nCloses #2\n\n<!-- state {\"v\":1,\"task\":\"GH-1\",\"step\":\"pr\"} -->\n",
	)
	if err != nil {
		t.Fatal(err)
	}

	quoted, _ := json.Marshal(body)

	fx := newFinishFixture(t)
	fx.openPR()
	fx.in.Task, fx.in.Close, fx.in.HostCloses = testkit.Bundle12, []string{}, true
	fx.f.Script(
		testkit.GhView,
		`{"state":"OPEN","url":"https://gh/pr/9","number":9,"title":"`+title+`","baseRefName":"main","mergeCommit":null,"body":`+
			string(
				quoted,
			)+`}`,
		testkit.PrMerged,
	)
	fx.f.Script("gh pr view GH-1 --json body", `{"body":`+string(quoted)+`}`)
	fx.f.Absent = append(fx.f.Absent, "gh pr edit GH-1 --body-file ", "gh pr merge GH-1")
	edited := captureBodyEdits(t)

	if _, err := fx.run(t); err != nil {
		t.Fatal(err)
	}

	s, ok := trace.ParseState(*edited)
	if !ok || !strings.Contains(*edited, "Part of #2") {
		t.Fatalf("the body was not rewritten with the kept rider:\n%s", *edited)
	}

	if s.Edited(title, *edited) {
		t.Errorf("finish's own keyword rewrite reads as edited by hand:\n%s", *edited)
	}

	// text a person edited keeps reading so after the same rewrite
	out, err := trace.Restamp(title, strings.Replace(body, "Closes #1", "Closes #1, as I put it", 1), title,
		strings.Replace(body, "Closes #1\nCloses #2", "Closes #1, as I put it\nPart of #2", 1))
	if err != nil {
		t.Fatal(err)
	}

	if s, _ := trace.ParseState(out); !s.Edited(title, out) {
		t.Error("a person's edit reads as written after the keyword rewrite")
	}
}
