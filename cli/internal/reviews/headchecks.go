package reviews

import (
	"context"
	"fmt"
	"strconv"

	"github.com/amberpixels/f10/cli/internal/branchmeta"
	"github.com/amberpixels/f10/cli/internal/forge"
	"github.com/amberpixels/f10/cli/internal/hostops"
	"github.com/amberpixels/f10/cli/internal/stack"
	"github.com/amberpixels/f10/cli/internal/target"
)

// A HeadRead is a request's head checks and what pr checks acts on after
// the read: the host, the request, and where the branch's record lives.
type HeadRead struct {
	Host         hostops.Host
	PR           forge.PR
	Checks       forge.HeadChecks
	Main, Branch string
	// Local is a branch here: a request read from elsewhere keeps no record
	Local bool
}

// ReadHead asks the host for the checks on the head of the request token
// names, "" for the current branch's. A result belongs to one head, so no
// copy is kept. A green read ends the branch's red spell.
func ReadHead(ctx context.Context, t *target.Target, token string) (HeadRead, error) {
	s, err := ResolvePRSubject(ctx, t, token)
	if err != nil {
		return HeadRead{}, err
	}

	if s.LookupErr != nil {
		return HeadRead{}, s.LookupErr
	}

	if s.Number == 0 {
		return HeadRead{}, fmt.Errorf("no open PR for %s", s.Branch)
	}

	h, err := hostops.HostOf(t)
	if err != nil {
		return HeadRead{}, err
	}

	p, err := h.PR(ctx, strconv.Itoa(s.Number))
	if err != nil {
		return HeadRead{}, err
	}

	hc, err := h.HeadChecks(ctx, p)
	if err != nil {
		return HeadRead{}, err
	}

	r := HeadRead{Host: h, PR: p, Checks: hc, Main: s.Main, Branch: s.Branch}
	r.Local = stack.RefSHA(ctx, s.Main, "refs/heads/"+s.Branch) != ""

	if r.Local {
		if err := branchmeta.ClearOnGreen(ctx, s.Main, s.Branch, hc.State == forge.Green); err != nil {
			return HeadRead{}, err
		}
	}

	return r, nil
}

// ReadHeadChecks is the checks on the current branch's open request.
func ReadHeadChecks(ctx context.Context, t *target.Target) (forge.HeadChecks, error) {
	r, err := ReadHead(ctx, t, "")

	return r.Checks, err
}
