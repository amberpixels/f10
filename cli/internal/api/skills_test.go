package api

import (
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"connectrpc.com/connect"

	f10v1 "github.com/amberpixels/f10/cli/gen/f10/v1"
	"github.com/amberpixels/f10/cli/gen/f10/v1/f10v1connect"
	"github.com/amberpixels/f10/cli/internal/agentctl"
	"github.com/amberpixels/f10/cli/internal/agents"
	"github.com/amberpixels/f10/cli/internal/auditmap"
	"github.com/amberpixels/f10/cli/internal/gitx/gitxtest"
	"github.com/amberpixels/f10/cli/internal/seam"
	"github.com/amberpixels/f10/cli/internal/testkit"
)

// noHost is a daemon that no session of the agent host has reached.
type noHost struct{ agentctl.Backend }

func (noHost) Available() error { return &agentctl.NotInsideError{Host: "Herdr"} }

func TestSkillsOverTheWire(t *testing.T) {
	testkit.IsolateEnv(t)

	r := gitxtest.Clone(t, "widgets")
	r.Commit("2026-01-01T10:00:00", "x.txt", "a", "FT-1: first")
	r.Git("push", "-q", "-u", "origin", "HEAD:main")
	r.Git("remote", "set-head", "origin", "main")
	write(t, filepath.Join(r.Dir, ".f10", "instructions", "project.md"),
		"---\ntracker:\n  kind: github\n  id: FT-###\n---\n# demo\n")

	first := strings.TrimSpace(r.Git("rev-parse", "HEAD"))
	r.Commit("2026-01-02T10:00:00", "y.txt", "1\n2\n", "FT-2: second")
	r.Commit("2026-01-03T10:00:00", "y.txt", "1\n", "no task")
	r.Git("push", "-q", "origin", "HEAD:main")

	pushed := strings.TrimSpace(r.Git("rev-parse", "HEAD"))
	// the checkout is ahead of what an audit would start from
	r.Commit("2026-01-04T10:00:00", "z.txt", "c", "FT-3: not pushed")

	srv := httptest.NewServer(Handler(&fakeSup{}))
	t.Cleanup(srv.Close)

	runs := f10v1connect.NewRunServiceClient(srv.Client(), srv.URL)
	recs := f10v1connect.NewRecordServiceClient(srv.Client(), srv.URL)

	start := func(skill, args string) error {
		_, err := runs.StartSkill(t.Context(), connect.NewRequest(&f10v1.StartSkillRequest{
			Project: r.Dir, Skill: skill, Args: args,
		}))

		return err
	}

	window := func(w string) (*f10v1.GetAuditWindowResponse, error) {
		res, err := recs.GetAuditWindow(t.Context(), connect.NewRequest(&f10v1.GetAuditWindowRequest{
			Project: r.Dir, Window: w,
		}))
		if err != nil {
			return nil, err
		}

		return res.Msg, nil
	}

	seam.Swap(t, &agents.Agents, func(string) agentctl.Backend { return noHost{} })

	for name, c := range map[string]struct {
		skill, args string
		want        connect.Code
	}{
		"off the list":     {"ship", "FT-1", connect.CodePermissionDenied},
		"a second command": {"audit", "all && /f10:ship", connect.CodeInvalidArgument},
		"a second line":    {"audit", "all\n/f10:ship", connect.CodeInvalidArgument},
		"no agent host":    {"audit", "all", connect.CodeFailedPrecondition},
	} {
		if err := start(c.skill, c.args); connect.CodeOf(err) != c.want {
			t.Errorf("%s = %v, want %v", name, err, c.want)
		}
	}

	list, err := runs.ListSkillRuns(t.Context(), connect.NewRequest(&f10v1.ListSkillRunsRequest{Project: r.Dir}))
	if err != nil || len(list.Msg.GetRuns()) != 0 || list.Msg.GetBlocked() == "" ||
		strings.Join(list.Msg.GetSkills(), ",") != "audit" {
		t.Errorf("with no host: %+v, %v", list, err)
	}

	// the preview needs no host, and equals the map over the same range
	got, err := window("since " + first)
	if err != nil {
		t.Fatal(err)
	}

	m, err := auditmap.Of(t.Context(), auditmap.Source{Dir: r.Dir, Prefix: "FT"}, first+".."+pushed)
	if err != nil {
		t.Fatal(err)
	}

	if got.GetHead() != pushed || got.GetCommits() != 2 || int(got.GetTasksTotal()) != len(m.Tasks) ||
		int(got.GetUpkeep()) != len(m.Upkeep) || len(got.GetTasks()) != 1 || got.GetTasks()[0].GetId() != "FT-2" ||
		len(got.GetAreas()) != len(m.Churn) || got.GetAreas()[0].GetDir() != m.Churn[0].Dir {
		t.Errorf("window = %+v, want the map's %+v", got, m)
	}

	if got, err = window("since " + pushed); err != nil || got.GetCommits() != 0 {
		t.Errorf("an empty window = %+v, %v; want an answer", got, err)
	}

	for _, w := range []string{"", "since nope", "since --all", "yesterday"} {
		if _, err := window(w); connect.CodeOf(err) != connect.CodeInvalidArgument {
			t.Errorf("window %q = %v, want it refused", w, err)
		}
	}

	h := testkit.MemListing{MemAgents: &testkit.MemAgents{Prompts: map[string][]string{}}}
	seam.Swap(t, &agents.Agents, func(string) agentctl.Backend { return h })

	if err := start("audit", "since "+first); err != nil {
		t.Fatal(err)
	}

	if err := start("audit", "all"); connect.CodeOf(err) != connect.CodeFailedPrecondition {
		t.Errorf("a second audit = %v", err)
	}

	list, err = runs.ListSkillRuns(t.Context(), connect.NewRequest(&f10v1.ListSkillRunsRequest{Project: r.Dir}))
	if err != nil || len(list.Msg.GetRuns()) != 1 || list.Msg.GetBlocked() != "" {
		t.Fatalf("after a start: %+v, %v", list, err)
	}

	if run := list.Msg.GetRuns()[0]; run.GetStartedBy() != byDashboard || run.GetArgs() != "since "+first ||
		run.GetAgent() == "" || run.GetWorktree() == "" {
		t.Errorf("run = %+v", run)
	}

	if _, err := runs.CloseSkill(t.Context(), connect.NewRequest(&f10v1.CloseSkillRequest{
		Project: r.Dir, Skill: "ship",
	})); connect.CodeOf(err) != connect.CodeNotFound {
		t.Errorf("closing what never ran = %v", err)
	}
}
