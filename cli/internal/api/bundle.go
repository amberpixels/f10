package api

import (
	"cmp"
	"context"
	"errors"
	"strings"
	"time"

	"connectrpc.com/connect"

	f10v1 "github.com/amberpixels/f10/cli/gen/f10/v1"
	"github.com/amberpixels/f10/cli/internal/board"
	"github.com/amberpixels/f10/cli/internal/bundle"
	"github.com/amberpixels/f10/cli/internal/gitx"
	"github.com/amberpixels/f10/cli/internal/hostops"
	"github.com/amberpixels/f10/cli/internal/ledger"
	"github.com/amberpixels/f10/cli/internal/scope"
	"github.com/amberpixels/f10/cli/internal/stack"
	"github.com/amberpixels/f10/cli/internal/target"
)

// bundleService changes a bundle's members and who has to accept each
// task. Both writes go through internal/bundle, as the board, the request's
// text and finish read them there.
type bundleService struct {
	sup Supervisor
}

// bundleBranch is the branch whose record holds the bundle of lead, or of
// the caller's own checkout when lead is empty.
func bundleBranch(ctx context.Context, t *target.Target, main, lead string) (string, error) {
	if lead = strings.TrimSpace(lead); lead == "" {
		branch := gitx.CurrentBranch(ctx, t.Dir)
		if branch == "" {
			return "", invalid("no branch is checked out here: name the bundle's lead")
		}

		return branch, nil
	}

	r, err := t.Reference(ctx, lead)
	if err != nil {
		return "", invalid(err.Error())
	}

	branch, err := bundle.BranchOf(ctx, main, t.Effective.IDPrefix, r.Head().ID)
	if err != nil {
		return "", err
	}

	if branch == "" {
		return "", invalid(r.Head().ID + " has no branch on this machine: a bundle is recorded on its branch")
	}

	return branch, nil
}

func (s *bundleService) EditBundle(
	ctx context.Context, req *connect.Request[f10v1.EditBundleRequest],
) (*connect.Response[f10v1.EditBundleResponse], error) {
	m := req.Msg
	ctx, c := withCaller(ctx, req, m.GetCaller())

	t, err := callerTarget(ctx, s.sup, m.GetProject(), c, "bundle")
	if err != nil {
		return nil, err
	}

	main, prefix := cmp.Or(t.Layout.MainRoot, t.Layout.CheckoutRoot), t.Effective.IDPrefix

	branch, err := bundleBranch(ctx, t, main, m.GetLead())
	if err != nil {
		return nil, err
	}

	// the host and the default branch, for what merged into the branch
	host := func() (hostops.Host, string, error) {
		h, err := hostops.HostOf(t)
		if err != nil {
			return h, "", err
		}

		def, err := stack.LocalDefault(ctx, main)

		return h.In(main), def, err
	}

	out := &f10v1.EditBundleResponse{}

	switch change := m.GetChange().(type) {
	case *f10v1.EditBundleRequest_Add:
		r, rerr := t.Reference(ctx, change.Add)
		if rerr != nil {
			return nil, invalid(rerr.Error())
		}

		out.Members, err = bundle.Add(ctx, main, prefix, branch, r.ID)
	case *f10v1.EditBundleRequest_Remove:
		r, rerr := t.Reference(ctx, change.Remove)
		if rerr != nil {
			return nil, invalid(rerr.Error())
		}

		// with no host to ask, the record alone decides
		var merged []string
		if h, def, herr := host(); herr == nil {
			merged, _, _ = bundle.Absorbed(ctx, h.Host, prefix, def, branch)
		}

		out.Members, err = bundle.Remove(ctx, main, prefix, branch, r.ID, merged)
	case *f10v1.EditBundleRequest_Sync:
		h, def, herr := host()
		if herr != nil {
			return nil, herr
		}

		out.Members, out.Added, err = bundle.Sync(ctx, h.Host, main, prefix, def, branch)
	default:
		// no change reads the bundle as recorded
		out.Members, err = bundle.Members(ctx, main, prefix, branch)
	}

	if err != nil {
		return nil, invalid(err.Error())
	}

	// the members' bars and sign-offs, as the saved board holds them
	if cfg, _, cerr := scope.ReadBoardConfig(); cerr == nil {
		saved, _ := board.Saved(ctx, t, time.Now(), board.People(cfg.People))

		for _, r := range saved.Rows {
			if strings.EqualFold(r.Key, out.GetMembers()[0]) {
				out.Bundle = bundleOf(r, ledger.Where(ctx, main).Project, memberRef)
			}
		}
	}

	return connect.NewResponse(out), nil
}

func (s *bundleService) SignOff(
	ctx context.Context, req *connect.Request[f10v1.SignOffRequest],
) (*connect.Response[f10v1.SignOffResponse], error) {
	m := req.Msg
	ctx, c := withCaller(ctx, req, m.GetCaller())

	t, err := callerTarget(ctx, s.sup, m.GetProject(), c, "bundle")
	if err != nil {
		return nil, err
	}

	r, err := t.Reference(ctx, m.GetTask())
	if err != nil {
		return nil, invalid(err.Error())
	}

	main := cmp.Or(t.Layout.MainRoot, t.Layout.CheckoutRoot)
	place := ledger.Where(ctx, main)

	// who recorded it: the machine's git user, since the API knows no other name
	by, _ := gitx.Config(ctx, main, "user.name")

	var e ledger.Event

	switch change := m.GetChange().(type) {
	case *f10v1.SignOffRequest_Needs:
		e, err = bundle.Needs(r.ID, change.Needs, by)
	case *f10v1.SignOffRequest_Given:
		all, rerr := bundle.ReadSignOffs(ctx, ledger.Path(ctx), place.Project)
		if rerr != nil {
			return nil, rerr
		}

		if _, named := all[bundle.Key(r.ID)]; !named {
			return nil, invalid("nobody has to accept " + r.ID + ": name the person first")
		}

		e, err = bundle.Given(r.ID, change.Given, by)
	default:
		err = errors.New("a sign-off names the person or says whether they accepted: neither was given")
	}

	if err != nil {
		return nil, invalid(err.Error())
	}

	e.Project, e.ProjectLocal, e.Checkout = place.Project, place.ProjectLocal, place.Checkout
	ledger.Record(ctx, e)

	out := &f10v1.TaskRef{Id: r.ID}
	if known, ok := ledger.LookupRefs(ctx, place.Project, []string{r.ID})[r.ID]; ok {
		out = &f10v1.TaskRef{Id: known.ID, Title: known.Title, Url: known.URL, ApiUrl: known.APIURL}
	}

	return connect.NewResponse(&f10v1.SignOffResponse{Task: out}), nil
}
