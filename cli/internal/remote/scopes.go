package remote

import (
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/amberpixels/f10/cli/gen/agents/v1/agentsv1connect"
	"github.com/amberpixels/f10/cli/gen/f10/v1/f10v1connect"
	"github.com/amberpixels/f10/cli/internal/edition"
)

// A Scope is what a token lets a device do.
type Scope string

// The scopes a token can carry.
const (
	ScopeRead   Scope = "read"   // status, board, tasks, events, asks and agents
	ScopeAnswer Scope = "answer" // answer an ask
	ScopeSteer  Scope = "steer"  // send text to an agent
	ScopeStart  Scope = "start"  // start, drive or cancel one, create a task, run an explain
	ScopeFinish Scope = "finish" // finish a task, close its workspace
	ScopeDay    Scope = "day"    // change Now, a bundle or a sign-off, and open or answer the morning's pick
	// ScopeServers runs a project's declared services on this machine and
	// reads their logs, which may hold secrets, so no other scope implies it
	ScopeServers Scope = "servers"
)

// Scopes is every scope, in the order help lists them.
var Scopes = []Scope{ScopeRead, ScopeAnswer, ScopeSteer, ScopeStart, ScopeFinish, ScopeDay, ScopeServers}

// anyToken is a procedure every valid token may call.
const anyToken Scope = ""

// procedures is the scope each procedure needs on the tailnet. A procedure
// missing here, and every socket-only one, is refused, so a new method is
// unreachable remotely until it is placed.
var procedures = map[string]Scope{
	f10v1connect.DaemonServiceHelloProcedure:           anyToken,
	f10v1connect.DaemonServiceGetDaemonStatusProcedure: ScopeRead,
	f10v1connect.TaskServiceGetTaskProcedure:           ScopeRead,
	f10v1connect.RunServiceGetRunStatusProcedure:       ScopeRead,
	f10v1connect.BoardServiceGetBoardProcedure:         ScopeRead,
	f10v1connect.EventServiceWatchEventsProcedure:      ScopeRead,
	f10v1connect.EventServiceFollowProcedure:           ScopeRead,
	f10v1connect.ArtifactServiceListArtifactsProcedure: ScopeRead,
	f10v1connect.ArtifactServiceGetArtifactProcedure:   ScopeRead,
	f10v1connect.ArtifactServiceGetTaskCardProcedure:   ScopeRead,
	// each leaves out the kinds whose own call the token may not make
	f10v1connect.ArtifactServiceBrowseArtifactsProcedure:  ScopeRead,
	f10v1connect.ArtifactServiceGetArtifactNotesProcedure: ScopeRead,
	// code, but only a commit a findings file names
	f10v1connect.ArtifactServiceGetFindingFixProcedure:  ScopeRead,
	f10v1connect.RecordServiceListRecordsProcedure:      ScopeRead,
	f10v1connect.RecordServiceGetRecordProcedure:        ScopeRead,
	f10v1connect.RecordServiceGetAuditWindowProcedure:   ScopeRead,
	f10v1connect.RunServiceListSkillRunsProcedure:       ScopeRead,
	f10v1connect.ExplainServiceListExplainRunsProcedure: ScopeRead,
	f10v1connect.TaskServiceFindTasksProcedure:          ScopeRead,
	f10v1connect.DayServiceGetDayProcedure:              ScopeRead,
	f10v1connect.DayServiceGetCandidatesProcedure:       ScopeRead,
	f10v1connect.NowServiceGetNowProcedure:              ScopeRead,
	f10v1connect.NowServiceGetFinishedProcedure:         ScopeRead,
	f10v1connect.DayServiceGetPickProcedure:             ScopeRead,
	f10v1connect.DayServiceListDaysProcedure:            ScopeRead,
	f10v1connect.ProjectServiceListProjectsProcedure:    ScopeRead,
	f10v1connect.ProjectServiceResolveProjectProcedure:  ScopeRead,
	// config and code: a device that reads the board may read how it is drawn
	f10v1connect.ProjectServiceGetDashboardProcedure:     ScopeRead,
	f10v1connect.ProjectServiceGetDashboardFileProcedure: ScopeRead,
	// the handler withholds what only this machine may see
	f10v1connect.ProjectServiceGetSettingsProcedure:     ScopeRead,
	f10v1connect.RunServiceListDrivesProcedure:          ScopeRead,
	f10v1connect.RunServiceListBatchesProcedure:         ScopeRead,
	agentsv1connect.InboxServiceListAsksProcedure:       ScopeRead,
	agentsv1connect.AgentServiceListWorkspacesProcedure: ScopeRead,
	agentsv1connect.AgentServiceListAgentsProcedure:     ScopeRead,
	agentsv1connect.AgentServiceGetAgentStatusProcedure: ScopeRead,
	agentsv1connect.InboxServiceAnswerAskProcedure:      ScopeAnswer,
	agentsv1connect.AgentServiceSendTextProcedure:       ScopeSteer,
	f10v1connect.RunServiceForwardProcedure:             ScopeSteer,
	f10v1connect.RunServiceStartProcedure:               ScopeStart,
	f10v1connect.RunServiceDriveProcedure:               ScopeStart,
	f10v1connect.RunServiceCancelDriveProcedure:         ScopeStart,
	f10v1connect.RunServiceStartBatchProcedure:          ScopeStart,
	f10v1connect.RunServiceResumeProcedure:              ScopeStart,
	f10v1connect.RunServiceStopBatchProcedure:           ScopeStart,
	f10v1connect.RunServiceStartSkillProcedure:          ScopeStart,
	f10v1connect.RunServiceCloseSkillProcedure:          ScopeStart,
	f10v1connect.TaskServiceCreateTaskProcedure:         ScopeStart,
	// only the form that creates a task asks it, and it names a person
	f10v1connect.TaskServiceGetNewTaskDefaultsProcedure: ScopeStart,
	// an explain spends model use as a start does, and can do less
	f10v1connect.ExplainServiceStartExplainProcedure: ScopeStart,
	f10v1connect.ExplainServiceAskExplainProcedure:   ScopeStart,
	f10v1connect.ExplainServiceStopExplainProcedure:  ScopeStart,
	f10v1connect.RunServiceFinishProcedure:           ScopeFinish,
	// it decides whether the merge closes the task, which is finish's call
	f10v1connect.RunServiceDeclarePartProcedure:         ScopeFinish,
	agentsv1connect.AgentServiceCloseWorkspaceProcedure: ScopeFinish,
	f10v1connect.NowServiceProposeNowProcedure:          ScopeDay,
	f10v1connect.NowServiceEditNowProcedure:             ScopeDay,
	f10v1connect.NowServicePutOffProcedure:              ScopeDay,
	f10v1connect.DayServiceProposeDayProcedure:          ScopeDay,
	f10v1connect.DayServiceEditDayProcedure:             ScopeDay,
	f10v1connect.DayServiceMoveTaskProcedure:            ScopeDay,
	f10v1connect.DayServiceMarkCandidateProcedure:       ScopeDay,
	f10v1connect.DayServiceOpenPickProcedure:            ScopeDay,
	f10v1connect.DayServiceAnswerPickProcedure:          ScopeDay,
	f10v1connect.DayServiceCancelPickProcedure:          ScopeDay,
	// a bundle and its sign-offs are part of what Now shows
	f10v1connect.BundleServiceEditBundleProcedure: ScopeDay,
	f10v1connect.BundleServiceSignOffProcedure:    ScopeDay,
	// which servers are up is read like the board, and what they log is not
	f10v1connect.ServiceServiceListServicesProcedure:     ScopeRead,
	f10v1connect.ServiceServiceStartServiceProcedure:     ScopeServers,
	f10v1connect.ServiceServiceStopServiceProcedure:      ScopeServers,
	f10v1connect.ServiceServiceRestartServiceProcedure:   ScopeServers,
	f10v1connect.ServiceServiceWatchServiceLogsProcedure: ScopeServers,
}

// socketOnly are the procedures no token reaches. Stopping the daemon ends
// every drive on the machine, a watch registers local paths, a nudge comes
// only from an agent's own hooks, and a certificate retry runs tailscale.
// Opening f10 web hands out the way into the local listener.
var socketOnly = map[string]bool{
	f10v1connect.DaemonServiceOpenDashboardProcedure:    true,
	f10v1connect.DaemonServiceStopDaemonProcedure:       true,
	f10v1connect.DaemonServiceWatchProjectProcedure:     true,
	f10v1connect.DaemonServiceNudgeProcedure:            true,
	f10v1connect.DaemonServiceRetryCertificateProcedure: true,
}

// machineOnly are the procedures of this machine's own user: over the socket,
// or in the browser session the local listener opened. No device token
// reaches one, since a setting can let a device in or make the daemon act
// with nobody watching.
var machineOnly = map[string]bool{
	f10v1connect.ProjectServiceChangeSettingProcedure: true,
	f10v1connect.ProjectServiceCheckSettingProcedure:  true,
}

// OnlyHere is why another device changes no setting, for the person at it.
func OnlyHere() string {
	return "Settings are changed only on the computer " + edition.CLI() + " runs on."
}

// loopbackOnly are the procedures that take no token and answer only on the
// local listener: the code exchange is how a browser there gets its token.
var loopbackOnly = map[string]bool{
	f10v1connect.DaemonServiceExchangeDashboardCodeProcedure: true,
}

// Procedures is every procedure tok may call on the tailnet, sorted, so a
// client hides what it cannot call without a scope table of its own.
func Procedures(tok Token) []string {
	var out []string

	for proc, scope := range procedures {
		if scope == anyToken || tok.Has(scope) {
			out = append(out, proc)
		}
	}

	if tok.session {
		out = slices.AppendSeq(out, maps.Keys(machineOnly))
	}

	slices.Sort(out)

	return out
}

// Allows reports whether scopes reach a procedure as an operation: placed
// in the table under one of them. Socket-only procedures and those any token
// may call (Hello) are plumbing, and those of the machine's user are not for a
// model, so none of them is allowed here.
func Allows(scopes []Scope) func(procedure string) bool {
	return func(procedure string) bool {
		scope, ok := procedures[procedure]

		return ok && scope != anyToken && slices.Contains(scopes, scope)
	}
}

// ParseScopes reads `--scope` values, each one name or a comma list.
func ParseScopes(values []string) ([]Scope, error) {
	var out []Scope

	for _, v := range values {
		for name := range strings.SplitSeq(v, ",") {
			name = strings.TrimSpace(name)
			if name == "" {
				continue
			}

			s, ok := scopeNamed(name)
			if !ok {
				return nil, fmt.Errorf("unknown scope %q: use %s", name, ScopeList())
			}

			if !slices.Contains(out, s) {
				out = append(out, s)
			}
		}
	}

	if len(out) == 0 {
		return nil, fmt.Errorf("a token needs at least one scope: %s", ScopeList())
	}

	return out, nil
}

// ScopeList is the scope names joined for a message.
func ScopeList() string {
	names := make([]string, len(Scopes))
	for i, s := range Scopes {
		names[i] = string(s)
	}

	return strings.Join(names, ", ")
}

func scopeNamed(name string) (Scope, bool) {
	for _, s := range Scopes {
		if string(s) == name {
			return s, true
		}
	}

	return "", false
}
