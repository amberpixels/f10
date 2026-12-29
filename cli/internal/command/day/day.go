// Package day is the f10 day command. It prints a project's Day, which is
// its plan for one date. It also hands a proposal to the daemon and puts a
// task off to the next working day.
package day

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"connectrpc.com/connect"
	"github.com/urfave/cli/v3"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/types/known/timestamppb"

	f10v1 "github.com/amberpixels/f10/cli/gen/f10/v1"
	"github.com/amberpixels/f10/cli/internal/apiclient"
	"github.com/amberpixels/f10/cli/internal/calendar"
	dayfold "github.com/amberpixels/f10/cli/internal/day"
	"github.com/amberpixels/f10/cli/internal/edition"
	"github.com/amberpixels/f10/cli/internal/lookaround"
	"github.com/amberpixels/f10/cli/internal/scope"
	"github.com/amberpixels/f10/cli/internal/storage"
	"github.com/amberpixels/f10/cli/internal/target"
)

func Command() *cli.Command {
	return &cli.Command{
		Name:  "day",
		Usage: "the Day: the project's plan for a date, its tasks in order with what was left out and put off",
		Description: "The Day is kept as the ledger's record of every change to it, so a past date reads as it " +
			"stood. A request that merged on the host finishes its task with no command here.",
		ArgsUsage: " ",
		Flags: []cli.Flag{
			&cli.StringFlag{Name: "date", Usage: "the `DATE` to read, as YYYY-MM-DD (default: today)"},
			&cli.BoolFlag{Name: "json", Usage: "print the Day as JSON"},
		},
		Action: show,
		Commands: []*cli.Command{
			{
				Name:  "inputs",
				Usage: "what a proposal is made from: your rows of the board with their requests and handoffs, and the standing Day",
				Flags: []cli.Flag{
					&cli.BoolFlag{Name: "json", Usage: "print JSON, the only form"},
				},
				Action: inputs,
			},
			{
				Name:      "propose",
				Usage:     "save a proposed Day, read as JSON from a file or from - (stdin); what a person changed stays",
				ArgsUsage: "<file | ->",
				Action:    proposeCmd,
			},
			{
				Name:      "move",
				Usage:     "put a task off to the next working day, with an optional reason and time window",
				ArgsUsage: "<task>",
				Flags: []cli.Flag{
					&cli.StringFlag{Name: "date", Usage: "the `DATE` the task leaves (default: today)"},
					&cli.StringFlag{Name: "reason", Usage: "why, in a line"},
					&cli.StringFlag{Name: "before", Usage: "the `TIME` it must land by on that day, as HH:MM"},
					&cli.StringFlag{
						Name:  "window",
						Usage: "the `FROM-TO` it should land in on that day, as HH:MM-HH:MM",
					},
					&cli.StringFlag{Name: "zone", Usage: "the IANA `ZONE` the times are in (default: this machine's)"},
				},
				Action: moveCmd,
			},
			{
				Name:      "add",
				Usage:     "put a task in today's Day as the person's own choice, which no proposal takes out",
				ArgsUsage: "<task>",
				Action:    addCmd,
			},
			pickCommand(),
		},
	}
}

var jsonOut = protojson.MarshalOptions{UseProtoNames: true, EmitDefaultValues: true, Multiline: true, Indent: "  "}

// dial is the daemon's clients and where cmd runs.
func dial(ctx context.Context, cmd *cli.Command) (*apiclient.Clients, *f10v1.CallerContext, error) {
	c, err := apiclient.Dial(ctx)
	if err != nil {
		return nil, nil, err
	}

	caller, err := c.Caller(cmd)
	if err != nil {
		return nil, nil, err
	}

	return c, caller, nil
}

func show(ctx context.Context, cmd *cli.Command) error {
	if cmd.Args().Len() > 0 {
		return fmt.Errorf(
			"day takes no argument: %q is not a subcommand (inputs, propose, move, add, pick)",
			cmd.Args().First(),
		)
	}

	c, caller, err := dial(ctx, cmd)
	if err != nil {
		return err
	}

	res, err := c.Day.GetDay(ctx, connect.NewRequest(&f10v1.GetDayRequest{
		Date: cmd.String("date"), Check: true, Caller: caller,
	}))
	if err != nil {
		return apiclient.Err(err, cmd.Writer, cmd.ErrWriter)
	}

	if cmd.Bool("json") {
		return printJSON(cmd.Writer, res.Msg.GetDay())
	}

	Render(cmd.Writer, res.Msg.GetDay())

	return nil
}

func printJSON(w io.Writer, d *f10v1.Day) error {
	out, err := jsonOut.Marshal(d)
	if err != nil {
		return err
	}

	_, err = fmt.Fprintln(w, string(out))

	return err
}

// An InputRow is one task of the state board, as a proposal reads it.
type InputRow struct {
	Task      string   `json:"task"`
	Title     string   `json:"title,omitempty"`
	Stage     string   `json:"stage"`
	Mine      bool     `json:"mine"`
	Who       string   `json:"who,omitempty"`
	Next      string   `json:"next,omitempty"`
	BlockedBy []string `json:"blocked_by,omitempty"`
	After     string   `json:"after,omitempty"`
	PR        *InputPR `json:"pr,omitempty"`
	// Handoff is the path of the task's handoff file, where one exists
	Handoff string `json:"handoff,omitempty"`
	// Step, Mover and Move are the task's bar: how far it is, whose move it
	// waits on (person, agent or blocked) and what the move is. Part is its
	// current part's number where earlier requests of it merged
	Step  string `json:"step,omitempty"`
	Mover string `json:"mover,omitempty"`
	Move  string `json:"move,omitempty"`
	Part  int32  `json:"part,omitempty"`
	// Holds are the facts that keep the task from merging, in the words a
	// proposal's note_while takes
	Holds []string `json:"holds,omitempty"`
	// TakenOver marks a teammate's task started on this machine
	TakenOver bool `json:"taken_over,omitempty"`
}

// An InputPR is a row's request.
type InputPR struct {
	Number    int32  `json:"number"`
	Title     string `json:"title,omitempty"`
	URL       string `json:"url,omitempty"`
	State     string `json:"state,omitempty"`
	Draft     bool   `json:"draft,omitempty"`
	Base      string `json:"base,omitempty"`
	Mergeable string `json:"mergeable,omitempty"`
	Checks    string `json:"checks,omitempty"`
	// Text says the description is behind the head, empty when it is not
	Text             string `json:"text,omitempty"`
	Approvals        int32  `json:"approvals,omitempty"`
	ChangesRequested int32  `json:"changes_requested,omitempty"`
	OpenFindings     int32  `json:"open_findings,omitempty"`
}

// Rows is the board's task rows as a proposal reads them, each with its
// handoff's path where root holds one. Only the reader's own rows and the
// teammates' ones started on this machine are in it. A board that marks no
// row as the reader's does not know them, and gives every row.
func Rows(b *f10v1.Board, root storage.Root) []InputRow {
	out := []InputRow{}

	known := slices.ContainsFunc(b.GetRows(), func(r *f10v1.Row) bool { return r.GetMine() })

	for _, r := range b.GetRows() {
		ref := r.GetTask().GetRef()
		// a finished row is named for the home, and is no task to place
		if ref.GetId() == "" || r.GetStage() == lookaround.StageDone {
			continue
		}

		taken := known && !r.GetMine() && r.GetWhere().GetWorktree() != ""
		if known && !r.GetMine() && !taken {
			continue
		}

		row := InputRow{
			Task: ref.GetId(), Title: ref.GetTitle(), Stage: r.GetStage(), Mine: r.GetMine(),
			Who:  r.GetWho().GetPerson(),
			Next: firstOf(r.GetNext().GetText(), r.GetNext().GetCommand()), BlockedBy: r.GetBlockedBy(),
			After: r.GetTask().GetAfter(),
			Step:  r.GetProgress().GetStep(), Mover: r.GetProgress().GetMover(),
			Move: r.GetProgress().GetMove(), Part: r.GetProgress().GetPart(),
			Holds: r.GetProgress().GetHolds(), TakenOver: taken,
		}

		if pr := r.GetWhere().GetPr(); pr != nil {
			row.PR = &InputPR{
				Number: pr.GetNumber(), Title: pr.GetTitle(), URL: pr.GetUrl(), State: pr.GetState(),
				Draft: pr.GetDraft(), Base: pr.GetBase(), Mergeable: pr.GetMergeable(), Checks: pr.GetChecks(),
				Text: pr.GetText(), Approvals: r.GetReview().GetApprovals(),
				ChangesRequested: r.GetReview().GetChangesRequested(), OpenFindings: r.GetReview().GetOpen(),
			}
		}

		if path := filepath.Join(root.Handoffs(), ref.GetId()+".md"); root != "" && exists(path) {
			row.Handoff = path
		}

		out = append(out, row)
	}

	return out
}

func firstOf(a, b string) string {
	if a != "" {
		return a
	}

	return b
}

func exists(path string) bool {
	st, err := os.Stat(path)

	return err == nil && st.Mode().IsRegular()
}

func inputs(ctx context.Context, cmd *cli.Command) error {
	t, err := target.For(ctx, cmd)
	if err != nil {
		return err
	}

	c, caller, err := dial(ctx, cmd)
	if err != nil {
		return err
	}

	// the board is read fresh, which also saves it for the Day to read titles from
	board, err := c.Board.GetBoard(ctx, connect.NewRequest(&f10v1.GetBoardRequest{
		View: f10v1.BoardView_BOARD_VIEW_STATE, Caller: caller,
	}))
	if err != nil {
		return apiclient.Err(err, cmd.Writer, cmd.ErrWriter)
	}

	apiclient.Print(io.Discard, cmd.ErrWriter, board.Msg.GetPrinted())

	res, err := c.Day.GetDay(ctx, connect.NewRequest(&f10v1.GetDayRequest{Check: true, Caller: caller}))
	if err != nil {
		return apiclient.Err(err, cmd.Writer, cmd.ErrWriter)
	}

	standing, err := jsonOut.Marshal(res.Msg.GetDay())
	if err != nil {
		return err
	}

	out, err := json.MarshalIndent(struct {
		Date string `json:"date"`
		Zone string `json:"zone"`
		// Day is the standing Day: carried tasks are in it, and yours on a
		// task names what the person set
		Day  json.RawMessage `json:"day"`
		Rows []InputRow      `json:"rows"`
	}{
		Date: res.Msg.GetDay().GetDate(), Zone: res.Msg.GetDay().GetZone(), Day: standing,
		Rows: Rows(board.Msg.GetBoard(), t.Layout.StorageRoot),
	}, "", "  ")
	if err != nil {
		return err
	}

	_, err = fmt.Fprintln(cmd.Writer, string(out))

	return err
}

// ReadProposal reads a proposal as JSON. A key it does not know is refused,
// so a misspelt one is never dropped in silence.
func ReadProposal(data []byte) (*f10v1.DayProposed, error) {
	p := &f10v1.DayProposed{}
	if err := protojson.Unmarshal(data, p); err != nil {
		return nil, fmt.Errorf("the proposal does not read as a Day: %w", err)
	}

	if len(p.GetTasks()) == 0 && len(p.GetLeftOut()) == 0 {
		return nil, errors.New("the proposal names no task: it needs tasks, left_out or both")
	}

	return p, nil
}

func proposeCmd(ctx context.Context, cmd *cli.Command) error {
	if cmd.Args().Len() != 1 {
		return fmt.Errorf("day propose takes one argument: a file, or - for stdin\n"+
			"usage: %s day propose <file | ->", edition.CLI())
	}

	var (
		data []byte
		err  error
	)

	if name := cmd.Args().First(); name == "-" {
		data, err = io.ReadAll(cmd.Reader)
	} else {
		data, err = os.ReadFile(name)
	}

	if err != nil {
		return err
	}

	p, err := ReadProposal(data)
	if err != nil {
		return err
	}

	c, caller, err := dial(ctx, cmd)
	if err != nil {
		return err
	}

	res, err := c.Day.ProposeDay(ctx, connect.NewRequest(&f10v1.ProposeDayRequest{Proposal: p, Caller: caller}))
	if err != nil {
		return apiclient.Err(err, cmd.Writer, cmd.ErrWriter)
	}

	Render(cmd.Writer, res.Msg.GetDay())

	return nil
}

func addCmd(ctx context.Context, cmd *cli.Command) error {
	if cmd.Args().Len() != 1 {
		return fmt.Errorf("day add takes one task\nusage: %s day add <task>", edition.CLI())
	}

	c, caller, err := dial(ctx, cmd)
	if err != nil {
		return err
	}

	task := cmd.Args().First()

	res, err := c.Day.EditDay(ctx, connect.NewRequest(&f10v1.EditDayRequest{
		Edit:   &f10v1.DayEdited{Task: task, Change: &f10v1.DayEdited_Added{Added: &f10v1.DayItem{Task: task}}},
		Caller: caller,
	}))
	if err != nil {
		return apiclient.Err(err, cmd.Writer, cmd.ErrWriter)
	}

	Render(cmd.Writer, res.Msg.GetDay())

	return nil
}

// Window reads --before or --window as times on day, in zone, the machine's
// when zone is empty. Neither flag set is no window.
func Window(before, window, zone string, day time.Time) (*f10v1.DayWindow, error) {
	if before == "" && window == "" {
		if zone != "" {
			return nil, errors.New("--zone names the zone of --before or --window: add one")
		}

		return nil, nil //nolint:nilnil // no window asked for
	}

	if before != "" && window != "" {
		return nil, errors.New("--before and --window are exclusive: pick one")
	}

	name := zone
	if name == "" {
		name = dayfold.LocalZone()
	}

	loc, err := time.LoadLocation(name)
	if err != nil || name == "Local" {
		return nil, fmt.Errorf("--zone %q is not a zone like Europe/Berlin", zone)
	}

	at := func(clock string) (*timestamppb.Timestamp, error) {
		t, err := time.Parse("15:04", strings.TrimSpace(clock))
		if err != nil {
			return nil, fmt.Errorf("%q is not a time like 07:00", clock)
		}

		y, m, d := day.Date()

		return timestamppb.New(time.Date(y, m, d, t.Hour(), t.Minute(), 0, 0, loc)), nil
	}

	w := &f10v1.DayWindow{Zone: name}

	if before != "" {
		if w.End, err = at(before); err != nil {
			return nil, fmt.Errorf("--before: %w", err)
		}

		return w, nil
	}

	from, to, ok := strings.Cut(window, "-")
	if !ok {
		return nil, fmt.Errorf("--window %q is not two times like 06:00-07:00", window)
	}

	if w.Start, err = at(from); err != nil {
		return nil, fmt.Errorf("--window: %w", err)
	}

	if w.End, err = at(to); err != nil {
		return nil, fmt.Errorf("--window: %w", err)
	}

	if !w.GetEnd().AsTime().After(w.GetStart().AsTime()) {
		return nil, fmt.Errorf("--window %q ends before it starts", window)
	}

	return w, nil
}

func moveCmd(ctx context.Context, cmd *cli.Command) error {
	if cmd.Args().Len() != 1 {
		return fmt.Errorf("day move takes one task\nusage: %s day move <task> [--reason <text>] "+
			"[--before <time> | --window <from>-<to>] [--zone <name>]", edition.CLI())
	}

	from := time.Now()

	if date := cmd.String("date"); date != "" {
		var err error
		if from, err = time.ParseInLocation(time.DateOnly, date, time.Local); err != nil {
			return fmt.Errorf("--date %q is not a date like 2026-12-28", date)
		}
	}

	workdays, err := scope.ReadWorkdays()
	if err != nil {
		return err
	}

	// the times are read on the day the task moves to, which the daemon
	// works out by the same rule
	w, err := Window(
		cmd.String("before"),
		cmd.String("window"),
		cmd.String("zone"),
		calendar.NextWorkday(from, workdays),
	)
	if err != nil {
		return err
	}

	c, caller, err := dial(ctx, cmd)
	if err != nil {
		return err
	}

	res, err := c.Day.MoveTask(ctx, connect.NewRequest(&f10v1.MoveTaskRequest{
		Date: cmd.String("date"), Task: cmd.Args().First(), Reason: cmd.String("reason"), Window: w, Caller: caller,
	}))
	if err != nil {
		return apiclient.Err(err, cmd.Writer, cmd.ErrWriter)
	}

	fmt.Fprintf(cmd.Writer, "moved to %s\n\n", res.Msg.GetTo())
	Render(cmd.Writer, res.Msg.GetDay())

	return nil
}
