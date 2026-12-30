package explain

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"connectrpc.com/connect"
	"github.com/urfave/cli/v3"

	f10v1 "github.com/amberpixels/f10/cli/gen/f10/v1"
	"github.com/amberpixels/f10/cli/internal/apiclient"
	"github.com/amberpixels/f10/cli/internal/ui"
)

// pollEvery is how often a waiting start asks where its run stands.
var pollEvery = time.Second

func startCommand() *cli.Command {
	return &cli.Command{
		Name: "start",
		Usage: "explain a task, a PR, a path, a symbol or a concept with a model that can only read this checkout, " +
			"and print the saved explain; one still current is printed instead",
		ArgsUsage: "<subject>",
		Flags: []cli.Flag{
			&cli.StringFlag{Name: "asked", Usage: "what you want to know about it, in `WORDS`"},
			&cli.BoolFlag{Name: "again", Usage: "explain it again though a saved explain is current"},
			&cli.BoolFlag{Name: "detach", Usage: "return once it runs, and leave it to the daemon"},
		},
		Action: runStart,
	}
}

func stopCommand() *cli.Command {
	return &cli.Command{
		Name: "stop", Usage: "stop an explain that runs, which then saves nothing", ArgsUsage: "<run>",
		Action: runStop,
	}
}

func runStart(ctx context.Context, cmd *cli.Command) error {
	subject := strings.TrimSpace(strings.Join(cmd.Args().Slice(), " "))
	if subject == "" {
		return ui.Refuse(ui.ExitUsage, "name a task, a PR, a path or a concept", "explain start takes a <subject>")
	}

	c, err := apiclient.Dial(ctx)
	if err != nil {
		return err
	}

	if cmd.Bool("detach") && c.InProcess() {
		return ui.Refuse(ui.ExitUsage, "leave out --detach",
			"explain start: no daemon runs here, so the explain would end with this command")
	}

	caller, err := c.Caller(cmd)
	if err != nil {
		return err
	}

	res, err := c.Explains.StartExplain(ctx, connect.NewRequest(&f10v1.StartExplainRequest{
		Subject: &f10v1.StartExplainRequest_Text{Text: subject},
		Asked:   cmd.String("asked"), Again: cmd.Bool("again"), Caller: caller,
	}))
	if err != nil {
		return apiclient.Err(err, cmd.Writer, cmd.ErrWriter)
	}

	if r := res.Msg.GetCurrent(); r != nil {
		fmt.Fprintf(cmd.ErrWriter, "explained already, and nothing has changed since: --again explains it again\n")

		return show(ctx, cmd.Writer, c, caller, r.GetName())
	}

	run := res.Msg.GetRun()
	if cmd.Bool("detach") {
		_, err := fmt.Fprintln(cmd.Writer, "run: "+run.GetId())

		return err
	}

	fmt.Fprintf(cmd.ErrWriter, "explaining %s, run %s\n", run.GetSubject(), run.GetId())

	return await(ctx, cmd, c, caller, run)
}

// await waits for the run's end. Ctrl+C leaves a run to the daemon, and
// stops one this process makes itself, which would leave its model running.
func await(
	ctx context.Context, cmd *cli.Command, c *apiclient.Clients, caller *f10v1.CallerContext, run *f10v1.ExplainRun,
) error {
	wait, stop := signal.NotifyContext(ctx, syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	for run.GetState() == f10v1.ExplainState_EXPLAIN_STATE_RUNNING {
		select {
		case <-wait.Done():
			if !c.InProcess() {
				return fmt.Errorf("stopped waiting: the explain still runs, and explain stop %s ends it", run.GetId())
			}

			_, err := c.Explains.StopExplain(
				context.WithoutCancel(ctx),
				connect.NewRequest(&f10v1.StopExplainRequest{Run: run.GetId(), Caller: caller}),
			)

			return errors.Join(errors.New("stopped, and nothing was saved"), err)
		case <-time.After(pollEvery):
		}

		res, err := c.Explains.ListExplainRuns(ctx, connect.NewRequest(&f10v1.ListExplainRunsRequest{
			Run: run.GetId(), Caller: caller,
		}))
		if err != nil {
			return apiclient.Err(err, cmd.Writer, cmd.ErrWriter)
		}

		run = res.Msg.GetRuns()[0]
	}

	if run.GetState() != f10v1.ExplainState_EXPLAIN_STATE_DONE {
		return errors.New("explain start: " + ended(run))
	}

	return show(ctx, cmd.Writer, c, caller, run.GetRecord())
}

func ended(r *f10v1.ExplainRun) string {
	if r.GetState() == f10v1.ExplainState_EXPLAIN_STATE_STOPPED {
		return "it was stopped, and nothing was saved"
	}

	return r.GetReason()
}

// show prints a saved explain as the skill does, then the name that opens it.
func show(ctx context.Context, w io.Writer, c *apiclient.Clients, caller *f10v1.CallerContext, name string) error {
	res, err := c.Records.GetRecord(ctx, connect.NewRequest(&f10v1.GetRecordRequest{
		Kind: f10v1.RecordKind_RECORD_KIND_EXPLAIN, Name: name, Caller: caller,
	}))
	if err != nil {
		return apiclient.Err(err, w, w)
	}

	_, err = fmt.Fprintf(w, "%s\nexplain: %s\n", res.Msg.GetText(), name)

	return err
}

func runStop(ctx context.Context, cmd *cli.Command) error {
	if cmd.Args().Len() != 1 {
		return ui.Refuse(ui.ExitUsage, "pass the run explain start printed", "explain stop: name one <run>")
	}

	c, err := apiclient.Dial(ctx)
	if err != nil {
		return err
	}

	caller, err := c.Caller(cmd)
	if err != nil {
		return err
	}

	res, err := c.Explains.StopExplain(ctx, connect.NewRequest(&f10v1.StopExplainRequest{
		Run: cmd.Args().First(), Caller: caller,
	}))
	if err != nil {
		return apiclient.Err(err, cmd.Writer, cmd.ErrWriter)
	}

	r := res.Msg.GetRun()
	if r.GetState() == f10v1.ExplainState_EXPLAIN_STATE_DONE {
		_, err = fmt.Fprintln(cmd.Writer, "it had ended already: explain show "+r.GetRecord())

		return err
	}

	_, err = fmt.Fprintln(cmd.Writer, ended(r))

	return err
}
