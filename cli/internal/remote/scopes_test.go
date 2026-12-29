package remote

import (
	"testing"

	"github.com/amberpixels/f10/cli/gen/f10/v1/f10v1connect"
)

// Which servers are up is read like the board. Starting one, stopping one
// and reading its log need the servers scope, which no other scope implies.
func TestServersScope(t *testing.T) {
	t.Parallel()

	acts := []string{
		f10v1connect.ServiceServiceStartServiceProcedure, f10v1connect.ServiceServiceStopServiceProcedure,
		f10v1connect.ServiceServiceRestartServiceProcedure, f10v1connect.ServiceServiceWatchServiceLogsProcedure,
	}

	others := Allows([]Scope{ScopeRead, ScopeAnswer, ScopeSteer, ScopeStart, ScopeFinish, ScopeDay})
	servers := Allows([]Scope{ScopeServers})

	if !others(f10v1connect.ServiceServiceListServicesProcedure) ||
		servers(f10v1connect.ServiceServiceListServicesProcedure) {
		t.Error("the list is not under read alone")
	}

	for _, proc := range acts {
		if others(proc) || !servers(proc) {
			t.Errorf("%s: every other scope %v, servers %v", proc, others(proc), servers(proc))
		}
	}
}
