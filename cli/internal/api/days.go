package api

import (
	"cmp"
	"context"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"connectrpc.com/connect"

	f10v1 "github.com/amberpixels/f10/cli/gen/f10/v1"
	"github.com/amberpixels/f10/cli/internal/asks"
	"github.com/amberpixels/f10/cli/internal/atlas"
	"github.com/amberpixels/f10/cli/internal/day"
	"github.com/amberpixels/f10/cli/internal/ledger"
	"github.com/amberpixels/f10/cli/internal/projects"
	"github.com/amberpixels/f10/cli/internal/scope"
)

// daysInputs is what a read of every project's Day is made from. A test
// swaps each part.
type daysInputs struct {
	now  time.Time
	zone string
	// events is the recent Day rows of every project, oldest first
	events func() ([]ledger.Event, error)
	asks   func() ([]asks.Ask, error)
	// roots is every checkout under F10_ROOTS; set is false with none declared
	roots func() (dirs []string, set bool, err error)
	// watched is the main checkouts the daemon watches
	watched []string
	// groups is the group names declared, and members reads the checkouts
	// and repository ids of some of them
	groups  func() []string
	members func(names []string) (dirs, ids []string, err error)
	// where reads a main checkout's place with git, for a project no Day row names
	where func(main string) ledger.Place
	// sources is a project's Day sources, built with no target
	sources func(place ledger.Place, main string) daySources
	// outline reads the atlas for the projects shown
	outline func(shown []atlas.Checkout) (entries map[string]atlas.Entry, edges []atlas.Edge, notes []string)
}

func (s *dayService) ListDays(
	ctx context.Context, req *connect.Request[f10v1.ListDaysRequest],
) (*connect.Response[f10v1.ListDaysResponse], error) {
	ctx, _ = withCaller(ctx, req, req.Msg.GetCaller())

	out, err := s.listDays(s.daysInputs(ctx), req.Msg.GetGroups())
	if err != nil {
		return nil, err
	}

	return connect.NewResponse(out), nil
}

func (s *dayService) daysInputs(ctx context.Context) daysInputs {
	now := time.Now()

	in := daysInputs{
		now:  now,
		zone: day.LocalZone(),
		events: func() ([]ledger.Event, error) {
			return ledger.ReadEvents(ctx, ledger.Path(ctx), ledger.Filter{
				Kinds: day.Kinds, Since: now.AddDate(0, 0, -dayCheckDays),
			})
		},
		asks: func() ([]asks.Ask, error) { return asks.OpenIn(asks.Dir(ctx), "") },
		roots: func() ([]string, bool, error) {
			if len(projects.Roots()) == 0 {
				return nil, false, nil
			}

			dirs, err := projects.All()

			return dirs, true, err
		},
		groups: func() []string {
			cfg, _, err := scope.ReadBoardConfig()
			if err != nil {
				return nil
			}

			return slices.Sorted(maps.Keys(cfg.Groups))
		},
		members: scope.GroupMembers,
		where:   func(main string) ledger.Place { return ledger.Where(ctx, main) },
		sources: func(place ledger.Place, main string) daySources { return s.sourcesOf(ctx, place, main, nil) },
		outline: func(shown []atlas.Checkout) (map[string]atlas.Entry, []atlas.Edge, []string) {
			return outline(ctx, shown)
		},
	}

	for _, w := range s.sup.Status().Watches {
		in.watched = append(in.watched, w.Dir)
	}

	return in
}

// outline reads ~/.f10/atlas.md for the shown projects. A file that does
// not read costs the roles and the links, never the Days.
func outline(ctx context.Context, shown []atlas.Checkout) (map[string]atlas.Entry, []atlas.Edge, []string) {
	var decl atlas.Declared

	path, err := scope.ReadUserConfig(atlas.DeclaredFile, &decl)
	if err != nil {
		return nil, nil, []string{"the atlas did not read, so roles and links are left out: " + err.Error()}
	}

	// nil roots: a key matching nothing in this short scope is no typo
	entries, err := atlas.Resolve(ctx, decl, shown, nil)
	if err != nil {
		return nil, nil, []string{fmt.Sprintf("%s did not read, so roles and links are left out: %v", path, err)}
	}

	edges, warnings := atlas.Outline(entries, shown)

	return entries, edges, warnings
}

// physical is dir with its symlinks resolved, since a Day row holds the path
// git prints while F10_ROOTS is often a directory of links.
func physical(dir string) string {
	if p, err := filepath.EvalSymlinks(dir); err == nil {
		return p
	}

	return filepath.Clean(dir)
}

// dayCandidate is a project the saved data names: by a recent Day row, an
// open ask, or both.
type dayCandidate struct {
	place ledger.Place
	main  string
	asks  []asks.Ask
}

// candidates is the projects with a recent Day row or an open ask, found
// with no walk of the checkouts on disk.
func candidates(in daysInputs) ([]*dayCandidate, error) {
	events, err := in.events()
	if err != nil {
		return nil, connect.NewError(connect.CodeUnavailable, err)
	}

	byMain := map[string]*dayCandidate{}

	var out []*dayCandidate

	for _, e := range events {
		if e.Project == "" || e.Checkout == "" {
			continue
		}

		// a project cloned twice has a Day per id, read from the newest row's checkout
		k := physical(e.Checkout)
		if c := byMain[k]; c != nil {
			c.place.Project, c.place.ProjectLocal = e.Project, e.ProjectLocal

			continue
		}

		c := &dayCandidate{
			place: ledger.Place{Project: e.Project, ProjectLocal: e.ProjectLocal, Checkout: e.Checkout},
			main:  e.Checkout,
		}
		byMain[k] = c
		out = append(out, c)
	}

	open, err := in.asks()
	if err != nil {
		return nil, connect.NewError(connect.CodeUnavailable, err)
	}

	for _, a := range open {
		if a.Main == "" {
			continue
		}

		k := physical(a.Main)

		c := byMain[k]
		if c == nil {
			// no Day row names this project, so its id is asked of git, once
			c = &dayCandidate{place: in.where(a.Main), main: a.Main}
			if c.place.Project == "" {
				continue
			}

			byMain[k] = c
			out = append(out, c)
		}

		c.asks = append(c.asks, a)
	}

	return out, nil
}

// inScope keeps the candidates the scope names: a group's members, else the
// checkouts under F10_ROOTS and the watched ones, else every one.
func inScope(in daysInputs, all []*dayCandidate, groups []string) ([]*dayCandidate, error) {
	dirs, ids := in.watched, []string(nil)

	if len(groups) > 0 {
		var err error
		if dirs, ids, err = in.members(groups); err != nil {
			return nil, invalid(err.Error())
		}
	} else {
		roots, set, err := in.roots()
		if err != nil {
			return nil, invalid(err.Error())
		}

		// with no roots declared the ledger is the scope: it is this machine's own
		if !set {
			return all, nil
		}

		dirs = append(slices.Clone(dirs), roots...)
	}

	keep := map[string]bool{}
	for _, d := range dirs {
		keep[physical(d)] = true
	}

	var out []*dayCandidate

	for _, c := range all {
		if keep[physical(c.main)] || slices.Contains(ids, c.place.Project) {
			out = append(out, c)
		}
	}

	return out, nil
}

//nolint:funlen // one answer, assembled in the order the page reads it
func (s *dayService) listDays(in daysInputs, groups []string) (*f10v1.ListDaysResponse, error) {
	all, err := candidates(in)
	if err != nil {
		return nil, err
	}

	kept, err := inScope(in, all, groups)
	if err != nil {
		return nil, err
	}

	today := in.now.Format(time.DateOnly)
	out := &f10v1.ListDaysResponse{Date: today, Zone: in.zone, Groups: in.groups()}

	var shown []atlas.Checkout

	for _, c := range kept {
		name := filepath.Base(c.main)

		d, err := s.day(in.sources(c.place, c.main), today)
		if err != nil {
			out.Notes = append(out.Notes, fmt.Sprintf("%s: its Day did not read: %v", name, err))

			continue
		}

		if !d.GetSaved() && len(d.GetTasks())+len(d.GetMoved())+len(c.asks) == 0 {
			continue
		}

		p := &f10v1.ProjectDay{Id: c.place.Project, Name: name, Checkout: c.main, Day: d}

		for _, a := range c.asks {
			p.Asks = append(p.Asks, &f10v1.DayAsk{Id: a.Key(), Task: a.Task, Text: a.Text})
		}

		if _, err := os.Stat(c.main); err != nil {
			p.Error = "its checkout at " + c.main + " is gone"
		} else {
			shown = append(shown, atlas.Checkout{
				Main: c.main, Name: name, ID: c.place.Project, Local: c.place.ProjectLocal,
			})
		}

		out.Projects = append(out.Projects, p)
	}

	// what needs the person first: an open ask, then a next task
	rank := func(p *f10v1.ProjectDay) int {
		switch {
		case len(p.GetAsks()) > 0:
			return 0
		case p.GetDay().GetNext() != "":
			return 1
		default:
			return 2
		}
	}

	slices.SortStableFunc(out.GetProjects(), func(a, b *f10v1.ProjectDay) int {
		return cmp.Or(cmp.Compare(rank(a), rank(b)), strings.Compare(a.GetName(), b.GetName()),
			strings.Compare(a.GetId(), b.GetId()))
	})

	entries, edges, notes := in.outline(shown)
	out.Notes = append(out.Notes, notes...)

	// an edge names a node, and a local project's node is not its id
	idOf := map[string]string{}
	for _, c := range shown {
		idOf[c.NodeID()] = c.ID
	}

	for _, p := range out.GetProjects() {
		if e, ok := entries[p.GetCheckout()]; ok {
			p.Role, p.Status = e.Role, e.Status
		}
	}

	for _, e := range edges {
		out.Links = append(out.Links, &f10v1.ProjectLink{
			From: idOf[e.From], To: idOf[e.To], Relation: linkWord(e),
		})
	}

	return out, nil
}

// linkWord is an edge in a word: the relation declared, else dev or depends.
func linkWord(e atlas.Edge) string {
	switch {
	case e.Relation != "":
		return e.Relation
	case e.Dev:
		return "dev"
	default:
		return "depends"
	}
}
