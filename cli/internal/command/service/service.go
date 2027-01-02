// Package service is the f10 service noun. It starts, stops, lists and
// reads the project's declared services, such as its web app. Every verb
// goes through the daemon, so a person, an agent and f10 web see the
// same entry.
package service

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"text/tabwriter"
	"time"

	"connectrpc.com/connect"
	"github.com/urfave/cli/v3"
	"google.golang.org/protobuf/encoding/protojson"

	f10v1 "github.com/amberpixels/f10/cli/gen/f10/v1"
	"github.com/amberpixels/f10/cli/internal/agentctl"
	"github.com/amberpixels/f10/cli/internal/agents"
	"github.com/amberpixels/f10/cli/internal/apiclient"
	"github.com/amberpixels/f10/cli/internal/command"
	"github.com/amberpixels/f10/cli/internal/edition"
	"github.com/amberpixels/f10/cli/internal/facts"
	"github.com/amberpixels/f10/cli/internal/ledger"
	"github.com/amberpixels/f10/cli/internal/services"
	"github.com/amberpixels/f10/cli/internal/target"
	"github.com/amberpixels/f10/cli/internal/ui"
)

// DefaultTimeout is how long --wait waits for a service to be ready.
const DefaultTimeout = 2 * time.Minute

var taskFlag = &cli.StringFlag{
	Name:  "task",
	Usage: "the task whose services these are, as an `id`; without it, the branch's task",
}

// Command is the service noun.
func Command() *cli.Command {
	return &cli.Command{
		Name:  "service",
		Usage: "start, stop, list and read the project's declared services, such as its web app",
		Commands: []*cli.Command{
			{
				Name: "start",
				Usage: "start the task's services, or the named ones; one that already runs is answered as it is. " +
					"With no name: every service of the task and every shared one",
				ArgsUsage: "[<name>...]",
				Flags: []cli.Flag{
					taskFlag,
					&cli.BoolFlag{
						Name:  "wait",
						Usage: "return once each is ready, or refuse with its state and its log's end",
					},
					&cli.DurationFlag{Name: "timeout", Value: DefaultTimeout, Usage: "how long --wait waits"},
					&cli.BoolFlag{Name: "no-pane", Usage: "open no pane beside the agent for the log"},
				},
				Action: runStart,
			},
			{
				Name:      "stop",
				Usage:     "stop the task's services, or the named ones; a shared one only by name",
				ArgsUsage: "[<name>...]",
				Flags:     []cli.Flag{taskFlag},
				Action:    runStop,
			},
			{
				Name:      "restart",
				Usage:     "stop the task's running services, or the named ones, and start each on the port it had",
				ArgsUsage: "[<name>...]",
				Flags: []cli.Flag{
					taskFlag,
					&cli.BoolFlag{Name: "wait", Usage: "return once each is ready again"},
					&cli.DurationFlag{Name: "timeout", Value: DefaultTimeout, Usage: "how long --wait waits"},
				},
				Action: runRestart,
			},
			{
				Name:  "list",
				Usage: "every task's services with their state, port and address, the shared ones, and the servers started outside",
				Flags: []cli.Flag{
					&cli.StringFlag{Name: "task", Usage: "only this task's services and the shared ones, as an `id`"},
					&cli.BoolFlag{Name: "json", Usage: "the answer as JSON"},
				},
				Action: runList,
			},
			{
				Name:      "logs",
				Usage:     "print a service's log",
				ArgsUsage: "<name>",
				Flags: []cli.Flag{
					taskFlag,
					&cli.BoolFlag{
						Name:    "follow",
						Aliases: []string{"f"},
						Usage:   "keep printing what is written, through a restart too",
					},
					&cli.IntFlag{
						Name:  "lines",
						Value: 200,
						Usage: "start this many `lines` before the end; 0 prints the whole log",
					},
				},
				Action: runLogs,
			},
			{
				Name:      "show",
				Usage:     "follow a service's log in a pane beside the agent; closing the pane stops nothing (exit 3: no pane here)",
				ArgsUsage: "<name>",
				Flags:     []cli.Flag{taskFlag},
				Action:    runShow,
			},
			{
				Name:      "exec",
				Hidden:    true,
				Category:  command.Plumbing,
				Usage:     "run a service's command, its log and its state: the wrapper a start leaves behind",
				ArgsUsage: "<spec.json>",
				Action:    runExec,
			},
		},
	}
}

var jsonOut = protojson.MarshalOptions{UseProtoNames: true, EmitDefaultValues: true, Multiline: true, Indent: "  "}

// env is what a verb needs: the clients, the caller and the task.
type env struct {
	c      *apiclient.Clients
	caller *f10v1.CallerContext
	t      *target.Target
	task   string
}

// load dials the daemon and settles the task. It is the one named, else
// the branch's. With neither there is none, as in the main checkout.
func load(ctx context.Context, cmd *cli.Command) (env, error) {
	t, err := target.For(ctx, cmd)
	if err != nil {
		return env{}, err
	}

	c, err := apiclient.Dial(ctx)
	if err != nil {
		return env{}, err
	}

	caller, err := c.Caller(cmd)
	if err != nil {
		return env{}, err
	}

	e := env{c: c, caller: caller, t: t}

	if named := strings.TrimSpace(cmd.String("task")); named != "" {
		r, err := t.Reference(ctx, named)
		if err != nil {
			return env{}, ui.Refuse(
				ui.ExitUsage,
				"pass a task id, such as --task ABC-12",
				"service: --task %s: %v",
				named,
				err,
			)
		}

		e.task = r.Head().ID
	} else if r, err := t.BranchReference(ctx, ""); err == nil {
		e.task = r.Head().ID
	}

	return e, nil
}

func waitSeconds(cmd *cli.Command) int32 {
	if !cmd.Bool("wait") {
		return 0
	}

	return int32(max(cmd.Duration("timeout"), time.Second) / time.Second) //nolint:gosec // seconds of a timeout
}

func runStart(ctx context.Context, cmd *cli.Command) error {
	e, err := load(ctx, cmd)
	if err != nil {
		return err
	}

	res, err := e.c.Services.StartService(ctx, connect.NewRequest(&f10v1.StartServiceRequest{
		Task: e.task, Services: cmd.Args().Slice(), WaitSeconds: waitSeconds(cmd), Caller: e.caller,
	}))
	if err != nil {
		return apiclient.Err(err, cmd.Writer, cmd.ErrWriter)
	}

	// each line says whether this call started the service, so a caller
	// that stops what it started leaves alone what was already up
	fresh := res.Msg.GetStarted()
	printRunsWith(cmd.Writer, res.Msg.GetRuns(), func(r *f10v1.ServiceRun) string {
		if slices.Contains(fresh, r.GetRun()) {
			return "started"
		}

		return "already up"
	})

	if cmd.Bool("no-pane") || e.t.Effective.PaneCommands != facts.PanePane {
		return nil
	}

	// a log pane per service this call started. One already up keeps the
	// pane it has, or none
	for _, r := range res.Msg.GetRuns() {
		if slices.Contains(fresh, r.GetRun()) {
			_ = e.openPane(ctx, r)
		}
	}

	return nil
}

func runStop(ctx context.Context, cmd *cli.Command) error {
	e, err := load(ctx, cmd)
	if err != nil {
		return err
	}

	res, err := e.c.Services.StopService(ctx, connect.NewRequest(&f10v1.StopServiceRequest{
		Task: e.task, Services: cmd.Args().Slice(), Caller: e.caller,
	}))
	if err != nil {
		return apiclient.Err(err, cmd.Writer, cmd.ErrWriter)
	}

	if len(res.Msg.GetRuns()) == 0 {
		_, err := fmt.Fprintln(cmd.Writer, "no service of the task is running")

		return err
	}

	printRuns(cmd.Writer, res.Msg.GetRuns())

	for _, r := range res.Msg.GetRuns() {
		e.closePane(ctx, r.GetRun())
	}

	return nil
}

func runRestart(ctx context.Context, cmd *cli.Command) error {
	e, err := load(ctx, cmd)
	if err != nil {
		return err
	}

	res, err := e.c.Services.RestartService(ctx, connect.NewRequest(&f10v1.RestartServiceRequest{
		Task: e.task, Services: cmd.Args().Slice(), WaitSeconds: waitSeconds(cmd), Caller: e.caller,
	}))
	if err != nil {
		return apiclient.Err(err, cmd.Writer, cmd.ErrWriter)
	}

	if len(res.Msg.GetRuns()) == 0 {
		_, err := fmt.Fprintln(cmd.Writer, "no service of the task is running")

		return err
	}

	printRuns(cmd.Writer, res.Msg.GetRuns())

	return nil
}

func runList(ctx context.Context, cmd *cli.Command) error {
	e, err := load(ctx, cmd)
	if err != nil {
		return err
	}

	// list is every task's unless one is named: the branch's task narrows nothing
	res, err := e.c.Services.ListServices(ctx, connect.NewRequest(&f10v1.ListServicesRequest{
		Task: strings.TrimSpace(cmd.String("task")), Caller: e.caller,
	}))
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

	Render(cmd.Writer, res.Msg)

	return nil
}

func runLogs(ctx context.Context, cmd *cli.Command) error {
	if cmd.Args().Len() != 1 {
		return ui.Refuse(ui.ExitUsage, "name one service", "service logs: pass one <name>")
	}

	e, err := load(ctx, cmd)
	if err != nil {
		return err
	}

	req := &f10v1.WatchServiceLogsRequest{
		Task: e.task, Service: cmd.Args().First(), Tail: int32(cmd.Int("lines")), //nolint:gosec // a line count
		Follow: cmd.Bool("follow"), Caller: e.caller,
	}

	return apiclient.Err(FollowLog(ctx, cmd.Writer, e.c, req, apiclient.Dial), cmd.Writer, cmd.ErrWriter)
}

// FollowLog prints the log, and for a followed one asks again over dial's
// clients when its stream breaks. It never starts a daemon: it may be older
// than the one that took over.
func FollowLog(
	ctx context.Context, w io.Writer, c *apiclient.Clients, req *f10v1.WatchServiceLogsRequest,
	dial func(context.Context) (*apiclient.Clients, error),
) error {
	for {
		err := readLog(ctx, w, c, req)

		switch {
		case err == nil, errors.Is(ctx.Err(), context.Canceled):
			// Ctrl+C ends a followed log, which is no failure
			return nil
		case !req.GetFollow() || refused(err):
			return err
		}

		// the daemon went away, as in a restart, and the service did not:
		// ask again from where the log stood
		select {
		case <-ctx.Done():
			return nil
		case <-time.After(logRetry):
		}

		if c, err = dial(ctx); err != nil {
			return err
		}
	}
}

// logRetry is how long a followed log waits before it asks again.
const logRetry = 2 * time.Second

// readLog prints one stream of the log, and moves req to where it ended,
// so the next call goes on from there.
func readLog(ctx context.Context, w io.Writer, c *apiclient.Clients, req *f10v1.WatchServiceLogsRequest) error {
	stream, err := c.Services.WatchServiceLogs(ctx, connect.NewRequest(req))
	if err != nil {
		return err
	}
	defer stream.Close()

	for stream.Receive() {
		m := stream.Msg()

		if _, err := io.WriteString(w, m.GetText()); err != nil {
			return err
		}

		req.Run, req.Offset = m.GetRun(), m.GetOffset()
	}

	return stream.Err()
}

// refused reports an answer that asking again would not change.
func refused(err error) bool {
	return slices.Contains([]connect.Code{
		connect.CodeNotFound, connect.CodeInvalidArgument, connect.CodePermissionDenied,
		connect.CodeUnauthenticated, connect.CodeFailedPrecondition, connect.CodeUnimplemented,
	}, connect.CodeOf(err))
}

// inPlace is the fix for every way a pane cannot be had here.
const inPlace = "read it in place with `service logs -f <name>`"

func runShow(ctx context.Context, cmd *cli.Command) error {
	if cmd.Args().Len() != 1 {
		return ui.Refuse(ui.ExitUsage, "name one service", "service show: pass one <name>")
	}

	e, err := load(ctx, cmd)
	if err != nil {
		return err
	}

	name := cmd.Args().First()

	res, err := e.c.Services.ListServices(ctx, connect.NewRequest(&f10v1.ListServicesRequest{
		Task: e.task, Caller: e.caller,
	}))
	if err != nil {
		return apiclient.Err(err, cmd.Writer, cmd.ErrWriter)
	}

	for _, r := range append(res.Msg.GetRuns(), res.Msg.GetShared()...) {
		if r.GetService() != name || r.GetRun() == "" {
			continue
		}

		if err := e.openPane(ctx, r); err != nil {
			return ui.Refuse(ui.ExitDeclined, inPlace, "service show: %v", err)
		}

		_, err := fmt.Fprintf(cmd.Writer, "%s: its log follows in a pane beside the agent\n", name)

		return err
	}

	return ui.Refuse(ui.ExitUsage, edition.CLI()+" service start "+name+" starts it",
		"service show: %s was never started here, so it has no log", name)
}

// registry is where the project keeps its runs, for the pane a run's log
// is shown in.
func (e env) registry() services.Registry {
	return services.Registry{Dir: e.t.Layout.StorageRoot.Services()}
}

// openPane follows the run's log in a pane beside the agent. The pane is
// only a view: closing it stops nothing.
func (e env) openPane(ctx context.Context, r *f10v1.ServiceRun) error {
	host := agents.Agents(e.t.Dir)

	panes, ok := host.(agentctl.CommandPanes)
	if !ok {
		return fmt.Errorf("%s has no command panes", host.Name())
	}

	here := host.Here()
	if here.Slot == "" {
		return errors.New("no agent pane here to open beside")
	}

	self, err := os.Executable()
	if err != nil {
		return err
	}

	line := quote(self) + " service logs --follow " + quote(r.GetService())
	if id := r.GetTask().GetId(); id != "" {
		line += " --task " + quote(id)
	}

	ref, err := panes.RunPane(ctx, agentctl.CommandPane{
		Label: r.GetService(), Target: here.Slot, Direction: "right", Dir: e.t.Dir, Line: line,
	})
	if err != nil {
		return err
	}

	return e.registry().SetPane(r.GetRun(), ref.ID, ref.Terminal)
}

// closePane closes the pane that shows a stopped run's log, when it is
// still the one this command opened: the id holds the same terminal.
func (e env) closePane(ctx context.Context, run string) {
	pane, terminal := e.registry().Pane(run)
	if pane == "" {
		return
	}

	panes, ok := agents.Agents(e.t.Dir).(agentctl.CommandPanes)
	if !ok {
		return
	}

	if now, err := panes.PaneTerminal(ctx, pane); err == nil && now != "" && now == terminal {
		_ = panes.ClosePane(ctx, pane)
	}
}

func quote(s string) string { return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'" }

func runExec(ctx context.Context, cmd *cli.Command) error {
	if cmd.Args().Len() != 1 {
		return ui.Refuse(ui.ExitUsage, "pass the spec file a start wrote", "service exec: pass one <spec.json>")
	}

	path := cmd.Args().First()

	spec, err := services.ReadSpec(path)
	if err != nil {
		return err
	}

	reg := services.Registry{Dir: registryOf(path)}

	code, err := services.Exec(ctx, path, services.ExecOpts{
		Notify: func(spec services.Spec, st services.State) { record(ctx, spec, st) },
		Peers:  func() map[string]int { return peers(reg, spec) },
	})
	if err != nil {
		return err
	}

	if code != 0 {
		return cli.Exit("", code)
	}

	return nil
}

// registryOf is the registry a spec's path is in: runs/<id>/spec.json.
func registryOf(spec string) string { return filepath.Dir(filepath.Dir(filepath.Dir(spec))) }

// peers are the ports of the services up beside spec's: its task's and the
// shared ones.
func peers(reg services.Registry, spec services.Spec) map[string]int {
	runs, _ := reg.List()
	out := map[string]int{}

	for _, r := range runs {
		if r.Up() && r.Port > 0 && (r.Task == "" || r.Task == spec.Task) {
			out[r.Service] = r.Port
		}
	}

	return out
}

// record writes one state of a run to the ledger, which is how a page
// that follows the project hears of it.
func record(ctx context.Context, spec services.Spec, st services.State) {
	e, err := ledger.NewEvent(ledger.ServiceChanged, &f10v1.ServiceChanged{
		Service: spec.Service, Task: spec.Task, State: st.State,
		Port: int32(spec.Port), By: spec.By, Code: int32(st.Code), Run: spec.ID, //nolint:gosec // a port, an exit code
	})
	if err != nil {
		return
	}

	e.Project, e.ProjectLocal, e.Checkout = spec.Project, spec.ProjectLocal, spec.Main
	e.Task, e.Source = spec.Task, ledger.Observed

	ledger.Record(ctx, e)
}

var stateWords = map[f10v1.ServiceState]string{
	f10v1.ServiceState_SERVICE_STATE_NOT_STARTED: "not started",
	f10v1.ServiceState_SERVICE_STATE_STARTING:    "starting",
	f10v1.ServiceState_SERVICE_STATE_READY:       "ready",
	f10v1.ServiceState_SERVICE_STATE_EXITED:      "exited",
	f10v1.ServiceState_SERVICE_STATE_STOPPED:     "stopped",
	f10v1.ServiceState_SERVICE_STATE_GONE:        "gone",
}

// StateWord is a run's state in words, an exit with its code.
func StateWord(r *f10v1.ServiceRun) string {
	word := stateWords[r.GetState()]
	if r.GetState() == f10v1.ServiceState_SERVICE_STATE_EXITED {
		word += fmt.Sprintf(" (%d)", r.GetExitCode())
	}

	return word
}

// printRuns prints one line per run: the service, its task, its state and
// its address.
func printRuns(w io.Writer, runs []*f10v1.ServiceRun) {
	printRunsWith(w, runs, func(*f10v1.ServiceRun) string { return "" })
}

// printRunsWith is printRuns with a last word per run, "" for none.
func printRunsWith(w io.Writer, runs []*f10v1.ServiceRun, word func(*f10v1.ServiceRun) string) {
	tw := tabwriter.NewWriter(w, 0, 0, 2, ' ', 0)

	for _, r := range runs {
		fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\n", r.GetService(), cmp.Or(r.GetTask().GetId(), "shared"), StateWord(r),
			strings.TrimSpace(r.GetUrl()+"  "+r.GetNote()), word(r))
	}

	_ = tw.Flush()
}

// starter is who asked for a start, as a person reads it. The records keep
// the word dashboard for a start from f10 web.
func starter(by string) string {
	if by == "dashboard" {
		return edition.CLI() + " web"
	}

	return by
}

// Render prints the project's services: each task's, the shared ones, and
// the servers started outside.
func Render(w io.Writer, m *f10v1.ListServicesResponse) {
	if len(m.GetDeclared()) == 0 && len(m.GetRuns()) == 0 && len(m.GetShared()) == 0 {
		fmt.Fprintln(w, "the project declares no service: add `services:` to its project.md")

		return
	}

	tw := tabwriter.NewWriter(w, 0, 0, 2, ' ', 0)

	row := func(r *f10v1.ServiceRun) {
		by := ""
		if r.GetStartedBy() != "" && r.GetRun() != "" {
			by = "by " + starter(r.GetStartedBy())
		}

		fmt.Fprintf(
			tw,
			"  %s\t%s\t%s\t%s\n",
			r.GetService(),
			StateWord(r),
			r.GetUrl(),
			strings.TrimSpace(by+"  "+r.GetNote()),
		)
	}

	task := ""

	for _, r := range m.GetRuns() {
		if id := r.GetTask().GetId(); id != task {
			task = id
			fmt.Fprintf(tw, "%s\n", strings.TrimSpace(id+"  "+r.GetTask().GetTitle()))
		}

		row(r)
	}

	if len(m.GetShared()) > 0 {
		fmt.Fprintln(tw, "shared")

		for _, r := range m.GetShared() {
			row(r)
		}
	}

	if len(m.GetOutside()) > 0 {
		fmt.Fprintf(tw, "started outside %s (no log)\n", edition.CLI())

		for _, o := range m.GetOutside() {
			fmt.Fprintf(tw, "  %s\tpid %d\t%s\t%s\n", o.GetCommand(), o.GetPid(), o.GetUrl(),
				strings.TrimSpace(cmp.Or(o.GetTask().GetId(), "main checkout")+"  "+o.GetDir()))
		}
	}

	_ = tw.Flush()

	for _, n := range m.GetNotes() {
		fmt.Fprintln(w, "note: "+n)
	}
}
