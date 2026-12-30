package skill

import (
	"strings"
	"testing"
	"time"

	"google.golang.org/protobuf/types/known/timestamppb"

	f10v1 "github.com/amberpixels/f10/cli/gen/f10/v1"
)

func TestRender(t *testing.T) {
	t.Parallel()

	now := time.Unix(10_000, 0)
	run := func(state f10v1.SkillRunState, r *f10v1.SkillRun) *f10v1.SkillRun {
		r.Skill, r.State, r.Started = "audit", state, timestamppb.New(now.Add(-5*time.Minute))

		return r
	}

	for _, c := range []struct {
		runs    []*f10v1.SkillRun
		blocked string
		want    []string
	}{
		{want: []string{"no skill is running", "can be started: audit"}},
		{
			runs: []*f10v1.SkillRun{run(f10v1.SkillRunState_SKILL_RUN_STATE_STOPPED,
				&f10v1.SkillRun{Args: "all", Step: "reviewers", Why: "it reached a usage limit"})},
			want: []string{"audit all  stopped at reviewers: it reached a usage limit, started 5m0s ago"},
		},
		{
			runs: []*f10v1.SkillRun{run(f10v1.SkillRunState_SKILL_RUN_STATE_REPORTED, &f10v1.SkillRun{Report: "x"})},
			want: []string{"audit  reported, started", "report: f10 audit show x"},
		},
		{
			runs:    []*f10v1.SkillRun{run(f10v1.SkillRunState_SKILL_RUN_STATE_ASKING, &f10v1.SkillRun{Ask: "k"})},
			blocked: "no session",
			want:    []string{"answer it: f10 inbox", "not now: no session"},
		},
	} {
		var b strings.Builder
		if err := Render(&b, &f10v1.ListSkillRunsResponse{
			Runs: c.runs, Skills: []string{"audit"}, Blocked: c.blocked,
		}, now); err != nil {
			t.Fatal(err)
		}

		for _, want := range c.want {
			if !strings.Contains(b.String(), want) {
				t.Errorf("missing %q:\n%s", want, b.String())
			}
		}
	}
}
