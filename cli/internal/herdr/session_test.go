package herdr

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/amberpixels/f10/cli/internal/agentctl"
	"github.com/amberpixels/f10/cli/internal/shell"
)

// Two clients calling one backend at once each reach Herdr in their own
// session, whichever the daemon registered last.
func TestSessionOnTheContextWinsOverTheBackends(t *testing.T) {
	b := Backend{Env: []string{"HERDR_ENV=1", "HERDR_SOCKET=newest"}}
	one := []string{"HERDR_ENV=1", "HERDR_SOCKET=one"}
	two := []string{"HERDR_ENV=1", "HERDR_SOCKET=two"}

	for _, c := range []struct {
		ctx  context.Context
		want []string
	}{
		{agentctl.WithSession(t.Context(), one), one},
		{agentctl.WithSession(t.Context(), two), two},
		{t.Context(), b.Env},
		{agentctl.WithSession(t.Context(), nil), b.Env},
	} {
		if got := shell.EnvOf(b.scope(c.ctx)); !slices.Equal(got, c.want) {
			t.Errorf("scope = %v, want %v", got, c.want)
		}
	}
}

// The pane is read even outside a session: an ask records it whatever
// HERDR_ENV says.
func TestHereReadsEachFieldOnItsOwn(t *testing.T) {
	t.Setenv("HERDR_ENV", "")
	t.Setenv("HERDR_WORKSPACE_ID", "w1")
	t.Setenv("HERDR_PANE_ID", "w1:p2")

	if got, want := New("").Here(), (agentctl.Place{Workspace: "w1", Slot: "w1:p2"}); got != want {
		t.Errorf("Here from the process = %+v, want %+v", got, want)
	}

	b := Backend{Env: []string{"HERDR_ENV=1", "HERDR_PANE_ID=w2:p1"}}
	if got, want := b.Here(), (agentctl.Place{Inside: true, Slot: "w2:p1"}); got != want {
		t.Errorf("Here from Env = %+v, want %+v", got, want)
	}
}

func TestReportStatusThroughTheBackend(t *testing.T) {
	calls := fake(t, shell.Result{Stdout: `{"result":{}}`})
	b := New("/repo")

	if err := b.ReportStatus(t.Context(), "w1:p2", agentctl.SlotBlocked, "Merge?"); err != nil {
		t.Fatal(err)
	}

	if err := b.ReportStatus(t.Context(), "w1:p2", agentctl.SlotReleased, ""); err != nil {
		t.Fatal(err)
	}

	if len(*calls) != 2 ||
		!strings.HasPrefix(
			(*calls)[0],
			"herdr pane report-agent w1:p2 --source f10:inbox --agent claude --state blocked ",
		) ||
		!strings.HasPrefix((*calls)[1], "herdr pane release-agent w1:p2 --source f10:inbox ") {
		t.Errorf("calls = %q", *calls)
	}
}

func TestErrNotInsideNamesHerdr(t *testing.T) {
	if !errors.Is(ErrNotInside, agentctl.ErrNotInside) || ErrNotInside.Error() != "not inside a Herdr session" {
		t.Errorf("ErrNotInside = %v", ErrNotInside)
	}
}
