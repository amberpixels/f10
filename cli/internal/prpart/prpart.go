// Package prpart is the rewrite that declares a request a part of its task,
// so the merge leaves the task open. It reads and writes text alone, and
// the host call around it is reviews.DeclarePart.
package prpart

import (
	"errors"

	"github.com/amberpixels/f10/cli/internal/forge"
	"github.com/amberpixels/f10/cli/internal/trace"
)

// ErrNoPlace is a body with nowhere to keep the declaration: no state
// block, on a tracker no closing keyword reaches.
var ErrNoPlace = errors.New(
	"the request's body has no state block to keep the declaration in, and no closing keyword to turn",
)

// Body is p's body with the declaration set or cleared. The state block
// holds it for every tracker. issue is the task's number where a merge
// closes it by keyword, "" elsewhere: its `Closes #n` then becomes
// `Part of #n`, and back. The checksum follows, so the rewrite never
// reads as a person's edit.
func Body(p forge.PR, issue string, part bool, left string) (string, error) {
	body, held, err := trace.Declare(p.Body, part, left)
	if err != nil {
		return "", err
	}

	turned := body
	if issue != "" {
		if part {
			turned = forge.KeepOpen(body, issue)
		} else {
			turned = forge.CloseAgain(body, issue)
		}
	}

	if !held && turned == body {
		return "", ErrNoPlace
	}

	return trace.Restamp(p.Title, p.Body, p.Title, turned)
}

// Declared reports p declaring a part, and its line on what is left.
func Declared(p forge.PR) (bool, string) {
	s, ok := trace.ParseState(p.Body)

	return ok && s.Part, s.Left
}

// Redraft is a body drafted again for p, whose closing keyword for issue
// is turned when p is declared a part. A fresh draft closes the task by
// default, and the declaration lives in the held body, not in the draft.
func Redraft(p forge.PR, body, issue string) string {
	if body == "" || issue == "" {
		return body
	}

	// with traces off there is no block, and the held body's own
	// `Part of #n` with no closing keyword is the declaration
	declared, _ := Declared(p)
	byBody := forge.KeepOpen(p.Body, issue) == p.Body && forge.CloseAgain(p.Body, issue) != p.Body

	if !declared && !byBody {
		return body
	}

	return forge.KeepOpen(body, issue)
}
