package api

import (
	"context"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"connectrpc.com/connect"

	f10v1 "github.com/amberpixels/f10/cli/gen/f10/v1"
	"github.com/amberpixels/f10/cli/gen/f10/v1/f10v1connect"
	"github.com/amberpixels/f10/cli/internal/daemon"
	"github.com/amberpixels/f10/cli/internal/gitx"
)

type dirSup struct {
	fakeSup

	watches, runs []string
}

func (s *dirSup) Status() daemon.Status {
	var st daemon.Status
	for _, d := range s.watches {
		st.Watches = append(st.Watches, daemon.Watch{Dir: d})
	}

	for _, d := range s.runs {
		st.Runs = append(st.Runs, daemon.Run{Dir: d})
	}

	return st
}

func gitIn(t *testing.T, dir string, args ...string) {
	t.Helper()

	cmd := exec.CommandContext(t.Context(), "git",
		append([]string{"-C", dir, "-c", "user.name=t", "-c", "user.email=t@example.com"}, args...)...)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
}

// checkout makes a repository at root/path, with a remote unless it is "".
func checkout(t *testing.T, root, path, remote string) string {
	t.Helper()

	dir := filepath.Join(root, path)
	if err := os.MkdirAll(dir, 0o750); err != nil {
		t.Fatal(err)
	}

	gitIn(t, dir, "init", "-q", "-b", "main")
	gitIn(t, dir, "commit", "-q", "--allow-empty", "-m", "first")

	if remote != "" {
		gitIn(t, dir, "remote", "add", "origin", remote)
	}

	return gitx.Resolved(dir)
}

func projectsOf(t *testing.T, sup Supervisor) f10v1connect.ProjectServiceClient {
	t.Helper()

	srv := httptest.NewServer(Handler(sup))
	t.Cleanup(srv.Close)

	return f10v1connect.NewProjectServiceClient(srv.Client(), srv.URL)
}

func resolve(
	ctx context.Context,
	c f10v1connect.ProjectServiceClient,
	want string,
) (*f10v1.ResolveProjectResponse, error) {
	res, err := c.ResolveProject(ctx, connect.NewRequest(&f10v1.ResolveProjectRequest{Project: want}))
	if err != nil {
		return nil, err
	}

	return res.Msg, nil
}

func TestResolveProject(t *testing.T) {
	t.Parallel()

	root, state := t.TempDir(), t.TempDir()
	acme := checkout(t, root, "a/widgets", "git@github.com:acme/widgets.git")
	opened := checkout(t, root, "o/gadgets", "https://github.com/acme/gadgets")
	local := checkout(t, root, "l/notes.app", "")

	// f10 names a worktree after its branch, with a slug or without one
	for branch, tree := range map[string]string{"FT-1/x": ".FT-1-x", "FT-12": ".FT-12", "fix/login": ".fix-login"} {
		gitIn(t, acme, "worktree", "add", "-q", "-b", branch, acme+tree)
	}

	sup := func() *dirSup {
		s := &dirSup{watches: []string{acme}, runs: []string{acme + ".FT-12"}}
		s.stateDir = state

		return s
	}
	c := projectsOf(t, sup())

	is := func(want, slug, dir string) {
		t.Helper()

		res, err := resolve(t.Context(), c, want)
		if p := res.GetProject(); err != nil || p.GetSlug() != slug || p.GetCheckout() != dir {
			t.Errorf("%s = %v, %v; want %s at %s", want, res, err, slug, dir)
		}
	}

	is("widgets", "widgets", acme)
	is("acme-widgets", "widgets", acme)
	is("github.com/acme/widgets", "widgets", acme)
	is(acme, "widgets", acme)
	is(acme+".FT-1-x", "widgets", acme)
	is(acme+".FT-12", "widgets", acme)
	is(acme+".fix-login", "widgets", acme)
	// finished, so its worktree is gone
	is(acme+".FT-9-gone", "widgets", acme)
	is(local+".fix-gone", "notes-app", local)

	if _, err := resolve(t.Context(), c, "gadgets"); connect.CodeOf(err) != connect.CodeNotFound {
		t.Errorf("a project never opened = %v, want NotFound", err)
	}

	is(opened, "gadgets", opened)

	// a daemon started later knows it, and still lists only what it works on
	c = projectsOf(t, sup())
	is("gadgets", "gadgets", opened)
	is("github.com/acme/gadgets", "gadgets", opened)

	list, err := c.ListProjects(t.Context(), connect.NewRequest(&f10v1.ListProjectsRequest{}))
	if err != nil || len(list.Msg.GetProjects()) != 1 || list.Msg.GetProjects()[0].GetCheckout() != acme {
		t.Errorf("listed %v, %v; want the watched one alone", list, err)
	}

	for _, want := range []string{"nothing", "github.com/north/widgets", root, filepath.Join(root, "gone"), "design"} {
		if _, err := resolve(t.Context(), c, want); connect.CodeOf(err) != connect.CodeNotFound {
			t.Errorf("%s = %v, want NotFound", want, err)
		}
	}

	if _, err := resolve(t.Context(), c, " "); connect.CodeOf(err) != connect.CodeInvalidArgument {
		t.Errorf("no name = %v, want InvalidArgument", err)
	}
}

func TestResolveProjectAsksBetweenSeveral(t *testing.T) {
	t.Parallel()

	root := t.TempDir()
	acme := checkout(t, root, "a/widgets", "git@github.com:acme/widgets.git")
	clone := checkout(t, root, "b/widgets", "git@github.com:acme/widgets.git")
	north := checkout(t, root, "n/widgets", "git@github.com:north/widgets.git")
	c := projectsOf(t, &dirSup{watches: []string{acme, clone, north}})

	for want, dirs := range map[string][]string{
		"widgets":                 {acme, clone, north},
		"acme-widgets":            {acme, clone},
		"github.com/acme/widgets": {acme, clone},
	} {
		res, err := resolve(t.Context(), c, want)

		var got []string
		for _, p := range res.GetChoices() {
			got = append(got, p.GetCheckout())

			// each choice's own name leads to it alone
			if one, err := resolve(
				t.Context(),
				c,
				p.GetSlug(),
			); err != nil ||
				one.GetProject().GetCheckout() != p.GetCheckout() {
				t.Errorf("%s = %v, %v; want %s", p.GetSlug(), one, err, p.GetCheckout())
			}
		}

		if err != nil || res.GetProject() != nil || !slices.Equal(got, dirs) {
			t.Errorf("%s = %v, %v; want the choices %v", want, res, err, dirs)
		}
	}

	if res, err := resolve(t.Context(), c, "north-widgets"); err != nil || res.GetProject().GetCheckout() != north {
		t.Errorf("north-widgets = %v, %v", res, err)
	}
}

// An address holds no worktree's path, so a task's run in a worktree has to
// be found through the main checkout a name resolves to.
func TestRunIsFoundThroughTheMainCheckout(t *testing.T) {
	root := t.TempDir()
	main := checkout(t, root, "widgets", "git@github.com:acme/widgets.git")
	tree := main + ".FT-12-x"
	gitIn(t, main, "worktree", "add", "-q", "-b", "FT-12/x", tree)

	srv := httptest.NewServer(Handler(&dirSup{watches: []string{main}}))
	t.Cleanup(srv.Close)

	c := f10v1connect.NewRunServiceClient(srv.Client(), srv.URL)
	from := func(dir string) string {
		res, err := c.GetRunStatus(
			t.Context(),
			connect.NewRequest(&f10v1.GetRunStatusRequest{Project: dir, Task: "FT-12"}),
		)
		if err != nil {
			t.Fatalf("from %s: %v", dir, err)
		}

		return res.Msg.GetRuns()[0].String()
	}

	if a, b := from(main), from(tree); a != b || !strings.Contains(a, "FT-12/x") {
		t.Errorf("from the main checkout %s\nfrom the worktree %s\nwant both on the task's branch", a, b)
	}
}
