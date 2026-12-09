// Package board is the f10 board command: what changed in a window, or with
// --state where every task stands, as text, JSON or an HTML page.
package board

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"connectrpc.com/connect"
	"github.com/charmbracelet/lipgloss"
	"github.com/urfave/cli/v3"

	f10v1 "github.com/amberpixels/f10/cli/gen/f10/v1"
	"github.com/amberpixels/f10/cli/internal/apiclient"
	"github.com/amberpixels/f10/cli/internal/board"
	"github.com/amberpixels/f10/cli/internal/calendar"
	"github.com/amberpixels/f10/cli/internal/hostops"
	"github.com/amberpixels/f10/cli/internal/lookaround"
	"github.com/amberpixels/f10/cli/internal/target"
	"github.com/amberpixels/f10/cli/internal/ui"
)

// Command is the board noun, which reads the host, the tracker and this machine, each a
// source that can fail alone, and derives nothing: lookaround decides every
// group and stage, and the terminal, --json and --html draw the same rows.
func Command() *cli.Command {
	return &cli.Command{
		Name: "board",
		Usage: "what changed today (else the last working day): started, updated, reviewed, finished, new tasks; " +
			"--state for where every task stands (this project, or several with -C, --group, --all)",
		ArgsUsage: "[today | yesterday | last-workday | this-week | last-week | DATE]",
		Flags: []cli.Flag{
			&cli.StringFlag{
				Name: "since",
				Usage: "the `WINDOW`, as the argument names one, or an RFC 3339 time (until now); " +
					"with --state, where done rows start (default 7 days)",
			},
			&cli.BoolFlag{
				Name:  "state",
				Usage: "where every task stands instead of what changed: in progress with its stage, next, done",
			},
			&cli.BoolFlag{
				Name:  "remote",
				Usage: "read the host and the tracker only, as a viewer without the checkout would",
			},
			&cli.StringSliceFlag{
				Name:  "group",
				Usage: "read the projects of `NAME`, a group in ~/.f10/board.md, instead of this one; repeatable",
			},
			&cli.BoolFlag{
				Name:  "all",
				Usage: "read every checkout under F10_ROOTS, and the repos ~/.f10/board.md watches",
			},
			&cli.BoolFlag{Name: "detail", Usage: "with --all or --group, every project's rows instead of a line each"},
			&cli.StringFlag{Name: "by", Usage: "group rows by `person` across projects"},
			ui.JSONFlag("emit the Board JSON (the schema is docs/board.schema.json); an array over several projects"),
			&cli.BoolFlag{
				Name:  "html",
				Usage: "emit one static HTML page: the Board JSON embedded, drawn by an inlined renderer; opens from disk",
			},
			&cli.StringFlag{
				Name:  "out",
				Usage: "write --json or --html to this `PATH` instead of stdout",
			},
		},
		Action: runBoard,
	}
}

const BoardPage = board.Page

// BoardStateWindow is board.StateWindow.
const BoardStateWindow = board.StateWindow

// ResolveBoardSpan is board.ResolveSpan.
func ResolveBoardSpan(
	arg string, state bool, now time.Time, workdays func() (calendar.Workdays, error),
) (board.Span, error) {
	return board.ResolveSpan(arg, state, now, workdays)
}

// BoardTasks is board.Tasks.
func BoardTasks(rows []hostops.Row, prefix string) []lookaround.Task {
	return board.Tasks(rows, prefix)
}

// The board's output formats; the empty one is the terminal.
const (
	boardJSON = "json"
	boardHTML = "html"
)

func runBoard(ctx context.Context, cmd *cli.Command) error {
	format, err := boardFormat(cmd)
	if err != nil {
		return err
	}

	now := time.Now()
	stateView := cmd.Bool("state")

	arg := cmd.Args().First()

	switch {
	case cmd.Args().Len() > 1:
		return ui.Refuse(ui.ExitUsage, "pass one window, such as today, this-week or a date",
			"board takes one window, got %q", strings.Join(cmd.Args().Slice(), " "))
	case cmd.IsSet("since") && arg != "":
		return errors.New("name the window once: as the argument or with --since")
	case cmd.IsSet("since"):
		arg = cmd.String("since")
	}

	by := strings.TrimSpace(cmd.String("by"))
	if by != "" && by != "person" {
		return fmt.Errorf("--by %q: rows group by person only", by)
	}

	boards, err := readBoards(ctx, cmd, arg, stateView)
	if err != nil {
		return err
	}

	// several projects (--all, --group, more than one -C) are a JSON array
	// and a line each unless --detail; the page draws one project
	several := cmd.Bool("all") || len(cmd.StringSlice("group")) > 0 || len(target.CheckoutFlags(cmd)) > 1
	summary := (cmd.Bool("all") || len(cmd.StringSlice("group")) > 0) && !cmd.Bool("detail")

	switch {
	case format == boardHTML && several:
		return errors.New("--html draws one project: name one with -C, or none")
	case format != "" && several:
		var buf bytes.Buffer
		if err := ui.JSON(&buf, boards); err != nil {
			return err
		}

		return EmitBoard(cmd.Writer, cmd.String("out"), buf.Bytes())
	case format != "":
		data, err := boardBytes(boards[0], format)
		if err != nil {
			return err
		}

		return EmitBoard(cmd.Writer, cmd.String("out"), data)
	case by == "person":
		RenderByPerson(cmd.Writer, boards, ui.Width(cmd.Writer))
	case summary:
		RenderSummary(cmd.Writer, boards, now, ui.Width(cmd.Writer))
	case !several:
		RenderBoard(cmd.Writer, boards[0], ui.Width(cmd.Writer))
	default:
		faint := lipgloss.NewStyle().Faint(true).Bold(true)

		for i, b := range boards {
			if i > 0 {
				fmt.Fprintln(cmd.Writer)
			}

			fmt.Fprintln(cmd.Writer, faint.Render("## "+b.Project.Name))
			RenderBoard(cmd.Writer, b, ui.Width(cmd.Writer))
		}
	}

	return nil
}

// readBoards is every board the daemon reads for the scope cmd names: the
// checkouts -C names, the groups and --all, else the checkout this runs in.
func readBoards(ctx context.Context, cmd *cli.Command, window string, stateView bool) ([]lookaround.Board, error) {
	var dirs []string

	for _, sel := range target.CheckoutFlags(cmd) {
		dir, err := target.CheckoutDir(sel)
		if err != nil {
			return nil, err
		}

		dirs = append(dirs, dir)
	}

	c, err := apiclient.Dial(ctx)
	if err != nil {
		return nil, err
	}

	caller, err := c.BareCaller(cmd)
	if err != nil {
		return nil, err
	}

	view := f10v1.BoardView_BOARD_VIEW_CHANGES
	if stateView {
		view = f10v1.BoardView_BOARD_VIEW_STATE
	}

	res, err := c.Board.GetBoard(ctx, connect.NewRequest(&f10v1.GetBoardRequest{
		View:      view,
		Window:    window,
		Remote:    cmd.Bool("remote"),
		Checkouts: dirs,
		Groups:    cmd.StringSlice("group"),
		All:       cmd.Bool("all"),
		Caller:    caller,
	}))
	if err != nil {
		return nil, apiclient.Err(err, cmd.Writer, cmd.ErrWriter)
	}

	apiclient.Print(cmd.Writer, cmd.ErrWriter, res.Msg.GetPrinted())

	var boards []lookaround.Board
	if err := apiclient.View(res.Msg.GetView(), &boards); err != nil {
		return nil, err
	}

	return boards, nil
}

// boardFormat settles the format before anything is collected; --out has no
// meaning for the terminal, whose width is the terminal's.
func boardFormat(cmd *cli.Command) (string, error) {
	switch {
	case cmd.Bool("json") && cmd.Bool("html"):
		return "", errors.New("--json and --html are exclusive: pick one")
	case cmd.Bool("json"):
		return boardJSON, nil
	case cmd.Bool("html"):
		return boardHTML, nil
	case cmd.String("out") != "":
		return "", errors.New("--out writes --json or --html: add one")
	default:
		return "", nil
	}
}

func boardBytes(b lookaround.Board, format string) ([]byte, error) {
	var buf bytes.Buffer

	var err error
	if format == boardHTML {
		err = RenderBoardHTML(&buf, b)
	} else {
		err = ui.JSON(&buf, b)
	}

	if err != nil {
		return nil, err
	}

	return buf.Bytes(), nil
}

func EmitBoard(w io.Writer, path string, data []byte) error {
	if path == "" {
		_, err := w.Write(data)

		return err
	}

	if err := os.WriteFile(path, data, 0o644); err != nil { //nolint:gosec // a report meant to be attached or hosted
		return fmt.Errorf("writing the board: %w", err)
	}

	return nil
}
