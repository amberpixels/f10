// Package records is the list and the show that explain and audit both
// offer over the records f10 saved. They call the API, as f10 web does.
package records

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/signal"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"text/tabwriter"

	"connectrpc.com/connect"
	"github.com/urfave/cli/v3"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"

	f10v1 "github.com/amberpixels/f10/cli/gen/f10/v1"
	"github.com/amberpixels/f10/cli/internal/apiclient"
	"github.com/amberpixels/f10/cli/internal/explain"
	"github.com/amberpixels/f10/cli/internal/textx"
	"github.com/amberpixels/f10/cli/internal/ui"
)

var jsonOut = protojson.MarshalOptions{UseProtoNames: true, EmitDefaultValues: true, Multiline: true, Indent: "  "}

const explains = f10v1.RecordKind_RECORD_KIND_EXPLAIN

func noun(kind f10v1.RecordKind) string {
	if kind == explains {
		return "explain"
	}

	return "audit"
}

// List is the `list` verb over one kind of record.
func List(kind f10v1.RecordKind) *cli.Command {
	usage := "the saved audit reports, newest first, each with how far the code has moved since"
	flags := []cli.Flag{
		&cli.StringFlag{Name: "subject", Usage: "only those whose subject, an audit's window, contains `TEXT`"},
		&cli.IntFlag{Name: "limit", Usage: "print at most `N` (default: 50)"},
		ui.JSONFlag("the answer as JSON"),
	}

	if kind == explains {
		usage = "the saved explains, newest first, each with how far the code has moved since"
		flags[0] = &cli.StringFlag{Name: "subject", Usage: "only those whose subject contains `TEXT`"}
		flags = append(flags, &cli.StringFlag{Name: "task", Usage: "only those about one task, as an `ID`"})
	}

	return &cli.Command{
		Name: "list", Usage: usage, ArgsUsage: " ", Flags: flags,
		Action: func(ctx context.Context, cmd *cli.Command) error { return list(ctx, cmd, kind) },
	}
}

// Show is the `show` verb over one kind of record.
func Show(kind f10v1.RecordKind) *cli.Command {
	flags := []cli.Flag{ui.JSONFlag("the record as JSON")}
	if kind == explains {
		flags = append(flags, &cli.BoolFlag{Name: "paced", Usage: "read it one beat per Enter"})
	}

	return &cli.Command{
		Name: "show", Usage: "print one, by the name list gives it", ArgsUsage: "<name>", Flags: flags,
		Action: func(ctx context.Context, cmd *cli.Command) error { return show(ctx, cmd, kind) },
	}
}

func list(ctx context.Context, cmd *cli.Command, kind f10v1.RecordKind) error {
	if cmd.Args().Len() > 0 {
		return ui.Refuse(ui.ExitUsage, "narrow the list with --subject", "%s list takes no argument", noun(kind))
	}

	c, caller, err := dial(ctx, cmd)
	if err != nil {
		return err
	}

	res, err := c.Records.ListRecords(ctx, connect.NewRequest(&f10v1.ListRecordsRequest{
		Kind: kind, Task: cmd.String("task"), Subject: cmd.String("subject"),
		Limit: int32(cmd.Int("limit")), Caller: caller, //nolint:gosec // a list length
	}))
	if err != nil {
		return apiclient.Err(err, cmd.Writer, cmd.ErrWriter)
	}

	if cmd.Bool("json") {
		return printJSON(cmd.Writer, res.Msg)
	}

	Render(cmd.Writer, kind, res.Msg)

	return nil
}

func show(ctx context.Context, cmd *cli.Command, kind f10v1.RecordKind) error {
	if cmd.Args().Len() != 1 {
		return ui.Refuse(ui.ExitUsage, "pass a name that list prints", "%s show: name one <name>", noun(kind))
	}

	c, caller, err := dial(ctx, cmd)
	if err != nil {
		return err
	}

	res, err := c.Records.GetRecord(ctx, connect.NewRequest(&f10v1.GetRecordRequest{
		Kind: kind, Name: cmd.Args().First(), Caller: caller,
	}))
	if err != nil {
		return apiclient.Err(err, cmd.Writer, cmd.ErrWriter)
	}

	m := res.Msg

	switch {
	case cmd.Bool("json"):
		return printJSON(cmd.Writer, m)
	case cmd.Bool("paced") && len(m.GetBeats()) > 0:
		return replay(ctx, cmd.Root().Reader, cmd.Writer, m)
	case cmd.Bool("paced"):
		fmt.Fprintln(cmd.ErrWriter, "this explain was saved before beats were, so it prints whole")
	}

	r := m.GetRecord()
	fmt.Fprintf(
		cmd.Writer,
		"%s: %s\nwritten: %s\ncode: %s\n\n%s",
		noun(kind),
		r.GetName(),
		when(r),
		Moved(r.GetMoved()),
		m.GetText(),
	)

	return nil
}

// replay reads a saved explain a beat at a time in this terminal.
func replay(ctx context.Context, in io.Reader, w io.Writer, m *f10v1.GetRecordResponse) error {
	d := explain.Draft{Title: m.GetRecord().GetTitle(), Header: m.GetIntro(), Settled: m.GetSettled()}

	for _, b := range m.GetBeats() {
		beat := explain.Beat{Text: b.GetText()}
		for _, q := range b.GetQuestions() {
			beat.QAs = append(beat.QAs, explain.QA{Question: q.GetQuestion(), Answer: q.GetAnswer()})
		}

		d.Beats = append(d.Beats, beat)
	}

	interrupts := make(chan os.Signal, 1)
	signal.Notify(interrupts, os.Interrupt)

	defer signal.Stop(interrupts)

	ctx, stop := signal.NotifyContext(ctx, syscall.SIGTERM, syscall.SIGHUP)
	defer stop()

	return explain.Replay(ctx, in, w, d, interrupts)
}

func dial(ctx context.Context, cmd *cli.Command) (*apiclient.Clients, *f10v1.CallerContext, error) {
	c, err := apiclient.Dial(ctx)
	if err != nil {
		return nil, nil, err
	}

	caller, err := c.Caller(cmd)

	return c, caller, err
}

func printJSON(w io.Writer, m proto.Message) error {
	out, err := jsonOut.Marshal(m)
	if err != nil {
		return errors.Join(errors.New("printing the answer as JSON"), err)
	}

	_, err = fmt.Fprintln(w, string(out))

	return err
}

func when(r *f10v1.Record) string { return r.GetWritten().AsTime().Local().Format("2006-01-02 15:04") }

// Render is a listing for a terminal, a record per row.
func Render(w io.Writer, kind f10v1.RecordKind, m *f10v1.ListRecordsResponse) {
	if len(m.GetRecords()) == 0 {
		fmt.Fprintf(w, "no saved %s matches\n", noun(kind))

		return
	}

	tw := tabwriter.NewWriter(w, 0, 0, 2, ' ', 0)

	for _, r := range m.GetRecords() {
		cells := []string{r.GetName(), when(r), r.GetSubject(), Moved(r.GetMoved())}
		if kind != explains {
			cells = slices.Insert(cells, 3, Counted(r))
		}

		fmt.Fprintln(tw, strings.Join(cells, "\t"))
	}

	_ = tw.Flush()

	if more := int(m.GetTotal()) - len(m.GetRecords()); more > 0 {
		fmt.Fprintf(w, "%d more: pass --limit %d\n", more, m.GetTotal())
	}
}

// Counted says how many findings an audit holds, and what of it is not known.
func Counted(r *f10v1.Record) string {
	switch bugs, all := int(r.GetBugs()), int(r.GetFindings()); {
	case r.Findings != nil:
		return strconv.Itoa(all) + " " + textx.Plural(all, "finding", "findings")
	case r.Bugs != nil:
		return strconv.Itoa(bugs) + " " + textx.Plural(bugs, "bug", "bugs") + ", the rest not counted"
	}

	return "not counted"
}

// Moved says how far the code has moved since a record was written.
func Moved(m *f10v1.Moved) string {
	var s string

	switch m.GetState() {
	case f10v1.MovedState_MOVED_STATE_COUNTED:
		s = "current"
		if n := int(m.GetCommits()); n > 0 {
			s = strconv.Itoa(n) + " " + textx.Plural(n, "commit", "commits") + " since"
		}

		if m.GetBranchGone() {
			return s + " on " + m.GetAgainst() + ", its branch is gone"
		}
	case f10v1.MovedState_MOVED_STATE_BRANCH_GONE:
		s = "branch gone"
	case f10v1.MovedState_MOVED_STATE_REWRITTEN:
		s = "branch rewritten since"
	case f10v1.MovedState_MOVED_STATE_UNKNOWN, f10v1.MovedState_MOVED_STATE_UNSPECIFIED:
		s = "unknown"
		if reason := strings.TrimSpace(m.GetReason()); reason != "" {
			s += ": " + reason
		}
	}

	return s
}
