// Package now is the f10 now command. It prints Now, the few tasks on a
// project's table, hands a proposal to the daemon, takes a task off, and
// reads what was finished.
package now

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
	"google.golang.org/protobuf/proto"

	f10v1 "github.com/amberpixels/f10/cli/gen/f10/v1"
	"github.com/amberpixels/f10/cli/internal/apiclient"
	"github.com/amberpixels/f10/cli/internal/edition"
	"github.com/amberpixels/f10/cli/internal/lookaround"
	"github.com/amberpixels/f10/cli/internal/storage"
	"github.com/amberpixels/f10/cli/internal/target"
)

func Command() *cli.Command {
	return &cli.Command{
		Name:  "now",
		Usage: "the tasks on the project's table, in order, with what was put off and what could join",
		Description: "Now is one standing list with no date, which a project with working days reads by the day. A task joins when it is proposed, added or started, and stays " +
			"until it is merged or finished, put off or sent back. A request that merged on the host finishes its " +
			"task with no command here.",
		ArgsUsage: " ",
		Flags: []cli.Flag{
			&cli.BoolFlag{Name: "json", Usage: "print Now as JSON"},
		},
		Action: show,
		Commands: []*cli.Command{
			{
				Name:  "inputs",
				Usage: "what a proposal is made from: your rows of the board with their requests and handoffs, and Now as it stands",
				Flags: []cli.Flag{
					&cli.BoolFlag{Name: "json", Usage: "print JSON, the only form"},
				},
				Action: inputs,
			},
			{
				Name: "propose",
				Usage: "save a proposal, read as JSON from a file or from - (stdin); it adds tasks and refreshes the " +
					"ones there, and takes none off",
				ArgsUsage: "<file | ->",
				Action:    proposeCmd,
			},
			{
				Name:      "add",
				Usage:     "put a task in Now as the person's own choice, one put off or sent back included",
				ArgsUsage: "<task>",
				Flags: []cli.Flag{
					&cli.BoolFlag{Name: "must", Usage: "mark it as one that must be done today (needs working days)"},
				},
				Action: addCmd,
			},
			{
				Name:      "put-off",
				Usage:     "take a task off Now to the top of the candidates, until the next working day where the project has them",
				ArgsUsage: "<task>",
				Flags: []cli.Flag{
					&cli.StringFlag{Name: "reason", Usage: "why, in a line"},
					&cli.StringFlag{Name: "to", Usage: "the `DATE` it is back (needs working days)"},
					&cli.StringFlag{
						Name:  "before",
						Usage: "the `TIME` it must land by on that date, as HH:MM (needs working days)",
					},
					&cli.StringFlag{
						Name:  "window",
						Usage: "the `FROM-TO` it should land in on that date, as HH:MM-HH:MM (needs working days)",
					},
					&cli.StringFlag{Name: "zone", Usage: "the IANA `ZONE` the times are in (default: this machine's)"},
				},
				Action: putOffCmd,
			},
			{
				Name:      "remove",
				Usage:     "send a task back to the candidates, with an optional reason",
				ArgsUsage: "<task>",
				Flags:     []cli.Flag{&cli.StringFlag{Name: "reason", Usage: "why, in a line"}},
				Action:    removeCmd,
			},
			{
				Name:      "finished",
				Usage:     "what landed on a date or in a range of dates (default: today)",
				ArgsUsage: "[<date> | <from>..<to>]",
				Flags: []cli.Flag{
					&cli.StringFlag{
						Name:  "day",
						Usage: "print the Day saved for `DATE` before Now replaced it, as it stood",
					},
					&cli.StringFlag{
						Name:  "zone",
						Usage: "the IANA `ZONE` the dates are in (default: this machine's); not used with working days",
					},
					&cli.BoolFlag{Name: "json", Usage: "print JSON"},
				},
				Action: finishedCmd,
			},
			{
				Name:      "candidates",
				Usage:     "the tasks that could join Now, put off first and then closest to done, each with why it is there",
				ArgsUsage: "[<query>]",
				Flags: []cli.Flag{
					&cli.BoolFlag{Name: "hidden", Usage: "also list the tasks marked as not candidates"},
					&cli.BoolFlag{Name: "json", Usage: "print JSON"},
				},
				Action: candidatesCmd,
			},
			{
				Name:      "hide",
				Usage:     "mark a task as not a candidate; it comes back when its priority or status changes",
				ArgsUsage: "<task>",
				Action:    func(ctx context.Context, cmd *cli.Command) error { return markCmd(ctx, cmd, true) },
			},
			{
				Name:      "unhide",
				Usage:     "bring a hidden task back among the candidates",
				ArgsUsage: "<task>",
				Action:    func(ctx context.Context, cmd *cli.Command) error { return markCmd(ctx, cmd, false) },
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
			"now takes no argument: %q is not a subcommand (inputs, propose, add, put-off, remove, finished, "+
				"candidates, hide, unhide, pick)",
			cmd.Args().First(),
		)
	}

	c, caller, err := dial(ctx, cmd)
	if err != nil {
		return err
	}

	res, err := c.Now.GetNow(ctx, connect.NewRequest(&f10v1.GetNowRequest{Check: true, Caller: caller}))
	if err != nil {
		return apiclient.Err(err, cmd.Writer, cmd.ErrWriter)
	}

	if cmd.Bool("json") {
		return printJSON(cmd.Writer, res.Msg.GetNow())
	}

	Render(cmd.Writer, res.Msg.GetNow(), time.Now())

	return nil
}

func printJSON(w io.Writer, m proto.Message) error {
	out, err := jsonOut.Marshal(m)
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
	// Step, Mover and Move are the task's bar. Mover is person, agent or
	// blocked. Part is its current part's number where earlier requests of
	// it merged
	Step  string `json:"step,omitempty"`
	Mover string `json:"mover,omitempty"`
	Move  string `json:"move,omitempty"`
	Part  int32  `json:"part,omitempty"`
	// Holds are the facts that keep the task from merging, in the words a
	// proposal's note_while takes
	Holds []string `json:"holds,omitempty"`
	// TakenOver marks a teammate's task started on this machine
	TakenOver bool `json:"taken_over,omitempty"`
	// NotCandidate marks a task the person said is not a candidate: it is
	// never proposed, and the daemon refuses it in a proposal
	NotCandidate bool `json:"not_candidate,omitempty"`
	// Off is "put off" or "sent back" for a task the person took off Now: the
	// daemon refuses it in a proposal until they add it again
	Off string `json:"off,omitempty"`
	// Members are the tasks the row's request delivers when it is a bundle,
	// the lead first. A proposal names the bundle once, by this row's task
	Members []InputMember `json:"members,omitempty"`
}

// An InputMember is one task of a bundle: how far it is by itself, and who
// has to accept it where somebody does.
type InputMember struct {
	Task    string `json:"task"`
	Title   string `json:"title,omitempty"`
	Step    string `json:"step,omitempty"`
	SignOff string `json:"sign_off,omitempty"` // the person asked
	Given   bool   `json:"given,omitempty"`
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
// teammates' ones started on this machine are in it, with the rows nobody is
// named on. A board that does not know its reader gives every row.
func Rows(b *f10v1.Board, root storage.Root) []InputRow {
	out := []InputRow{}

	for _, r := range b.GetRows() {
		ref := r.GetTask().GetRef()
		// a finished row is named for the home, and is no task to place.
		// A member is placed with its bundle, under its lead's row
		if ref.GetId() == "" || r.GetStage() == lookaround.StageDone || r.GetIn() != "" {
			continue
		}

		theirs := b.GetReaderKnown() && !r.GetMine() && r.GetWho().GetPerson() != ""
		taken := theirs && r.GetWhere().GetWorktree() != ""

		if theirs && !taken {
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

		for _, m := range r.GetBundle().GetMembers() {
			row.Members = append(row.Members, InputMember{
				Task: m.GetTask().GetId(), Title: m.GetTask().GetTitle(), Step: m.GetProgress().GetStep(),
				SignOff: m.GetSignOff().GetWho(), Given: m.GetSignOff().GetGiven(),
			})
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

	// the board is read fresh, which also saves it for Now to read titles from
	board, err := c.Board.GetBoard(ctx, connect.NewRequest(&f10v1.GetBoardRequest{
		View: f10v1.BoardView_BOARD_VIEW_STATE, Caller: caller,
	}))
	if err != nil {
		return apiclient.Err(err, cmd.Writer, cmd.ErrWriter)
	}

	apiclient.Print(io.Discard, cmd.ErrWriter, board.Msg.GetPrinted())

	res, err := c.Now.GetNow(ctx, connect.NewRequest(&f10v1.GetNowRequest{Check: true, Caller: caller}))
	if err != nil {
		return apiclient.Err(err, cmd.Writer, cmd.ErrWriter)
	}

	standing, err := jsonOut.Marshal(res.Msg.GetNow())
	if err != nil {
		return err
	}

	pool, err := c.Day.GetCandidates(ctx, connect.NewRequest(&f10v1.GetCandidatesRequest{Caller: caller}))
	if err != nil {
		return apiclient.Err(err, cmd.Writer, cmd.ErrWriter)
	}

	out, err := json.MarshalIndent(struct {
		// Now is the list as it stands: yours on a task names what the person
		// set, and held are the tasks they put off or sent back
		Now  json.RawMessage `json:"now"`
		Rows []InputRow      `json:"rows"`
		// Candidates is the pool the page shows, closest to done first: the
		// rows that could land, the tracker's backlog and what is tied to
		// open work. CandidatesMore counts the ones past the pool's limit
		Candidates     []InputCandidate `json:"candidates"`
		CandidatesMore int32            `json:"candidates_more,omitempty"`
	}{
		Now:        standing,
		Rows:       MarkOff(MarkHidden(Rows(board.Msg.GetBoard(), t.Layout.StorageRoot), pool.Msg), res.Msg.GetNow()),
		Candidates: Candidates(pool.Msg), CandidatesMore: pool.Msg.GetMore(),
	}, "", "  ")
	if err != nil {
		return err
	}

	_, err = fmt.Fprintln(cmd.Writer, string(out))

	return err
}

// ReadProposal reads a proposal as JSON. A key it does not know is refused,
// so a misspelt one is never dropped in silence.
func ReadProposal(data []byte) (*f10v1.NowProposed, error) {
	p := &f10v1.NowProposed{}
	if err := protojson.Unmarshal(data, p); err != nil {
		return nil, fmt.Errorf("the proposal does not read: %w", err)
	}

	if len(p.GetTasks()) == 0 {
		return nil, errors.New("the proposal names no task: it needs tasks")
	}

	return p, nil
}

func proposeCmd(ctx context.Context, cmd *cli.Command) error {
	if cmd.Args().Len() != 1 {
		return fmt.Errorf("now propose takes one argument: a file, or - for stdin\n"+
			"usage: %s now propose <file | ->", edition.CLI())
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

	res, err := c.Now.ProposeNow(ctx, connect.NewRequest(&f10v1.ProposeNowRequest{Proposal: p, Caller: caller}))
	if err != nil {
		return apiclient.Err(err, cmd.Writer, cmd.ErrWriter)
	}

	Render(cmd.Writer, res.Msg.GetNow(), time.Now())

	return nil
}

func addCmd(ctx context.Context, cmd *cli.Command) error {
	return editCmd(ctx, cmd, "add <task> [--must]", func(task string) *f10v1.NowEdited {
		return &f10v1.NowEdited{Task: task, Change: &f10v1.NowEdited_Added{
			Added: &f10v1.DayItem{Task: task, Must: cmd.Bool("must")},
		}}
	})
}

func removeCmd(ctx context.Context, cmd *cli.Command) error {
	return editCmd(ctx, cmd, "remove <task> [--reason <text>]", func(task string) *f10v1.NowEdited {
		return &f10v1.NowEdited{
			Task:   task,
			Change: &f10v1.NowEdited_Removed{Removed: strings.TrimSpace(cmd.String("reason"))},
		}
	})
}

// editCmd saves the person's change to the one task the command names.
func editCmd(ctx context.Context, cmd *cli.Command, usage string, change func(task string) *f10v1.NowEdited) error {
	if cmd.Args().Len() != 1 {
		return fmt.Errorf("now %s takes one task\nusage: %s now %s", cmd.Name, edition.CLI(), usage)
	}

	c, caller, err := dial(ctx, cmd)
	if err != nil {
		return err
	}

	res, err := c.Now.EditNow(ctx, connect.NewRequest(&f10v1.EditNowRequest{
		Edit: change(cmd.Args().First()), Caller: caller,
	}))
	if err != nil {
		return apiclient.Err(err, cmd.Writer, cmd.ErrWriter)
	}

	Render(cmd.Writer, res.Msg.GetNow(), time.Now())

	return nil
}

func putOffCmd(ctx context.Context, cmd *cli.Command) error {
	if cmd.Args().Len() != 1 {
		return fmt.Errorf("now put-off takes one task\nusage: %s now put-off <task> [--reason <text>] [--to <date>] "+
			"[--before <HH:MM> | --window <HH:MM-HH:MM>] [--zone <zone>]", edition.CLI())
	}

	from, before, err := clocks(cmd.String("window"), cmd.String("before"))
	if err != nil {
		return err
	}

	c, caller, err := dial(ctx, cmd)
	if err != nil {
		return err
	}

	res, err := c.Now.PutOff(ctx, connect.NewRequest(&f10v1.PutOffRequest{
		Task: cmd.Args().First(), Reason: cmd.String("reason"), Caller: caller,
		To: cmd.String("to"), StartClock: from, EndClock: before, Zone: cmd.String("zone"),
	}))
	if err != nil {
		return apiclient.Err(err, cmd.Writer, cmd.ErrWriter)
	}

	Render(cmd.Writer, res.Msg.GetNow(), time.Now())

	return nil
}

// clocks is the times --window and --before give, as a start and an end.
func clocks(window, before string) (string, string, error) {
	if window == "" {
		return "", before, nil
	}

	from, to, ok := strings.Cut(window, "-")

	switch {
	case before != "":
		return "", "", errors.New("--before and --window both say when it lands: give one")
	case !ok || from == "" || to == "":
		return "", "", fmt.Errorf("--window %q is not two times like 07:00-09:00", window)
	}

	return from, to, nil
}

func finishedCmd(ctx context.Context, cmd *cli.Command) error {
	usage := fmt.Sprintf("usage: %s now finished [<date> | <from>..<to>] | --day <date>", edition.CLI())

	if cmd.Args().Len() > 1 {
		return errors.New("now finished takes one date or one range\n" + usage)
	}

	saved := cmd.String("day")
	if saved != "" && (cmd.Args().Len() > 0 || cmd.String("zone") != "") {
		return errors.New("--day prints one saved Day, and takes no other date and no --zone\n" + usage)
	}

	c, caller, err := dial(ctx, cmd)
	if err != nil {
		return err
	}

	if saved != "" {
		res, err := c.Day.GetDay(ctx, connect.NewRequest(&f10v1.GetDayRequest{
			Date: saved, AsSaved: true, Caller: caller,
		}))
		if err != nil {
			return apiclient.Err(err, cmd.Writer, cmd.ErrWriter)
		}

		if cmd.Bool("json") {
			return printJSON(cmd.Writer, res.Msg.GetDay())
		}

		RenderDay(cmd.Writer, res.Msg.GetDay())

		return nil
	}

	from, to, _ := strings.Cut(cmd.Args().First(), "..")

	res, err := c.Now.GetFinished(ctx, connect.NewRequest(&f10v1.GetFinishedRequest{
		From: from, To: to, Zone: cmd.String("zone"), Caller: caller,
	}))
	if err != nil {
		return apiclient.Err(err, cmd.Writer, cmd.ErrWriter)
	}

	if cmd.Bool("json") {
		return printJSON(cmd.Writer, res.Msg)
	}

	RenderFinished(cmd.Writer, res.Msg)

	return nil
}

func candidatesCmd(ctx context.Context, cmd *cli.Command) error {
	if cmd.Args().Len() > 1 {
		return fmt.Errorf("now candidates takes one query at most\nusage: %s now candidates [<query>] [--hidden]",
			edition.CLI())
	}

	c, caller, err := dial(ctx, cmd)
	if err != nil {
		return err
	}

	res, err := c.Day.GetCandidates(ctx, connect.NewRequest(&f10v1.GetCandidatesRequest{
		Query: cmd.Args().First(), Caller: caller,
	}))
	if err != nil {
		return apiclient.Err(err, cmd.Writer, cmd.ErrWriter)
	}

	if cmd.Bool("json") {
		return printJSON(cmd.Writer, res.Msg)
	}

	RenderCandidates(cmd.Writer, res.Msg, cmd.Bool("hidden"), time.Now())

	return nil
}

func markCmd(ctx context.Context, cmd *cli.Command, hidden bool) error {
	verb := "unhide"
	if hidden {
		verb = "hide"
	}

	if cmd.Args().Len() != 1 {
		return fmt.Errorf("now %s takes one task\nusage: %s now %s <task>", verb, edition.CLI(), verb)
	}

	c, caller, err := dial(ctx, cmd)
	if err != nil {
		return err
	}

	task := cmd.Args().First()

	if _, err := c.Day.MarkCandidate(ctx, connect.NewRequest(&f10v1.MarkCandidateRequest{
		Task: task, Hidden: hidden, Caller: caller,
	})); err != nil {
		return apiclient.Err(err, cmd.Writer, cmd.ErrWriter)
	}

	if hidden {
		fmt.Fprintf(cmd.Writer, "%s is not a candidate; it comes back when its priority or status changes\n", task)
	} else {
		fmt.Fprintf(cmd.Writer, "%s is back among the candidates\n", task)
	}

	return nil
}

// An InputCandidate is one task of the pool, as a proposal reads it.
type InputCandidate struct {
	Task  string `json:"task"`
	Title string `json:"title,omitempty"`
	// Why is the reason it is in the pool, and Related the open task a
	// related one is tied to. Rule is the rule that admitted it: put off,
	// open request, started, backlog, related or removed
	Why      string `json:"why"`
	Rule     string `json:"rule"`
	Related  string `json:"related,omitempty"`
	Priority string `json:"priority,omitempty"`
	Status   string `json:"status,omitempty"`
	Step     string `json:"step,omitempty"`
	PR       int32  `json:"pr,omitempty"`
	// Removed marks a task the person sent back, and PutOff one they put
	// off, each with their Reason
	Removed bool   `json:"removed,omitempty"`
	PutOff  bool   `json:"put_off,omitempty"`
	Reason  string `json:"reason,omitempty"`
	// BackOn is the date a task put off is back by itself
	BackOn string `json:"back_on,omitempty"`
}

// Candidates is the pool as a proposal reads it: no hidden task is in it.
func Candidates(res *f10v1.GetCandidatesResponse) []InputCandidate {
	out := []InputCandidate{}

	for _, c := range res.GetCandidates() {
		if c.GetHidden() {
			continue
		}

		out = append(out, InputCandidate{
			Task: c.GetTask().GetId(), Title: c.GetTask().GetTitle(), Why: c.GetWhy().GetText(),
			Rule: c.GetWhy().GetRule(), Related: c.GetWhy().GetRelated().GetId(), Priority: c.GetPriority(),
			Status: c.GetStatus(), Step: c.GetProgress().GetStep(), PR: c.GetPr().GetNumber(), Removed: c.GetRemoved(),
			PutOff: c.GetPutOff(), Reason: c.GetReason(), BackOn: c.GetBackOn(),
		})
	}

	return out
}

// MarkHidden marks the rows the person said are not candidates, so a
// proposal made from the rows leaves them out as one made from the pool does.
func MarkHidden(rows []InputRow, res *f10v1.GetCandidatesResponse) []InputRow {
	for i, r := range rows {
		rows[i].NotCandidate = slices.ContainsFunc(res.GetHidden(), func(c *f10v1.DayCandidate) bool {
			return strings.EqualFold(c.GetTask().GetId(), r.Task)
		})
	}

	return rows
}

// MarkOff marks the rows of the tasks the person took off Now.
func MarkOff(rows []InputRow, n *f10v1.Now) []InputRow {
	for i, r := range rows {
		for _, h := range n.GetHeld() {
			if !strings.EqualFold(h.GetTask().GetId(), r.Task) {
				continue
			}

			rows[i].Off = "sent back"
			if h.GetPutOff() {
				rows[i].Off = "put off"
			}
		}
	}

	return rows
}
