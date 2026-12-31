package api

import (
	"cmp"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"connectrpc.com/connect"

	f10v1 "github.com/amberpixels/f10/cli/gen/f10/v1"
	"github.com/amberpixels/f10/cli/internal/fsx"
	"github.com/amberpixels/f10/cli/internal/gitx"
	"github.com/amberpixels/f10/cli/internal/projectname"
	"github.com/amberpixels/f10/cli/internal/storage"
	"github.com/amberpixels/f10/cli/internal/target"
)

type projectService struct {
	sup   Supervisor
	watch *settingsWatch
	names *projectname.Store
}

// ListProjects is every project the daemon watches or runs a drive in, once
// each by main checkout, since a drive's checkout is often a worktree of a
// watched one.
func (s *projectService) ListProjects(
	ctx context.Context,
	_ *connect.Request[f10v1.ListProjectsRequest],
) (*connect.Response[f10v1.ListProjectsResponse], error) {
	known := s.known(ctx)
	name := s.naming(known.projects)

	out := make([]*f10v1.KnownProject, 0, len(known.projects))
	for _, p := range known.projects {
		out = append(out, name(p, known.watched[p.Dir]))
	}

	slices.SortFunc(out, func(a, b *f10v1.KnownProject) int {
		return cmp.Or(cmp.Compare(a.GetId(), b.GetId()), cmp.Compare(a.GetCheckout(), b.GetCheckout()))
	})

	return connect.NewResponse(&f10v1.ListProjectsResponse{Projects: out}), nil
}

// ResolveProject answers with the main checkout, whichever way the request
// names it, so a page asks once and names that checkout from then on.
func (s *projectService) ResolveProject(
	ctx context.Context,
	req *connect.Request[f10v1.ResolveProjectRequest],
) (*connect.Response[f10v1.ResolveProjectResponse], error) {
	want := strings.TrimSpace(req.Msg.GetProject())
	if want == "" {
		return nil, invalid("the request names no project: pass its name, its id or a path in it")
	}

	known := s.known(ctx)

	found, err := s.find(ctx, known, want)
	if err != nil {
		return nil, err
	}

	name := s.naming(append(slices.Clone(known.projects), found...))

	out := make([]*f10v1.KnownProject, len(found))
	for i, p := range found {
		out[i] = name(p, known.watched[p.Dir])
	}

	if len(out) > 1 {
		return connect.NewResponse(&f10v1.ResolveProjectResponse{Choices: out}), nil
	}

	return connect.NewResponse(&f10v1.ResolveProjectResponse{Project: out[0]}), nil
}

// find is the projects want fits, at least one of them when err is nil.
func (s *projectService) find(ctx context.Context, known knownProjects, want string) ([]projectname.Project, error) {
	if !filepath.IsAbs(want) {
		// every project counts here, not only the listed ones: a link may name
		// one that was opened once and never watched
		all, _ := s.names.With(known.projects...)

		found := projectname.Match(all, homeDir(), want)
		if strings.Contains(want, "/") {
			found = slices.DeleteFunc(all, func(p projectname.Project) bool { return p.ID != want })
		}

		if len(found) > 0 {
			return found, nil
		}

		// what no known project goes by may still be a checkout under F10_ROOTS
		dir, err := projectDir(ctx, s.sup, want)
		if err != nil {
			return nil, connect.NewError(connect.CodeNotFound, err)
		}

		want = dir
	}

	dir := mainCheckout(ctx, want, known.watched)
	if dir == "" {
		return nil, connect.NewError(connect.CodeNotFound, fmt.Errorf("no project is at %s", want))
	}

	return []projectname.Project{projectAt(ctx, dir)}, nil
}

// naming keeps ps and returns what writes one of them for a reply. A list
// that cannot be kept still gives names, good until the daemon restarts.
func (s *projectService) naming(ps []projectname.Project) func(projectname.Project, bool) *f10v1.KnownProject {
	all, _ := s.names.With(ps...)
	names := projectname.Names(all, homeDir())

	return func(p projectname.Project, watched bool) *f10v1.KnownProject {
		return &f10v1.KnownProject{
			Id: p.ID, Name: filepath.Base(p.ID), Watched: watched, Slug: names[p.Dir], Checkout: p.Dir,
		}
	}
}

// knownProjects are the projects the daemon works on, and which of them it
// watches. Every one of them has an entry in watched.
type knownProjects struct {
	projects []projectname.Project
	watched  map[string]bool
}

func (s *projectService) known(ctx context.Context) knownProjects {
	st := s.sup.Status()
	k := knownProjects{watched: map[string]bool{}}

	add := func(dir string, watched bool) {
		main := cmp.Or(mainCheckout(ctx, dir, k.watched), dir)
		if _, seen := k.watched[main]; !seen {
			k.projects = append(k.projects, projectAt(ctx, main))
		}

		k.watched[main] = k.watched[main] || watched
	}

	watched := map[string]bool{}
	for _, w := range st.Watches {
		watched[w.Dir] = true
	}

	// the same checkouts projectDir resolves, watched ones first
	for _, dir := range knownDirs(st) {
		add(dir, watched[dir])
	}

	return k
}

func projectAt(ctx context.Context, dir string) projectname.Project {
	return projectname.Project{ID: cmp.Or(target.ProjectOf(ctx, dir), dir), Dir: dir}
}

// mainCheckout is the main checkout path is in, "" when it is in no project.
// A finished task's worktree is gone, so its main checkout is read off its
// name, <main>.<branch>. A dot in it may be the main checkout's own, so the
// longest part that is a project counts.
func mainCheckout(ctx context.Context, path string, known map[string]bool) string {
	path = filepath.Clean(path)

	if fsx.IsDir(path) {
		if wts, err := gitx.Worktrees(ctx, path); err == nil && len(wts) > 0 {
			return gitx.Resolved(wts[0].Path)
		}

		if fsx.IsDir(storage.InRepo(path).Path()) {
			return gitx.Resolved(path)
		}

		return ""
	}

	dir, base := filepath.Split(path)

	for {
		if at := dir + base; known[at] {
			return at
		} else if fsx.Exists(filepath.Join(at, ".git")) {
			return gitx.Resolved(at)
		}

		i := strings.LastIndex(base, ".")
		if i <= 0 {
			return ""
		}

		base = base[:i]
	}
}

// homeDir is the user's home folder, "" when it is not known.
func homeDir() string {
	home, _ := os.UserHomeDir()

	return home
}
