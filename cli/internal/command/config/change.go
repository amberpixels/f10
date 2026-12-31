package config

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/urfave/cli/v3"

	"github.com/amberpixels/f10/cli/internal/settings"
	"github.com/amberpixels/f10/cli/internal/target"
	"github.com/amberpixels/f10/cli/internal/ui"
)

func globalFlag(usage string) cli.Flag { return &cli.BoolFlag{Name: "global", Usage: usage} }

func changeFlags() []cli.Flag {
	return []cli.Flag{
		globalFlag("write your own file, which counts in every project"),
		&cli.BoolFlag{Name: "yes", Usage: "agree to a change that asks first"},
		ui.JSONFlag("print what changed as JSON"),
	}
}

func runGet(ctx context.Context, cmd *cli.Command) error {
	if cmd.Args().Len() != 1 {
		return errors.New("config get takes one key, such as merge_method")
	}

	dir, scoped, err := target.RootDir(cmd)
	if err != nil {
		return err
	}

	// under the name config, which a mistake in the settings does not stop
	t, err := target.At(ctx, dir, scoped, "config")
	if err != nil {
		return err
	}

	v, err := settings.Get(ctx, t, cmd.Args().First(), cmd.Bool("global"))
	if err != nil {
		return err
	}

	if cmd.Bool("json") {
		return ui.JSON(cmd.Writer, v)
	}

	switch {
	case len(v.Entries) > 0:
		writeEntries(cmd.Writer, v.Entries)
	case v.Text != "":
		fmt.Fprintln(cmd.Writer, v.Text)
	default:
		fmt.Fprintln(cmd.ErrWriter, notSet(v))
	}

	return nil
}

func notSet(v settings.Value) string {
	if v.Note == "" {
		return v.Name + " is not set"
	}

	return v.Name + " is not set: " + v.Note
}

func writeEntries(w io.Writer, entries []settings.Value) {
	for _, e := range entries {
		if len(e.Entries) > 0 {
			writeEntries(w, e.Entries)
		} else {
			fmt.Fprintf(w, "%s: %s\n", e.Name, e.Text)
		}
	}
}

func runSet(ctx context.Context, cmd *cli.Command) error {
	if cmd.Args().Len() != 2 {
		return errors.New("config set takes a key and a value, such as merge_method squash; quote a value with spaces")
	}

	return change(ctx, cmd, settings.Change{Name: cmd.Args().First(), Value: cmd.Args().Get(1)})
}

func runUnset(ctx context.Context, cmd *cli.Command) error {
	if cmd.Args().Len() != 1 {
		return errors.New("config unset takes one key, such as merge_method")
	}

	return change(ctx, cmd, settings.Change{Name: cmd.Args().First(), Unset: true})
}

func change(ctx context.Context, cmd *cli.Command, c settings.Change) error {
	dir, _, err := target.RootDir(cmd)
	if err != nil {
		return err
	}

	c.User, c.Yes = cmd.Bool("global"), cmd.Bool("yes")

	out, err := settings.Apply(ctx, dir, c)

	if ask, asked := errors.AsType[*settings.AskError](err); asked {
		if !ui.Interactive() {
			return fmt.Errorf(
				"%s\nNothing was written. Run it again with --yes to agree",
				strings.Join(ask.Words, "\n"),
			)
		}

		yes, readErr := agree(os.Stdin, cmd.ErrWriter, ask.Words)
		if readErr != nil {
			return readErr
		}

		if !yes {
			fmt.Fprintln(cmd.ErrWriter, "nothing was written")

			return nil
		}

		c.Yes = true
		out, err = settings.Apply(ctx, dir, c)
	}

	if err != nil {
		return err
	}

	if cmd.Bool("json") {
		return ui.JSON(cmd.Writer, out)
	}

	writeChanged(cmd.Writer, out, c.Unset)

	return nil
}

// agree asks a person. Anything but a yes is a no.
func agree(in io.Reader, w io.Writer, words []string) (bool, error) {
	fmt.Fprintf(w, "%s\nGo on? [y/N] ", strings.Join(words, "\n"))

	line, err := bufio.NewReader(in).ReadString('\n')
	if err != nil && !errors.Is(err, io.EOF) {
		return false, err
	}

	answer := strings.ToLower(strings.TrimSpace(line))

	return answer == "y" || answer == "yes", nil
}

func writeChanged(w io.Writer, out settings.Changed, unset bool) {
	shown := func(text string) string {
		if text == "" {
			return "not set"
		}

		return text
	}

	switch {
	case out.Written:
		fmt.Fprintf(w, "%s: %s -> %s\nwrote %s\n", out.Name, shown(out.Old), shown(out.New), out.File)
	case unset:
		fmt.Fprintf(w, "%s is not set in %s, so nothing was written\n", out.Name, out.File)
	case out.New != "":
		fmt.Fprintf(w, "%s is %s in %s already, so nothing was written\n", out.Name, out.New, out.File)
	}

	if unset {
		switch now := out.Now; {
		case now.Text != "":
			fmt.Fprintf(w, "now %s, %s\n", now.Text, now.Origin)
		case len(now.Entries) > 0:
			fmt.Fprintln(w, "now:")
			writeEntries(w, now.Entries)
		case now.Note != "":
			fmt.Fprintf(w, "now %s\n", now.Note)
		}
	}

	for _, note := range out.Notes {
		fmt.Fprintln(w, "note: "+note)
	}
}
