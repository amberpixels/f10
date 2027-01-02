package api

import (
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"connectrpc.com/connect"

	f10v1 "github.com/amberpixels/f10/cli/gen/f10/v1"
	"github.com/amberpixels/f10/cli/gen/f10/v1/f10v1connect"
	"github.com/amberpixels/f10/cli/internal/dashboard"
)

// dashboardProject is a checkout with a project.md and dashboard files, and
// a client of the project service over it.
func dashboardProject(
	t *testing.T,
	frontmatter string,
	files map[string]string,
) (f10v1connect.ProjectServiceClient, string) {
	t.Helper()

	dir := t.TempDir()
	instructions := filepath.Join(dir, ".f10", "instructions")
	write(t, filepath.Join(instructions, "project.md"), "---\n"+frontmatter+"---\n# demo\n")

	for name, body := range files {
		write(t, filepath.Join(instructions, dashboard.Dir, filepath.FromSlash(name)), body)
	}

	srv := httptest.NewServer(Handler(&projSup{}))
	t.Cleanup(srv.Close)

	return f10v1connect.NewProjectServiceClient(srv.Client(), srv.URL), dir
}

// A project that declares nothing gets every page with its default blocks.
func TestGetDashboardUndeclared(t *testing.T) {
	t.Parallel()

	client, dir := dashboardProject(t, "", nil)

	res, err := client.GetDashboard(t.Context(), connect.NewRequest(&f10v1.GetDashboardRequest{Project: dir}))
	if err != nil {
		t.Fatal(err)
	}

	d := res.Msg.GetDashboard()
	if len(d.GetProblems()) != 0 || d.GetTheme().GetLogo() != "" || len(d.GetTheme().GetColors()) != 0 {
		t.Errorf("dashboard = %v", d)
	}

	var pages []string
	for _, p := range d.GetPages() {
		pages = append(pages, p.GetName()+":"+strings.Join(p.GetBlocks(), ",")+":"+p.GetTemplate())
	}

	if strings.Join(pages, " ") != "home:mine,others: now:timeline,cards,moved,candidates,apps,finished:" {
		t.Errorf("pages = %v", pages)
	}
}

// A full declaration is served, and a wrong value is a problem in the
// response beside the rest, never a failed call.
func TestGetDashboardDeclared(t *testing.T) {
	t.Parallel()

	client, dir := dashboardProject(t,
		"web:\n  theme:\n    colors: {accent: \"#0055aa\", ok: \"green; x\"}\n    dark: {accent: \"#66aaff\"}\n"+
			"    fonts: {body: fonts/body.woff2}\n    logo: logo.svg\n"+
			"  pages:\n    day:\n      blocks: [cards, runs]\n      template: day.html\n    home:\n      blocks: [runs, mine]\n",
		map[string]string{"logo.svg": "<svg/>", "fonts/body.woff2": "font", "day.html": "<p>day</p>"})

	res, err := client.GetDashboard(t.Context(), connect.NewRequest(&f10v1.GetDashboardRequest{Project: dir}))
	if err != nil {
		t.Fatal(err)
	}

	d := res.Msg.GetDashboard()
	theme := d.GetTheme()

	if theme.GetColors()["accent"] != "#0055aa" || theme.GetDark()["accent"] != "#66aaff" ||
		theme.GetFonts()["body"] != "fonts/body.woff2" || theme.GetLogo() != "logo.svg" {
		t.Errorf("theme = %v", theme)
	}

	// the runs block is gone: a layout that names it still loads, draws
	// the rest, and is told so once per page
	if _, kept := theme.GetColors()["ok"]; kept || len(d.GetProblems()) != 3 ||
		!strings.Contains(d.GetProblems()[0], "web.theme.colors.ok") ||
		!strings.Contains(d.GetProblems()[1], `web.pages.home.blocks: the "runs" block is gone`) ||
		!strings.Contains(d.GetProblems()[2], `web.pages.now.blocks: the "runs" block is gone`) {
		t.Errorf("problems %q, colors %v", d.GetProblems(), theme.GetColors())
	}

	home, day := d.GetPages()[0], d.GetPages()[1]
	if !slices.Equal(home.GetBlocks(), []string{"mine"}) ||
		!slices.Equal(day.GetBlocks(), []string{"cards"}) ||
		slices.Contains(home.GetCatalog(), "runs") ||
		day.GetTemplate() != "day.html" ||
		!slices.Contains(day.GetCatalog(), "timeline") || !home.GetDeclared() || !day.GetDeclared() {
		t.Errorf("pages = %v", d.GetPages())
	}
}

// A file is served by its name inside the web directory, and nothing
// outside it, linked out of it, too large or of another kind is.
func TestGetDashboardFile(t *testing.T) {
	t.Parallel()

	client, dir := dashboardProject(t, "", map[string]string{
		"day.html":     "<p>day</p>",
		"lib/chart.js": "var chart",
		"notes.txt":    "private",
		"huge.js":      strings.Repeat("x", dashboard.MaxFile+1),
	})
	write(t, filepath.Join(dir, "secret.js"), "outside")

	inside := filepath.Join(dir, ".f10", "instructions", dashboard.Dir)
	if err := os.Symlink(filepath.Join(dir, "secret.js"), filepath.Join(inside, "link.js")); err != nil {
		t.Fatal(err)
	}

	get := func(name string) (*f10v1.GetDashboardFileResponse, error) {
		res, err := client.GetDashboardFile(t.Context(),
			connect.NewRequest(&f10v1.GetDashboardFileRequest{Project: dir, Name: name}))
		if err != nil {
			return nil, err
		}

		return res.Msg, nil
	}

	if f, err := get("lib/chart.js"); err != nil || string(f.GetContent()) != "var chart" ||
		!strings.HasPrefix(f.GetContentType(), "text/javascript") {
		t.Errorf("lib/chart.js = %v, %v", f, err)
	}

	if f, err := get("./lib/../day.html"); err != nil || f.GetName() != "day.html" {
		t.Errorf("a name that stays inside = %v, %v", f, err)
	}

	for name, code := range map[string]connect.Code{
		"gone.js":                       connect.CodeNotFound,
		"":                              connect.CodeInvalidArgument,
		"../../../secret.js":            connect.CodeInvalidArgument,
		filepath.Join(dir, "secret.js"): connect.CodeInvalidArgument,
		"link.js":                       connect.CodeInvalidArgument,
		"huge.js":                       connect.CodeInvalidArgument,
		"notes.txt":                     connect.CodeInvalidArgument,
		"../project.md":                 connect.CodeInvalidArgument,
	} {
		if f, err := get(name); connect.CodeOf(err) != code {
			t.Errorf("%q = %v, %v, want %v", name, f, err, code)
		}
	}
}
