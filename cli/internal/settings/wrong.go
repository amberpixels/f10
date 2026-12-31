package settings

import (
	"cmp"
	"context"
	"errors"
	"slices"
	"strings"

	"github.com/amberpixels/f10/cli/internal/facts"
)

// A WrongError is a change with a mistake in it. Its text is the command's,
// and Mistakes has where each one is.
type WrongError struct {
	Mistakes facts.MistakesError

	err error
}

func (e *WrongError) Error() string { return e.err.Error() }
func (e *WrongError) Unwrap() error { return e.err }

// wrongValue is a value its kind refused, said as err says it.
func wrongValue(name string, mistake, err error) error {
	return &WrongError{Mistakes: facts.In(name, mistake), err: err}
}

// wrongFile is what the check of the whole file refused, said as err says
// it. lines are the check's, and block is the text it read.
func wrongFile(block []byte, lines []string, err error) error {
	known := facts.WrongIn(block)
	slices.SortFunc(known, func(a, b facts.Wrong) int {
		return cmp.Or(strings.Compare(a.Setting, b.Setting), cmp.Compare(a.Step, b.Step))
	})

	var out facts.MistakesError

	for _, line := range lines {
		found := false

		for _, w := range known {
			if strings.HasSuffix(line, w.Line) {
				out, found = append(out, w.Mistake), true
			}
		}

		if !found {
			out = append(out, placed(line))
		}
	}

	return &WrongError{Mistakes: out, err: err}
}

// placed is a line of the check as a mistake of the setting it opens with.
func placed(line string) facts.Mistake {
	if _, rest, ok := strings.Cut(line, " frontmatter: "); ok {
		line = rest
	}

	if name, text, ok := strings.Cut(line, ": "); ok {
		if _, err := facts.Find(name, false); err == nil {
			return facts.Mistake{Setting: name, Step: -1, Text: text}
		}
	}

	return facts.Mistake{Step: -1, Text: line}
}

// A Tried is what a change would meet: what is wrong with it, what it asks
// first and what it would say once made.
type Tried struct {
	Mistakes facts.MistakesError
	Asks     []string
	Notes    []string
}

// Try runs the change up to the write and writes nothing. It takes no lock
// and needs no mark, so a save after it can still be refused for the file.
func Try(ctx context.Context, dir string, c Change) (Tried, error) {
	c.try, c.Mark, c.Yes = true, "", false

	out, err := Apply(ctx, dir, c)

	var (
		wrong *WrongError
		ask   *AskError
	)

	switch {
	case errors.As(err, &wrong):
		return Tried{Mistakes: wrong.Mistakes}, nil
	case errors.As(err, &ask):
		return Tried{Asks: ask.Words, Notes: ask.notes}, nil
	case err != nil && ctx.Err() != nil:
		return Tried{}, err
	case err != nil:
		//nolint:nilerr // why the save would be refused is what a try answers
		return Tried{Mistakes: facts.MistakesError{{Step: -1, Text: err.Error()}}}, nil
	}

	return Tried{Notes: out.Notes}, nil
}
