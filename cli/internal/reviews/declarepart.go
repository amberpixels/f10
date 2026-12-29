package reviews

import (
	"context"
	"errors"
	"fmt"
	"strconv"

	"github.com/amberpixels/f10/cli/internal/forge"
	"github.com/amberpixels/f10/cli/internal/hostops"
	"github.com/amberpixels/f10/cli/internal/prpart"
	"github.com/amberpixels/f10/cli/internal/target"
)

// ErrPartNotOpen is a request already merged or closed: the rule reads what
// was declared before the merge, so nothing is written after it.
var ErrPartNotOpen = errors.New("the request is not open")

// DeclarePart sets or clears the declaration on the open request of subject,
// a request number, a task id or "" for the checkout's branch. It returns
// the request as it stood before the write.
func DeclarePart(ctx context.Context, t *target.Target, subject string, part bool, left string) (forge.PR, error) {
	s, err := ResolvePRSubject(ctx, t, subject)
	if err != nil {
		return forge.PR{}, err
	}

	if s.LookupErr != nil {
		return forge.PR{}, s.LookupErr
	}

	if s.Number == 0 {
		return forge.PR{}, fmt.Errorf("no open PR for %s", s.Branch)
	}

	h, err := hostops.HostOf(t)
	if err != nil {
		return forge.PR{}, err
	}

	p, err := h.PR(ctx, strconv.Itoa(s.Number))
	if err != nil {
		return forge.PR{}, err
	}

	if p.Status != forge.Open {
		return p, fmt.Errorf("%w: %s is %s, so nothing is written", ErrPartNotOpen, p.URL, p.Status)
	}

	issue := ""
	if s.Task != nil && t.HostCloses() {
		issue = s.Task.Head().Number
	}

	body, err := prpart.Body(p, issue, part, left)
	if err != nil {
		return p, err
	}

	if body == p.Body {
		return p, nil
	}

	return p, h.EditPull(ctx, strconv.Itoa(p.Number), "", body)
}
