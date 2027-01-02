package start

import (
	"bytes"
	"context"
	"testing"

	"github.com/amberpixels/f10/cli/internal/edition"
	"github.com/amberpixels/f10/cli/internal/launch"
	"github.com/amberpixels/f10/cli/internal/ledger"
	"github.com/amberpixels/f10/cli/internal/ref"
	"github.com/amberpixels/f10/cli/internal/testkit"
)

// A launch puts its task in Now once the worktree is there, and the row is
// one the ledger keeps.
func TestALaunchJoinsNow(t *testing.T) {
	f := testkit.NewFakes(t)
	f.Has["wt"] = true
	f.Script(testkit.RefsLocal, "")
	f.Script(testkit.Worktrees, testkit.Porcelain(), testkit.Porcelain("GH-1", "/code/repo.GH-1"))
	f.Script("wt switch --no-cd --yes --format json --create GH-1", "{}")
	f.Script("herdr worktree open --cwd /code/repo --path /code/repo.GH-1 --label GH-1", testkit.Opened)
	f.Script("herdr agent start "+testkit.AgentOf("GH-1")+" --kind claude --pane pane:7", "{}")

	text := launch.Prompt(edition.Default, launch.ModeDiscuss, "GH-1", nil, "", nil, "a\nb")
	f.Script("herdr agent prompt "+testkit.AgentOf("GH-1")+" "+text, "{}")

	var joined []string

	in := StartInput{
		Main: "/code/repo", Storage: testkit.Storage, Task: testkit.Gh1, Mode: launch.ModeDiscuss, Note: "a\nb",
		Join: func(_ context.Context, task ref.Ref) { joined = append(joined, task.ID) },
	}
	if err := Start(t.Context(), &bytes.Buffer{}, in); err != nil {
		t.Fatal(err)
	}

	if len(joined) != 1 || joined[0] != "GH-1" {
		t.Errorf("joined %v, want GH-1", joined)
	}
}

func TestAPickedUpTaskIsOnRecord(t *testing.T) {
	dir := t.TempDir()
	joinNow(dir)(t.Context(), ref.Ref{ID: "GH-7"})

	rows, err := ledger.ReadEvents(t.Context(), ledger.Path(t.Context()), ledger.Filter{
		Kind: ledger.NowStarted, Project: ledger.Where(t.Context(), dir).Project,
	})
	if err != nil || len(rows) != 1 || rows[0].Task != "GH-7" || rows[0].Source != ledger.Observed {
		t.Errorf("rows = %+v, %v", rows, err)
	}
}
