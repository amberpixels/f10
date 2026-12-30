package now

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"time"

	"connectrpc.com/connect"
	"github.com/urfave/cli/v3"
	"google.golang.org/protobuf/encoding/protojson"

	f10v1 "github.com/amberpixels/f10/cli/gen/f10/v1"
	"github.com/amberpixels/f10/cli/internal/apiclient"
	"github.com/amberpixels/f10/cli/internal/buildinfo"
	"github.com/amberpixels/f10/cli/internal/daemon"
	"github.com/amberpixels/f10/cli/internal/daypick"
	"github.com/amberpixels/f10/cli/internal/edition"
	"github.com/amberpixels/f10/cli/internal/shell"
	"github.com/amberpixels/f10/cli/internal/ui"
	"github.com/amberpixels/f10/cli/internal/webui"
)

func pickCommand() *cli.Command {
	return &cli.Command{
		Name: "pick",
		Usage: "the morning's pick: a standup's question of what comes next, answered once in " +
			edition.CLI() + " web or in the chat",
		Description: "A standup opens a pick with the tasks it offers and its report, waits on it, and takes the " +
			"first answer from either way in. The ticked tasks go into Now as the person's own choice.",
		Commands: []*cli.Command{
			{
				Name:      "open",
				Usage:     "save an offer, read as JSON from a file or from - (stdin), and open its page",
				ArgsUsage: "<file | ->",
				Flags: []cli.Flag{
					&cli.BoolFlag{Name: "link", Usage: "print the link and open nothing"},
				},
				Action: pickOpen,
			},
			{
				Name:      "wait",
				Usage:     "block until the pick is answered or cancelled, then print the answer as JSON",
				ArgsUsage: "<id>",
				Action:    pickWait,
			},
			{
				Name:      "answer",
				Usage:     "answer a pick from the chat, read as JSON from a file or from - (stdin); the first answer wins",
				ArgsUsage: "<id> <file | ->",
				Action:    pickAnswer,
			},
			{
				Name:      "cancel",
				Usage:     "close an open pick with no answer",
				ArgsUsage: "<id>",
				Action:    pickCancel,
			},
		},
	}
}

// The seams of pick open: where the daemon serves the page, and the
// browser. A test swaps them.
var (
	pickPage = func(ctx context.Context) (daemon.Dashboard, error) {
		dir := daemon.RunDir()
		if _, err := daemon.Ensure(ctx, dir, buildinfo.Version()); err != nil {
			return daemon.Dashboard{}, fmt.Errorf("the daemon did not start: %w", err)
		}

		return daemon.OpenDashboard(ctx, dir)
	}
	pickOpener  = shell.Opener
	pickBrowser = func(ctx context.Context, link string) error { return ui.Open(ctx, "", link) }
)

func readArg(cmd *cli.Command, name string) ([]byte, error) {
	if name == "-" {
		return io.ReadAll(cmd.Reader)
	}

	return os.ReadFile(name)
}

// ReadOffer reads an offer as JSON. A key it does not know is refused, so
// a misspelt one is never dropped in silence.
func ReadOffer(data []byte) (*f10v1.Pick, error) {
	p := &f10v1.Pick{}
	if err := protojson.Unmarshal(data, p); err != nil {
		return nil, fmt.Errorf("the offer does not read as a pick: %w", err)
	}

	return p, nil
}

// noPage says why the standup asks in the chat. It is not a failure: the
// questionnaire is the other way to ask.
func noPage(w io.Writer, why string) error {
	_, err := fmt.Fprintln(w, "page: none - "+why)

	return err
}

func pickOpen(ctx context.Context, cmd *cli.Command) error {
	if cmd.Args().Len() != 1 {
		return fmt.Errorf("now pick open takes one argument: a file, or - for stdin\n"+
			"usage: %s now pick open <file | -> [--link]", edition.CLI())
	}

	data, err := readArg(cmd, cmd.Args().First())
	if err != nil {
		return err
	}

	offer, err := ReadOffer(data)
	if err != nil {
		return err
	}

	// nothing is saved for a page nobody can open
	page, err := pickPage(ctx)

	switch {
	case err != nil:
		return noPage(cmd.Writer, err.Error())
	case page.Addr == "":
		return noPage(cmd.Writer, "the daemon serves no page on 127.0.0.1: "+firstOf(page.Reason, "no reason given"))
	case !cmd.Bool("link") && pickOpener() == "":
		return noPage(cmd.Writer, "no OS opener (open/xdg-open) on PATH")
	}

	c, caller, err := dial(ctx, cmd)
	if err != nil {
		return err
	}

	res, err := c.Day.OpenPick(ctx, connect.NewRequest(&f10v1.OpenPickRequest{Pick: offer, Caller: caller}))
	if err != nil {
		return apiclient.Err(err, cmd.Writer, cmd.ErrWriter)
	}

	if owed := res.Msg.GetAnswered(); owed != nil {
		_, err := fmt.Fprintln(cmd.Writer, "answered: "+owed.GetId())

		return err
	}

	opened := res.Msg.GetPick().GetId()
	link := webui.PickLink(page.Addr, page.Code, opened)

	if !page.NamesProjects {
		link = webui.OldLink(page.Addr, page.Code, "/pick", url.Values{"id": {opened}})
	}

	if !cmd.Bool("link") {
		if err := pickBrowser(ctx, link); err != nil {
			_, _ = c.Day.CancelPick(ctx, connect.NewRequest(&f10v1.CancelPickRequest{Id: opened, Caller: caller}))

			return noPage(cmd.Writer, "the browser did not open: "+err.Error())
		}
	}

	_, err = fmt.Fprintf(cmd.Writer, "pick: %s\nlink: %s\n", opened, link)

	return err
}

// An Outcome is how a pick closed, as wait and answer print it.
type Outcome struct {
	ID string `json:"id"`
	// State is answered or cancelled
	State string `json:"state"`
	// Way is page or chat, the way in whose answer stands
	Way    string   `json:"way,omitempty"`
	Picked []Picked `json:"picked"`
	// Text is the report as the person left it
	Text string `json:"text,omitempty"`
	// Failed names each ticked task Now did not take
	Failed []string `json:"failed,omitempty"`
	// Won is set by answer alone: false when the page had answered first
	Won *bool `json:"won,omitempty"`
}

// Picked is the tasks ticked in one project.
type Picked struct {
	Project string   `json:"project"`
	Tasks   []string `json:"tasks"`
}

// OutcomeOf is the outcome of a closed pick.
func OutcomeOf(p *f10v1.Pick) Outcome {
	out := Outcome{ID: p.GetId(), State: "cancelled", Picked: []Picked{}}

	a := p.GetAnswer()
	if p.GetState() != f10v1.PickState_PICK_STATE_ANSWERED || a == nil {
		return out
	}

	out.State, out.Way, out.Text, out.Failed = "answered", "page", a.GetText(), a.GetFailed()
	if a.GetWay() == f10v1.PickWay_PICK_WAY_CHAT {
		out.Way = "chat"
	}

	for _, c := range a.GetPicked() {
		out.Picked = append(out.Picked, Picked{Project: c.GetProject(), Tasks: c.GetTasks()})
	}

	return out
}

func printOutcome(w io.Writer, o Outcome) error {
	out, err := json.MarshalIndent(o, "", "  ")
	if err != nil {
		return err
	}

	_, err = fmt.Fprintln(w, string(out))

	return err
}

// waitDown is how long wait keeps trying a daemon that does not answer,
// which covers a restart and ends a wait on one that is gone.
const waitDown = 2 * time.Minute

// Wait reads the pick through get every interval until it is no longer
// open. A read that fails is tried again until down has passed with no
// good read. A pick that is gone ends the wait at once.
func Wait(
	ctx context.Context, get func(context.Context) (*f10v1.Pick, error), every, down time.Duration,
) (*f10v1.Pick, error) {
	var failing time.Time

	for {
		p, err := get(ctx)

		switch {
		case err == nil && p.GetState() != f10v1.PickState_PICK_STATE_OPEN:
			return p, nil
		case err == nil:
			failing = time.Time{}
		case connect.CodeOf(err) == connect.CodeNotFound:
			return nil, err
		case failing.IsZero():
			failing = time.Now()
		case time.Since(failing) > down:
			return nil, fmt.Errorf("the daemon has not answered for %s: %w", down, err)
		}

		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(every):
		}
	}
}

func pickWait(ctx context.Context, cmd *cli.Command) error {
	if cmd.Args().Len() != 1 {
		return fmt.Errorf("now pick wait takes the pick's id\nusage: %s now pick wait <id>", edition.CLI())
	}

	id := cmd.Args().First()

	down := false

	get := func(ctx context.Context) (*f10v1.Pick, error) {
		// only after a read failed: a daemon that answers needs no start,
		// and a hello every two seconds would be one more call per read
		if down && daemon.Supported {
			_, _ = daemon.Ensure(ctx, daemon.RunDir(), buildinfo.Version())
		}

		c, caller, err := dial(ctx, cmd)
		if err != nil {
			down = true

			return nil, err
		}

		res, err := c.Day.GetPick(ctx, connect.NewRequest(&f10v1.GetPickRequest{Id: id, Wait: true, Caller: caller}))
		down = err != nil && connect.CodeOf(err) != connect.CodeNotFound

		if err != nil {
			return nil, err
		}

		return res.Msg.GetPick(), nil
	}

	p, err := Wait(ctx, get, daypick.WaitEvery, waitDown)
	if err != nil {
		return apiclient.Err(err, cmd.Writer, cmd.ErrWriter)
	}

	// the page's answer is readable before the refusals are written
	// beside it, so an answer just given is read once more
	if fresh := settleFor - time.Since(p.GetAnswer().GetAt().AsTime()); isPage(p) && fresh > 0 {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(fresh):
		}

		if again, err := get(ctx); err == nil {
			p = again
		}
	}

	return printOutcome(cmd.Writer, OutcomeOf(p))
}

// settleFor is how long after a page's answer its writes to Now may still run.
const settleFor = 3 * time.Second

func isPage(p *f10v1.Pick) bool {
	return p.GetState() == f10v1.PickState_PICK_STATE_ANSWERED && p.GetAnswer().GetWay() == f10v1.PickWay_PICK_WAY_PAGE
}

// ReadAnswer reads the chat's answer as JSON: picked and text.
func ReadAnswer(data []byte) (*f10v1.AnswerPickRequest, error) {
	m := &f10v1.AnswerPickRequest{}
	if err := protojson.Unmarshal(data, m); err != nil {
		return nil, fmt.Errorf("the answer does not read as one: %w", err)
	}

	if m.GetText() == "" {
		return nil, errors.New("the answer needs text: the report with its Next section filled")
	}

	return m, nil
}

func pickAnswer(ctx context.Context, cmd *cli.Command) error {
	if cmd.Args().Len() != 2 {
		return fmt.Errorf("now pick answer takes the pick's id and a file, or - for stdin\n"+
			"usage: %s now pick answer <id> <file | ->", edition.CLI())
	}

	data, err := readArg(cmd, cmd.Args().Get(1))
	if err != nil {
		return err
	}

	m, err := ReadAnswer(data)
	if err != nil {
		return err
	}

	c, caller, err := dial(ctx, cmd)
	if err != nil {
		return err
	}

	m.Id, m.Way, m.Caller = cmd.Args().First(), f10v1.PickWay_PICK_WAY_CHAT, caller

	res, err := c.Day.AnswerPick(ctx, connect.NewRequest(m))
	if err != nil {
		return apiclient.Err(err, cmd.Writer, cmd.ErrWriter)
	}

	o := OutcomeOf(res.Msg.GetPick())
	won := res.Msg.GetWon()
	o.Won = &won

	return printOutcome(cmd.Writer, o)
}

func pickCancel(ctx context.Context, cmd *cli.Command) error {
	if cmd.Args().Len() != 1 {
		return fmt.Errorf("now pick cancel takes the pick's id\nusage: %s now pick cancel <id>", edition.CLI())
	}

	c, caller, err := dial(ctx, cmd)
	if err != nil {
		return err
	}

	res, err := c.Day.CancelPick(
		ctx,
		connect.NewRequest(&f10v1.CancelPickRequest{Id: cmd.Args().First(), Caller: caller}),
	)
	if err != nil {
		return apiclient.Err(err, cmd.Writer, cmd.ErrWriter)
	}

	return printOutcome(cmd.Writer, OutcomeOf(res.Msg.GetPick()))
}
