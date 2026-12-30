package projectload

import (
	"cmp"
	"context"
	"strings"

	"github.com/amberpixels/f10/cli/internal/facts"
	"github.com/amberpixels/f10/cli/internal/gitx"
	"github.com/amberpixels/f10/cli/internal/runplan"
	"github.com/amberpixels/f10/cli/internal/target"
)

// A step's profile is the merged agents map with a run's profile laid over
// `default`, then `default` overlaid segment by segment by `<step>` and
// `<step>.<kind>`. Only the task agent and the spawning steps read a key;
// any other key is accepted and idle until a lever exists.

// defaultReach is what runs on the default key; a spawning step's is
// facts.SpawnerReach.
const defaultReach = "the task's agent (f10 start)"

// AgentReachNone is the line for a step no lever reaches.
const AgentReachNone = "no lever yet: runs inline on the task agent's profile"

// An AgentLine is one step as `f10 agents` prints it.
type AgentLine struct {
	Step    string            `json:"step"`
	Kind    string            `json:"kind,omitempty"` // the task kind the line is for
	Profile string            `json:"profile"`
	Agent   string            `json:"agent"` // the agent kind
	Model   string            `json:"model,omitempty"`
	Effort  string            `json:"effort,omitempty"`
	Tool    agentTool         `json:"tool"`
	Sources map[string]string `json:"sources,omitempty"`
	Reach   string            `json:"reach"`
	Notes   []string          `json:"notes,omitempty"`
}

// String is the line: `review: claude:opus:high  (model: default (declared
// (user, ~/.f10/agents.md)), effort: review (declared (main, frontmatter)))
// Agent tool: model opus, effort high  - the blind reviewer, a subagent`.
func (l AgentLine) String() string {
	name := l.Step
	if l.Kind != "" {
		name += "." + l.Kind
	}

	var b strings.Builder

	b.WriteString(name + ": " + l.Profile)

	var from []string

	for _, seg := range []string{"model", "effort"} {
		if s := l.Sources[seg]; s != "" {
			from = append(from, seg+": "+s)
		}
	}

	if len(from) > 0 {
		b.WriteString("  (" + strings.Join(from, ", ") + ")")
	} else {
		b.WriteString("  (the kind's default: no flag passed)")
	}

	if l.Reach != AgentReachNone {
		var tool []string
		if l.Tool.Model != "" {
			tool = append(tool, "model "+l.Tool.Model)
		}

		if l.Tool.Effort != "" {
			tool = append(tool, "effort "+l.Tool.Effort)
		}

		if len(tool) > 0 {
			b.WriteString("  Agent tool: " + strings.Join(tool, ", "))
		}
	}

	b.WriteString("  - " + l.Reach)

	for _, n := range l.Notes {
		b.WriteString("\n  " + n)
	}

	return b.String()
}

// An agentTool is the profile as the Agent tool takes it.
type agentTool struct {
	Model  string `json:"model,omitempty"`
	Effort string `json:"effort,omitempty"`
}

// AgentMap is the agents map a run in t's checkout resolves, a run's pace
// and profile laid over it when given.
func AgentMap(ctx context.Context, t *target.Target, pace, profile string) (runplan.AgentMap, error) {
	run, err := runplan.ResolveRun(ctx, t.Effective, runplan.RunInput{
		Pace:    pace,
		Profile: profile,
		Main:    cmp.Or(t.Layout.MainRoot, t.Layout.CheckoutRoot),
		Branch:  gitx.CurrentBranch(ctx, t.Layout.CheckoutRoot),
	})
	if err != nil {
		return nil, err
	}

	// no flag: the branch's record is what the task agent started on, so a
	// spawning step's subagent follows it
	return run.Agents(ctx)
}

// StepAgentLines is a line per step, and per task kind a step's key is
// scoped by unless kind picks one.
func StepAgentLines(m runplan.AgentMap, steps []string, kind string) []AgentLine {
	var lines []AgentLine

	for _, step := range steps {
		step = strings.ToLower(strings.TrimSpace(step))
		if step == "" {
			continue
		}

		kinds := []string{kind}
		if kind == "" {
			kinds = append(kinds, m.KindsScoped(step)...)
		}

		for _, k := range kinds {
			lines = append(lines, AgentLineFor(m, step, k, runplan.ClaudeSettingsPath()))
		}
	}

	return lines
}

func AgentLineFor(m runplan.AgentMap, step, kind, settings string) AgentLine {
	r := m.ProfileFor(step, kind)
	toolModel, toolEffort := r.Profile.Tool()

	reach, ok := facts.SpawnerReach[step]

	switch {
	case step == facts.AgentKeyDefault:
		reach = defaultReach
	case step == facts.ExplainStep:
		// no Agent tool: the profile goes on claude's own command line
		reach, toolModel, toolEffort = facts.ExplainReach, "", ""
	case !ok:
		reach = AgentReachNone
	}

	return AgentLine{
		Step:    step,
		Kind:    kind,
		Profile: r.Profile.String(),
		Agent:   r.Profile.Kind,
		Model:   r.Profile.Model,
		Effort:  r.Profile.Effort,
		Tool:    agentTool{Model: toolModel, Effort: toolEffort},
		Sources: r.Sources,
		Reach:   reach,
		Notes:   r.Lines(settings),
	}
}
