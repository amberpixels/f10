package api

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"

	"connectrpc.com/connect"

	f10v1 "github.com/amberpixels/f10/cli/gen/f10/v1"
	"github.com/amberpixels/f10/cli/internal/dashboard"
	"github.com/amberpixels/f10/cli/internal/facts"
)

// projectDashboard is how a project draws f10 web, read from the layers of its
// main checkout: the checkout every page of f10 web names. A
// worktree's own web directory is not read.
func projectDashboard(ctx context.Context, sup Supervisor, project string) (*dashboard.Resolved, error) {
	t, err := projectTarget(ctx, sup, project, "web")
	if err != nil {
		return nil, err
	}

	return dashboard.Resolve(t.Effective.Dashboard, facts.DashboardDirs(t.Layout)), nil
}

// GetDashboard never fails on a declared value: a wrong one is a problem
// in the response, so a typo in a colour cannot take f10 web down.
func (s *projectService) GetDashboard(
	ctx context.Context,
	req *connect.Request[f10v1.GetDashboardRequest],
) (*connect.Response[f10v1.GetDashboardResponse], error) {
	d, err := projectDashboard(ctx, s.sup, req.Msg.GetProject())
	if err != nil {
		return nil, err
	}

	return connect.NewResponse(&f10v1.GetDashboardResponse{Dashboard: dashboardMessage(d)}), nil
}

func dashboardMessage(d *dashboard.Resolved) *f10v1.Dashboard {
	out := &f10v1.Dashboard{
		Theme:    &f10v1.DashboardTheme{Colors: d.Colors, Dark: d.Dark, Fonts: d.Fonts, Logo: d.Logo},
		Problems: d.Problems,
	}

	for _, p := range d.Pages {
		out.Pages = append(out.Pages, &f10v1.DashboardPage{
			Name: p.Name, Blocks: p.Blocks, Catalog: p.Catalog, Template: p.Template, Declared: p.Declared,
		})
	}

	return out
}

// GetDashboardFile serves a file by its name inside the project's web
// directory, never by a path: the name is resolved under the same rules as
// a declared file.
func (s *projectService) GetDashboardFile(
	ctx context.Context,
	req *connect.Request[f10v1.GetDashboardFileRequest],
) (*connect.Response[f10v1.GetDashboardFileResponse], error) {
	d, err := projectDashboard(ctx, s.sup, req.Msg.GetProject())
	if err != nil {
		return nil, err
	}

	f, err := d.File(req.Msg.GetName())

	switch {
	case errors.Is(err, fs.ErrNotExist):
		return nil, connect.NewError(connect.CodeNotFound,
			fmt.Errorf("the project's web directory has no file named %q", req.Msg.GetName()))
	case err != nil:
		return nil, invalid(err.Error())
	}

	content, err := os.ReadFile(f.Path)
	if err != nil {
		return nil, connect.NewError(connect.CodeNotFound,
			fmt.Errorf("the project's web directory has no file named %q", req.Msg.GetName()))
	}

	return connect.NewResponse(
		&f10v1.GetDashboardFileResponse{Name: f.Name, ContentType: f.Type, Content: content},
	), nil
}
