package task_test

import (
	"bytes"
	"testing"

	"github.com/urfave/cli/v3"

	taskcmd "github.com/amberpixels/f10/cli/internal/command/task"
	"github.com/amberpixels/f10/cli/internal/ledger"
	"github.com/amberpixels/f10/cli/internal/ref"
	"github.com/amberpixels/f10/cli/internal/testkit"
)

// `task report --children` draws the parent, then its open subtasks nested
// by After:, each with its title and its url on the line under it.
func TestTaskReportChildrenTree(t *testing.T) {
	f := testkit.NewFakes(t)
	tg := testkit.ChildTarget(t, "gh")

	f.Script("gh api --paginate repos/{owner}/{repo}/issues/71/sub_issues", `[
		{"number":72,"title":"base","state":"open","html_url":"https://x/72","body":"b","labels":[]},
		{"number":73,"title":"later","state":"open","html_url":"https://x/73","body":"x\nAfter: #72\n","labels":[]},
		{"number":74,"title":"done","state":"closed","html_url":"https://x/74","body":"","labels":[]}
	]`)
	testkit.ScriptNoBranch(f, "FT-72", "FT-73")

	var out bytes.Buffer

	cmd := &cli.Command{Writer: &out, ErrWriter: &out}
	r := ref.Ref{ID: "FT-71", Number: "71"}

	if err := taskcmd.WriteParentTree(t.Context(), cmd, tg, "71", r,
		ledger.TaskRef{ID: "FT-71", Title: "Rate limits", URL: "https://x/71"}); err != nil {
		t.Fatal(err)
	}

	want := "FT-71        Rate limits\n" +
		"│            ↗ https://x/71\n" +
		"└─ FT-72     base\n" +
		"   │         ↗ https://x/72\n" +
		"   └─ FT-73  later\n" +
		"             ↗ https://x/73\n"
	if out.String() != want {
		t.Errorf("tree =\n%s\nwant\n%s", out.String(), want)
	}
}

// A parent whose subtasks are all closed names the finish that closes it,
// and one still holding an open subtask, or none at all, says nothing.
func TestChildrenAllClosedLine(t *testing.T) {
	f := testkit.NewFakes(t)
	tg := testkit.ChildTarget(t, "gh")
	r := ref.Ref{ID: "FT-71", Number: "71"}

	f.Script("gh api --paginate repos/{owner}/{repo}/issues/71/sub_issues", `[
		{"number":72,"title":"one","state":"closed","html_url":"https://x/72","body":"","labels":[]},
		{"number":73,"title":"two","state":"closed","html_url":"https://x/73","body":"","labels":[]}
	]`, `[]`, `[
		{"number":72,"title":"one","state":"closed","html_url":"https://x/72","body":"","labels":[]},
		{"number":73,"title":"two","state":"open","html_url":"https://x/73","body":"","labels":[]}
	]`)
	testkit.ScriptNoBranch(f, "FT-72", "FT-73")

	if got := taskcmd.DeliveredLine(t.Context(), tg, r); got != "all 2 subtasks closed: `f10 finish FT-71` closes it" {
		t.Errorf("line = %q", got)
	}

	if got := taskcmd.DeliveredLine(t.Context(), tg, r); got != "" {
		t.Errorf("no subtasks: line = %q", got)
	}

	// one open on the tracker, as --open leaves out a subtask whose plan is archived
	if got := taskcmd.DeliveredLine(t.Context(), tg, r); got != "" {
		t.Errorf("an open subtask: line = %q", got)
	}
}
