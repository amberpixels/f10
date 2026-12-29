package finish

import (
	"context"
	"fmt"
	"strings"

	"github.com/amberpixels/f10/cli/internal/agentctl"
	"github.com/amberpixels/f10/cli/internal/render"
	"github.com/amberpixels/f10/cli/internal/services"
)

// listeners reads what listens on this machine, a var so a test names it.
var listeners = services.Listeners

// StopServices stops the task's services before its worktree goes: a
// server left running there would hold its port for a folder that is gone.
// It answers the report's row and its notes. A stop that fails is a note
// and never stops the finish, and a shared service is never stopped.
func StopServices(ctx context.Context, in FinishInput, checkout string) ([]render.Fact, []string) {
	reg := services.Registry{Dir: in.Storage.Services()}

	all, err := reg.List()
	if err != nil {
		return nil, []string{"the task's services were not read, so none was stopped: " + err.Error()}
	}

	var (
		mine    []services.Run
		stopped []string
		notes   []string
	)

	for _, r := range all {
		if r.Task != "" && strings.EqualFold(r.Task, in.Task.ID) {
			mine = append(mine, r)
		}
	}

	if len(mine) == 0 && !in.Services {
		return nil, nil
	}

	in.step("stopping the task's services")

	sup := services.Supervisor{Reg: reg, Listeners: listeners}

	for _, r := range mine {
		if r.Up() {
			st, err := sup.Stop(ctx, r)
			if err != nil {
				notes = append(notes, fmt.Sprintf("service %s was not stopped: %v", r.Service, err))

				continue
			}

			stopped = append(stopped, r.Service)

			if st.Left != nil {
				notes = append(notes, fmt.Sprintf("service %s is stopped, but %s (pid %d) still listens on port %d",
					r.Service, st.Left.Command, st.Left.PID, st.Left.Port))
			}
		}

		// the run's log goes with the task: nothing lists it once the worktree is gone
		_ = reg.Forget(r)
	}

	if checkout != "" {
		notes = append(notes, outsideNotes(ctx, checkout)...)
	}

	var rows []render.Fact
	if len(stopped) > 0 {
		rows = append(rows, render.Fact{Label: "services", Value: strings.Join(stopped, ", ") + " stopped"})
	}

	return rows, notes
}

// outsideNotes names each server started outside that still listens from
// checkout. It is somebody's own process, so finish leaves it running.
func outsideNotes(ctx context.Context, checkout string) []string {
	ls, err := listeners(ctx)
	if err != nil {
		return nil
	}

	var notes []string

	for _, o := range services.Outsiders(ls, nil, []services.Checkout{{Path: checkout}}, agentctl.IsAgent) {
		notes = append(notes, fmt.Sprintf(
			"a server started outside still listens on port %d from %s (%s, pid %d): it is left running",
			o.Port, o.Dir, o.Command, o.PID))
	}

	return notes
}
