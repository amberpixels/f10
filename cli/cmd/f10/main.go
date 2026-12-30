// Command f10 is the surface for a person and for the commands an agent runs
// between pipeline runs. Lookaround verbs change nothing and act for the reader only by
// handing a url to a browser or a file to an editor; init, start, stop,
// forward, standup mark and finish act. A verb means one thing under every noun
// (`read` writes content, `open` follows an address) and the matrix stays
// sparse rather than redefining one to fill a hole. `f10 --help` shows the
// human verbs; the verbs the steps call are Hidden under plumbingCategory.
package main

import (
	"cmp"
	"context"
	"fmt"
	"net/http"
	"os"
	"slices"
	"strings"

	"github.com/urfave/cli/v3"

	"github.com/amberpixels/f10/cli/internal/api"
	"github.com/amberpixels/f10/cli/internal/apiclient"
	"github.com/amberpixels/f10/cli/internal/buildinfo"
	"github.com/amberpixels/f10/cli/internal/command"
	atlascmd "github.com/amberpixels/f10/cli/internal/command/atlas"
	auditcmd "github.com/amberpixels/f10/cli/internal/command/audit"
	boardcmd "github.com/amberpixels/f10/cli/internal/command/board"
	bundlecmd "github.com/amberpixels/f10/cli/internal/command/bundle"
	configcmd "github.com/amberpixels/f10/cli/internal/command/config"
	daemoncmd "github.com/amberpixels/f10/cli/internal/command/daemon"
	drivecmd "github.com/amberpixels/f10/cli/internal/command/drive"
	explaincmd "github.com/amberpixels/f10/cli/internal/command/explain"
	finishcmd "github.com/amberpixels/f10/cli/internal/command/finish"
	historycmd "github.com/amberpixels/f10/cli/internal/command/history"
	hookcmd "github.com/amberpixels/f10/cli/internal/command/hook"
	inboxcmd "github.com/amberpixels/f10/cli/internal/command/inbox"
	labcmd "github.com/amberpixels/f10/cli/internal/command/lab"
	ledgercmd "github.com/amberpixels/f10/cli/internal/command/ledger"
	lorecmd "github.com/amberpixels/f10/cli/internal/command/lore"
	mcpcmd "github.com/amberpixels/f10/cli/internal/command/mcp"
	nowcmd "github.com/amberpixels/f10/cli/internal/command/now"
	panecmd "github.com/amberpixels/f10/cli/internal/command/pane"
	prcmd "github.com/amberpixels/f10/cli/internal/command/pr"
	preamblecmd "github.com/amberpixels/f10/cli/internal/command/preamble"
	refscmd "github.com/amberpixels/f10/cli/internal/command/refs"
	remotecmd "github.com/amberpixels/f10/cli/internal/command/remote"
	reviewcmd "github.com/amberpixels/f10/cli/internal/command/review"
	servicecmd "github.com/amberpixels/f10/cli/internal/command/service"
	skillcmd "github.com/amberpixels/f10/cli/internal/command/skill"
	standupcmd "github.com/amberpixels/f10/cli/internal/command/standup"
	startcmd "github.com/amberpixels/f10/cli/internal/command/start"
	statecmd "github.com/amberpixels/f10/cli/internal/command/state"
	statscmd "github.com/amberpixels/f10/cli/internal/command/stats"
	statuscmd "github.com/amberpixels/f10/cli/internal/command/status"
	taskcmd "github.com/amberpixels/f10/cli/internal/command/task"
	tracecmd "github.com/amberpixels/f10/cli/internal/command/trace"
	webcmd "github.com/amberpixels/f10/cli/internal/command/web"
	workbookcmd "github.com/amberpixels/f10/cli/internal/command/workbook"
	"github.com/amberpixels/f10/cli/internal/edition"
	"github.com/amberpixels/f10/cli/internal/shell"
	"github.com/amberpixels/f10/cli/internal/state"
	"github.com/amberpixels/f10/cli/internal/ui"
)

// the control-plane commands serve the API in process where no daemon runs,
// and in tests
func init() {
	apiclient.Local = func() http.Handler { return api.Handler(apiclient.InProcess{}) }
}

func main() {
	// first: in Detach's middle process nothing else may run
	shell.RunDetached()

	// before the tree is built, since its help and usage text name the CLI
	e, err := edition.Load(
		cmp.Or(editionArg(os.Args[1:]), os.Getenv(edition.Env)),
		os.Getenv(edition.RootEnv),
		os.Getenv(edition.CutSkillsEnv),
	)
	if err != nil {
		fmt.Fprintln(os.Stderr, "f10:", err)
		os.Exit(2)
	}

	edition.SetProcess(e)

	recordPluginRoot(e)

	if err := newApp().Run(context.Background(), os.Args); err != nil {
		fmt.Fprintln(os.Stderr, e.CLI()+":", err)
		os.Exit(1)
	}
}

// recordPluginRoot records the root the shim started this process from, for
// the processes no shim starts, which read the baked layer through it. The
// record sits in the edition's state dir, so a run that moves its state with
// F10_STATE_DIR never writes the user's own.
func recordPluginRoot(e edition.Edition) {
	edition.RecordRoot(state.DirOf(e), e, os.Getenv(edition.RootEnv))
}

// globalValueFlags are the root's flags that take a value, by every name.
// editionArg skips their values, so a test holds the list to the root's flags.
var globalValueFlags = []string{"C", "project", "edition"}

// editionArg is the global --edition's value, wherever it stands among the
// flags before the command. main reads it before the tree exists, so it is
// the one reader: the tree's own flag only lets the argument parse. A process
// no shim starts passes it: the daemon, MCP, the remote service.
func editionArg(args []string) string {
	for i := 0; i < len(args); i++ {
		if args[i] == "--" || !strings.HasPrefix(args[i], "-") {
			return "" // a command: global flags come before it
		}

		name, value, inline := strings.Cut(strings.TrimLeft(args[i], "-"), "=")

		switch {
		case name == "edition" && inline:
			return value
		case name == "edition" && i+1 < len(args):
			return args[i+1]
		case !inline && slices.Contains(globalValueFlags, name):
			i++ // its value is no command
		}
	}

	return ""
}

// newApp is the tree as the process edition runs it, its cut commands
// refused. It is a function so a test runs the real tree, not a copy of its
// wiring.
func newApp() *cli.Command {
	root := buildApp()
	cutCommands(root, edition.Process(), edition.Process().CutCommands())
	setRootTemplate(root)
	refuseUsage(root)

	return root
}

// refuseUsage turns a flag or argument urfave cannot parse into a refusal
// that names its fix. It sets the handler on every command, because urfave
// runs only the failing command's handler, never its parent's.
func refuseUsage(c *cli.Command) {
	if c.OnUsageError == nil {
		c.OnUsageError = func(_ context.Context, cmd *cli.Command, err error, _ bool) error {
			return ui.Refuse(ui.ExitUsage, "run `"+cmd.FullName()+" --help` for its flags and arguments", "%v", err)
		}
	}

	for _, sub := range c.Commands {
		refuseUsage(sub)
	}
}

// buildApp is the whole tree, nothing cut, each top-level command in its group.
func buildApp() *cli.Command {
	root := &cli.Command{
		Name:    edition.Process().CLI(),
		Usage:   "look around a project's " + edition.CLI() + " configuration, tasks, plans and your activity, start tasks, reach their agents and finish them",
		Version: buildinfo.Version(),
		// -C takes a path whole, commas included
		DisableSliceFlagSeparator: true,
		// `f10 completion <shell>` prints the script; --flow completes the declared flows
		EnableShellCompletion: true,
		Flags: []cli.Flag{
			&cli.StringSliceFlag{
				Name:    "C",
				Aliases: []string{"project"},
				Usage: "answer for another checkout: a `PATH` always, or a project name once F10_ROOTS is set; " +
					"standup and board take it more than once",
			},
			&cli.StringFlag{
				Name:  "edition",
				Usage: "the `NAME` of the edition to run as, for a process no shim starts; else " + edition.Env + ", else f10",
				// main reads it before the tree is built. It is declared so it parses
				Sources: cli.EnvVars(edition.Env),
			},
		},
		Commands: []*cli.Command{
			configcmd.InitCommand(),
			configcmd.Command(),
			configcmd.AgentsCommand(),
			configcmd.FlowCommand(),
			configcmd.ProjectCommand(),
			configcmd.DoctorCommand(),
			taskcmd.Command(),
			taskcmd.PlanCommand(),
			taskcmd.SpikeCommand(),
			taskcmd.DemoCommand(),
			panecmd.Command(),
			servicecmd.Command(),
			skillcmd.Command(),
			prcmd.Command(),
			refscmd.Command(),
			reviewcmd.Command(),
			tracecmd.Command(),
			tracecmd.CommitCommand(),
			statuscmd.Command(),
			standupcmd.Command(),
			boardcmd.Command(),
			webcmd.Command(),
			nowcmd.Command(),
			bundlecmd.Command(),
			atlascmd.Command(),
			drivecmd.StartCommand(),
			drivecmd.ResumeCommand(),
			startcmd.StopCommand(),
			startcmd.ForwardCommand(),
			daemoncmd.Command(),
			remotecmd.Command(),
			mcpcmd.Command(),
			inboxcmd.Command(),
			drivecmd.WatchCommand(),
			finishcmd.Command(),
			finishcmd.JanitorCommand(),
			hookcmd.Command(),
			statecmd.Command(),
			ledgercmd.Command(),
			statscmd.Command(),
			historycmd.Command(),
			labcmd.Command(),
			explaincmd.Command(),
			auditcmd.Command(),
			lorecmd.Command(),
			workbookcmd.Command(),
			editionCommand(),
			preamblecmd.Command(),
			helpCommand(),
		},
	}

	command.Mark(root)
	applyGroups(root)

	return root
}

// stampedVersion is set with `-ldflags "-X main.stampedVersion=X.Y.Z"` by the
// plugin's bin/f10 shim and the release workflow; empty in any other build.
var stampedVersion string

// the link-time stamp lands here, and every reader of the version asks buildinfo
func init() { buildinfo.Stamp = stampedVersion }
