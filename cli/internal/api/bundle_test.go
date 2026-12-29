package api

import (
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"connectrpc.com/connect"

	f10v1 "github.com/amberpixels/f10/cli/gen/f10/v1"
	"github.com/amberpixels/f10/cli/gen/f10/v1/f10v1connect"
	"github.com/amberpixels/f10/cli/internal/bundle"
	"github.com/amberpixels/f10/cli/internal/gitx/gitxtest"
	"github.com/amberpixels/f10/cli/internal/ledger"
)

// The bundle's two calls over the wire, on a real checkout: a task is
// added to a lead's bundle and taken out, each once, and a sign-off is
// named, given and withdrawn in the ledger.
func TestBundleServiceOverTheWire(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "widgets")
	repo := gitxtest.Init(t, dir, "main")
	write(t, filepath.Join(dir, ".f10", "instructions", "project.md"),
		"---\ntracker:\n  kind: github\n  id: FT-###\n---\n# demo\n")
	repo.Commit("2026-12-28T10:00:00", "a.txt", "a", "first")
	repo.Git("branch", "FT-1/slug")
	repo.Git("config", "branch.FT-1/slug.f10-task", "FT-1")
	repo.Git("config", "branch.FT-1/slug.f10-tasks", "FT-2")

	srv := httptest.NewServer(Handler(&fakeSup{}))
	t.Cleanup(srv.Close)

	c := f10v1connect.NewBundleServiceClient(srv.Client(), srv.URL)

	edit := func(req *f10v1.EditBundleRequest) (string, error) {
		req.Project, req.Lead = dir, "FT-2"

		res, err := c.EditBundle(t.Context(), connect.NewRequest(req))
		if err != nil {
			return "", err
		}

		return strings.Join(res.Msg.GetMembers(), " "), nil
	}

	for _, step := range []struct {
		name string
		req  *f10v1.EditBundleRequest
		want string
	}{
		{"read", &f10v1.EditBundleRequest{}, "FT-1 FT-2"},
		{"add", &f10v1.EditBundleRequest{Change: &f10v1.EditBundleRequest_Add{Add: "FT-3"}}, "FT-1 FT-2 FT-3"},
		{"add again", &f10v1.EditBundleRequest{Change: &f10v1.EditBundleRequest_Add{Add: "ft-3"}}, "FT-1 FT-2 FT-3"},
		{"remove", &f10v1.EditBundleRequest{Change: &f10v1.EditBundleRequest_Remove{Remove: "FT-2"}}, "FT-1 FT-3"},
	} {
		if got, err := edit(step.req); err != nil || got != step.want {
			t.Fatalf("%s = %q, %v, want %q", step.name, got, err, step.want)
		}
	}

	if _, err := edit(&f10v1.EditBundleRequest{Change: &f10v1.EditBundleRequest_Remove{Remove: "FT-1"}}); err == nil ||
		connect.CodeOf(err) != connect.CodeInvalidArgument {
		t.Errorf("removing the lead = %v, want it refused", err)
	}

	sign := func(req *f10v1.SignOffRequest) error {
		req.Project, req.Task = dir, "FT-3"
		_, err := c.SignOff(t.Context(), connect.NewRequest(req))

		return err
	}

	if err := sign(&f10v1.SignOffRequest{Change: &f10v1.SignOffRequest_Given{Given: true}}); err == nil {
		t.Error("a sign-off was given on a task nobody has to accept")
	}

	project := ledger.Where(t.Context(), dir).Project

	for _, step := range []struct {
		name  string
		req   *f10v1.SignOffRequest
		owed  bool
		given bool
	}{
		{"named", &f10v1.SignOffRequest{Change: &f10v1.SignOffRequest_Needs{Needs: "Ann"}}, true, false},
		{"given", &f10v1.SignOffRequest{Change: &f10v1.SignOffRequest_Given{Given: true}}, false, true},
		{"withdrawn", &f10v1.SignOffRequest{Change: &f10v1.SignOffRequest_Given{Given: false}}, true, false},
	} {
		if err := sign(step.req); err != nil {
			t.Fatalf("%s: %v", step.name, err)
		}

		all, err := bundle.ReadSignOffs(t.Context(), ledger.Path(t.Context()), project)
		if err != nil {
			t.Fatal(err)
		}

		s, ok := all["FT-3"]
		if !ok || s.Who != "Ann" || s.Owed() != step.owed || s.Given != step.given {
			t.Errorf("%s: sign-off = %+v (held %v)", step.name, s, ok)
		}
	}

	if err := sign(&f10v1.SignOffRequest{Change: &f10v1.SignOffRequest_Needs{}}); err != nil {
		t.Fatal(err)
	}

	if all, _ := bundle.ReadSignOffs(t.Context(), ledger.Path(t.Context()), project); len(all) != 0 {
		t.Errorf("sign-offs left after nobody has to accept the task: %v", all)
	}
}
