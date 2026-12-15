package taskwrite

import (
	"context"
	"errors"
	"io"
	"strings"

	"github.com/amberpixels/f10/cli/internal/ledger"
	"github.com/amberpixels/f10/cli/internal/ref"
	"github.com/amberpixels/f10/cli/internal/stack"
	"github.com/amberpixels/f10/cli/internal/target"
	"github.com/amberpixels/f10/cli/internal/tasksource"
)

// transientTitleMax is where a transient's title is cut, at a word.
const transientTitleMax = 72

// CreateTransient keeps text as a task on this machine and tells the
// tracker nothing. The body is the text as typed, and the title its first
// line, because no model turn writes one.
func CreateTransient(ctx context.Context, t *target.Target, text string) (ref.Ref, error) {
	text = strings.TrimSpace(text)
	if text == "" {
		return ref.Ref{}, errors.New("a transient task needs its text on stdin; nothing was created")
	}

	if t.Layout == nil || t.Layout.StorageRoot == "" {
		return ref.Ref{}, errors.New("no storage root here to keep a transient task in; nothing was created")
	}

	title := TransientTitle(text)

	r, _, err := tasksource.TransientSource(t).Create(ctx, io.Discard, tasksource.NewTask{
		Doc: "# " + title + "\n\n" + text + "\n", Transient: true,
	})
	if err != nil {
		return ref.Ref{}, err
	}

	stack.RememberRefsFor(ctx, t, ledger.TaskRef{ID: r.ID, Title: title})

	return r, nil
}

// TransientTitle is the first line of text with any heading marks dropped,
// cut at a word within transientTitleMax.
func TransientTitle(text string) string {
	line, _, _ := strings.Cut(strings.TrimSpace(text), "\n")
	line = strings.TrimSpace(strings.TrimLeft(strings.TrimSpace(line), "#"))

	if len([]rune(line)) <= transientTitleMax {
		return line
	}

	cut := string([]rune(line)[:transientTitleMax])
	if i := strings.LastIndexByte(cut, ' '); i > 0 {
		cut = cut[:i]
	}

	return strings.TrimRight(cut, " ,;:.-")
}
