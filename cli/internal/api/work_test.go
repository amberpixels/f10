//go:build unix

package api

import (
	"bytes"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"

	f10v1 "github.com/amberpixels/f10/cli/gen/f10/v1"
	"github.com/amberpixels/f10/cli/internal/drive"
	"github.com/amberpixels/f10/cli/internal/drivestore"
	"github.com/amberpixels/f10/cli/internal/lookaround"
	"github.com/amberpixels/f10/cli/internal/render"
)

// Every page and the batches' list say the same of a step or a wait the
// batch has on record, and none says anything of it once the batch is gone.
func TestEverySurfaceSaysTheSameStep(t *testing.T) {
	since := time.Now().Add(-4*time.Minute - 5*time.Second).Truncate(time.Second)

	for name, c := range map[string]struct {
		task  drivestore.Task
		mover string
		text  string
		timed bool
	}{
		"tests": {
			drivestore.Task{Skill: "catchup", Phase: drivestore.PhaseVerifying, Work: &drivestore.Work{
				Step: drivestore.StepTest, On: "the push", Since: since, SlowAfter: time.Minute, Look: "/logs/FT-1.log",
			}},
			lookaround.MoverDrive, "testing before the push", true,
		},
		"push": {
			drivestore.Task{Work: &drivestore.Work{Step: drivestore.StepPush, Since: since}},
			lookaround.MoverDrive, "pushing", true,
		},
		"CI": {
			drivestore.Task{Phase: drivestore.PhaseWaiting, Checks: "h3ad", Work: &drivestore.Work{
				Step: drivestore.StepCI, Head: "h3ad", Since: since,
			}},
			lookaround.MoverDrive, "waiting for CI", true,
		},
		"merge": {
			drivestore.Task{Work: &drivestore.Work{Step: drivestore.StepMerge, Since: since}},
			lookaround.MoverDrive, "merging", true,
		},
		"cleanup": {
			drivestore.Task{Work: &drivestore.Work{Step: drivestore.StepCleanup, Since: since}},
			lookaround.MoverDrive, "cleaning up", true,
		},
		"a conflict": {
			drivestore.Task{Skill: "catchup", Work: &drivestore.Work{
				Step: drivestore.StepSettle, Agent: true, On: "main", Since: since,
			}},
			lookaround.MoverAgent, "settling a conflict with main", true,
		},
		"a sign-off": {
			drivestore.Task{Phase: drivestore.PhaseWaiting, Work: &drivestore.Work{
				Step: drivestore.StepSignOff, On: "Ann to accept FT-12", Since: since,
			}},
			lookaround.MoverBlocked, "waiting for Ann to accept FT-12", true,
		},
		"another turn": {
			drivestore.Task{Phase: drivestore.PhaseWaiting, Work: &drivestore.Work{
				Step: drivestore.StepTurn, On: "the discussion's turn to end", Since: since,
			}},
			lookaround.MoverBlocked, "waiting for the discussion's turn to end", true,
		},
		"its base": {
			drivestore.Task{Phase: drivestore.PhaseParked, After: "FT-9"},
			lookaround.MoverBlocked, "waiting on FT-9", false,
		},
	} {
		t.Run(name, func(t *testing.T) {
			f, _ := asking(t)
			root := f.target.Layout.StorageRoot.Path()

			c.task.ID = "FT-1"

			rec := &drivestore.Record{Created: since, Tasks: []drivestore.Task{c.task}}
			if err := drivestore.Create(root, rec); err != nil {
				t.Fatal(err)
			}

			lease, err := drivestore.Acquire(root, drivestore.DriveKey(rec.Number), rec.Number)
			if err != nil {
				t.Fatal(err)
			}

			f.wantMove(t, c.mover, c.text)

			for where, p := range f.moves(t) {
				if timed := p.GetSince() != nil; timed != c.timed || timed && !p.GetSince().AsTime().Equal(since) {
					t.Errorf("%s: since = %v", where, p.GetSince())
				}
			}

			card, err := (&artifactService{sup: f.sup}).GetTaskCard(t.Context(),
				connect.NewRequest(&f10v1.GetTaskCardRequest{Project: f.dir, Task: "FT-1"}))
			if err != nil {
				t.Fatal(err)
			}

			got := card.Msg.GetCard()
			if got.GetNext().GetCommand() != "" || c.mover == lookaround.MoverDrive && len(got.GetActions()) > 0 {
				t.Errorf("the card offers %v and %v", got.GetNext(), got.GetActions())
			}

			var list bytes.Buffer
			links := render.LinksFor(&list, false)
			if err := drive.DriveList(t.Context(), &list, links, "", root, true, nil, nil); err != nil {
				t.Fatal(err)
			}

			want := c.text
			if c.timed {
				want += ", 4m"
			}

			if name == "tests" {
				want += ", slow: look at /logs/FT-1.log"
			}

			if !strings.Contains(list.String(), want+"\n") {
				t.Errorf("the batches' list lacks %q:\n%s", want, list.String())
			}

			lease.Release()

			for where, p := range f.moves(t) {
				if p.GetMove() == c.text || p.GetSince() != nil {
					t.Errorf("%s still says %q of a batch that is gone", where, p.GetMove())
				}
			}
		})
	}
}
