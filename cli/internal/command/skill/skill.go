// Package skill is the f10 skill noun. It starts a skill that needs no task,
// such as an audit, on the project, lists where each started one stands, and
// closes one that is over. Every verb goes through the daemon, as f10 web's
// own controls do.
package skill

import (
	"context"
	"fmt"
	"io"
	"strings"
	"time"

	"connectrpc.com/connect"
	"github.com/urfave/cli/v3"
	"google.golang.org/protobuf/encoding/protojson"

	f10v1 "github.com/amberpixels/f10/cli/gen/f10/v1"
	"github.com/amberpixels/f10/cli/internal/apiclient"
	"github.com/amberpixels/f10/cli/internal/edition"
	"github.com/amberpixels/f10/cli/internal/ui"
)

// Command is the skill noun.
func Command() *cli.Command {
	return &cli.Command{
		Name:  "skill",
		Usage: "run a skill that needs no task, such as audit, in an agent of its own, and see where it stands",
		Commands: []*cli.Command{
			{
				Name: "start",
				Usage: "open an agent for the skill in a worktree of its own; its questions come to the inbox. " +
					"One run of a skill at a time",
				ArgsUsage: "audit [since <ref | yyyy-mm-dd> | all]",
				Action:    runStart,
			},
			{
				Name:   "list",
				Usage:  "the started skills with where each stands, and the ones that can be started",
				Flags:  []cli.Flag{ui.JSONFlag("the answer as JSON")},
				Action: runList,
			},
			{
				Name:      "close",
				Usage:     "end a run that is over: its workspace, then its worktree, kept when it holds work",
				ArgsUsage: "<skill>",
				Action:    runClose,
			},
		},
	}
}

var jsonOut = protojson.MarshalOptions{UseProtoNames: true, EmitDefaultValues: true, Multiline: true, Indent: "  "}

func dial(ctx context.Context, cmd *cli.Command) (*apiclient.Clients, *f10v1.CallerContext, error) {
	c, err := apiclient.Dial(ctx)
	if err != nil {
		return nil, nil, err
	}

	caller, err := c.Caller(cmd)

	return c, caller, err
}

func runStart(ctx context.Context, cmd *cli.Command) error {
	if cmd.Args().Len() == 0 {
		return ui.Refuse(ui.ExitUsage, edition.CLI()+" skill list names the ones that can be started",
			"skill start: name one <skill>")
	}

	c, caller, err := dial(ctx, cmd)
	if err != nil {
		return err
	}

	res, err := c.Runs.StartSkill(ctx, connect.NewRequest(&f10v1.StartSkillRequest{
		Skill: cmd.Args().First(), Args: strings.Join(cmd.Args().Tail(), " "), Caller: caller,
	}))
	if err != nil {
		return apiclient.Err(err, cmd.Writer, cmd.ErrWriter)
	}

	r := res.Msg.GetRun()
	for _, row := range [][2]string{
		{"skill", strings.TrimSpace(r.GetSkill() + " " + r.GetArgs())},
		{"branch", r.GetBranch()},
		{"path", r.GetWorktree()},
		{"workspace", r.GetWorkspaceId()},
	} {
		if _, err := fmt.Fprintf(cmd.Writer, "%-10s %s\n", row[0]+":", row[1]); err != nil {
			return err
		}
	}

	for _, n := range res.Msg.GetNotes() {
		if _, err := fmt.Fprintln(cmd.Writer, n); err != nil {
			return err
		}
	}

	return nil
}

func runList(ctx context.Context, cmd *cli.Command) error {
	c, caller, err := dial(ctx, cmd)
	if err != nil {
		return err
	}

	res, err := c.Runs.ListSkillRuns(ctx, connect.NewRequest(&f10v1.ListSkillRunsRequest{Caller: caller}))
	if err != nil {
		return apiclient.Err(err, cmd.Writer, cmd.ErrWriter)
	}

	if cmd.Bool("json") {
		out, err := jsonOut.Marshal(res.Msg)
		if err != nil {
			return err
		}

		_, err = fmt.Fprintln(cmd.Writer, string(out))

		return err
	}

	return Render(cmd.Writer, res.Msg, time.Now())
}

// Render prints the runs, one a line, then what can be started.
func Render(w io.Writer, m *f10v1.ListSkillRunsResponse, now time.Time) error {
	var b strings.Builder

	if len(m.GetRuns()) == 0 {
		b.WriteString("no skill is running\n")
	}

	for _, r := range m.GetRuns() {
		state := strings.ToLower(strings.TrimPrefix(r.GetState().String(), "SKILL_RUN_STATE_"))
		if r.GetStep() != "" && r.GetReport() == "" {
			state += " at " + r.GetStep()
		}

		if r.GetWhy() != "" {
			state += ": " + r.GetWhy()
		}

		fmt.Fprintf(&b, "%s  %s, started %s ago\n", strings.TrimSpace(r.GetSkill()+" "+r.GetArgs()), state,
			now.Sub(r.GetStarted().AsTime()).Round(time.Minute))

		if r.GetReport() != "" {
			fmt.Fprintf(&b, "  report: %s audit show %s\n", edition.CLI(), r.GetReport())
		}

		if r.GetAsk() != "" {
			fmt.Fprintf(&b, "  answer it: %s inbox\n", edition.CLI())
		}
	}

	fmt.Fprintf(&b, "can be started: %s\n", strings.Join(m.GetSkills(), ", "))

	if m.GetBlocked() != "" {
		fmt.Fprintf(&b, "not now: %s\n", m.GetBlocked())
	}

	_, err := io.WriteString(w, b.String())

	return err
}

func runClose(ctx context.Context, cmd *cli.Command) error {
	if cmd.Args().Len() != 1 {
		return ui.Refuse(ui.ExitUsage, "pass the skill's name, such as audit", "skill close: name one <skill>")
	}

	c, caller, err := dial(ctx, cmd)
	if err != nil {
		return err
	}

	res, err := c.Runs.CloseSkill(ctx, connect.NewRequest(&f10v1.CloseSkillRequest{
		Skill: cmd.Args().First(), Caller: caller,
	}))
	if err != nil {
		return apiclient.Err(err, cmd.Writer, cmd.ErrWriter)
	}

	msg := "closed " + cmd.Args().First()
	if res.Msg.GetKept() != "" {
		msg += "; " + res.Msg.GetKept()
	}

	_, err = fmt.Fprintln(cmd.Writer, msg)

	return err
}
