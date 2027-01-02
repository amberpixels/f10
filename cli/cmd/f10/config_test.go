package main

import (
	"encoding/json"
	"maps"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"

	f10v1 "github.com/amberpixels/f10/cli/gen/f10/v1"
	"github.com/amberpixels/f10/cli/gen/f10/v1/f10v1connect"
	"github.com/amberpixels/f10/cli/internal/api"
	"github.com/amberpixels/f10/cli/internal/daemon"
	"github.com/amberpixels/f10/cli/internal/facts"
	"github.com/amberpixels/f10/cli/internal/seam"
	"github.com/amberpixels/f10/cli/internal/settings"
	"github.com/amberpixels/f10/cli/internal/storage"
	"github.com/amberpixels/f10/cli/internal/testkit"
)

// The merged agents map shows one row per key, the user's file under the
// project's, each with its own origin.
func TestConfigShowsAgentsPerKey(t *testing.T) {
	repo := paceRepo(t, "flows:\n  default: plan review implement pr\nagents:\n  review: sonnet:low\n", "")
	user := os.Getenv(storage.UserDirEnv)
	if err := os.MkdirAll(user, 0o750); err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(filepath.Join(user, facts.UserAgentsFile),
		[]byte("---\nagents:\n  default: opus:high\n  review: opus:max\n---\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	var v settings.View
	if err := json.Unmarshal([]byte(runApp(t, "-C", repo, "config", "--json").must(t)), &v); err != nil {
		t.Fatal(err)
	}

	got := map[string]string{}
	for _, f := range v.Facts {
		if strings.HasPrefix(f.Key, "agents") {
			got[f.Key] = f.Value + " @ " + f.Origin.String()
		}
	}

	want := map[string]string{
		"agents.default": "opus:high @ declared (user, " + filepath.Join(user, facts.UserAgentsFile) + ")",
		"agents.review":  "sonnet:low @ declared (main, frontmatter)",
	}

	if !maps.Equal(got, want) || len(v.Agents) != 2 {
		t.Errorf("facts %v, agents %v; want %v", got, v.Agents, want)
	}

	bad := []byte("---\nagents:\n  review: opus:huge\n---\n")
	if err := os.WriteFile(filepath.Join(user, facts.UserAgentsFile), bad, 0o600); err != nil {
		t.Fatal(err)
	}

	if err := json.Unmarshal([]byte(runApp(t, "-C", repo, "config", "--json").must(t)), &v); err != nil {
		t.Fatal(err)
	}

	if !slices.ContainsFunc(v.Problems, func(p facts.Problem) bool {
		return p.Error && strings.Contains(p.Message, "agents.review") && strings.Contains(p.Message, "agents.md")
	}) {
		t.Errorf("a refused user file is a problem: %+v", v.Problems)
	}
}

// tracker.title shows its effective template and origin: the default on the
// host's issues, none as declared, with the JSON template left empty.
func TestConfigShowsTitleTemplate(t *testing.T) {
	for _, c := range []struct {
		decl, value, origin, tmpl string
	}{
		{"tracker: {kind: github, id: FT-###}\n", "{id}: {title}", "default", "{id}: {title}"},
		{"tracker: {kind: github, id: FT-###, title: none}\n", "none", "declared (main, frontmatter)", ""},
	} {
		var v settings.View

		out := runApp(t, "-C", paceRepo(t, c.decl, ""), "config", "--json").must(t)
		if err := json.Unmarshal([]byte(out), &v); err != nil {
			t.Fatal(err)
		}

		i := slices.IndexFunc(v.Facts, func(f settings.Setting) bool { return f.Key == "tracker.title" })
		if i < 0 || v.Facts[i].Value != c.value || v.Facts[i].Origin.String() != c.origin || v.TitleTemplate != c.tmpl {
			t.Errorf("%q: facts %+v, titleTemplate %q", c.decl, v.Facts, v.TitleTemplate)
		}
	}
}

// idleDaemon is a daemon with nothing running, for a read that asks it nothing.
type idleDaemon struct{ api.Supervisor }

func (idleDaemon) Working(string) func() { return func() {} }

func (idleDaemon) StateDir() string { return "" }

// f10 web draws what f10 config prints: the API's view is the command's
// --json byte for byte.
func TestSettingsEqualConfig(t *testing.T) {
	// the loop outlives the call, and would read this test's files once gone
	seam.Swap(t, &api.SettingsPoll, time.Hour)

	repo := paceRepo(t, "watch_ci: on\npaces:\n  fast: {demo: off}\n", "paces:\n  mine: {demo: off}\n")

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ctx := daemon.WithCaller(r.Context(), daemon.Caller{Machine: true})
		api.Handler(idleDaemon{}).ServeHTTP(w, r.WithContext(ctx))
	}))
	t.Cleanup(srv.Close)

	res, err := f10v1connect.NewProjectServiceClient(srv.Client(), srv.URL).
		GetSettings(t.Context(), connect.NewRequest(&f10v1.GetSettingsRequest{Project: repo}))
	if err != nil {
		t.Fatal(err)
	}

	if want := runApp(t, "-C", repo, "config", "--json").must(t); string(res.Msg.GetView()) != want {
		t.Errorf("view = %s\nwant %s", res.Msg.GetView(), want)
	}
}

// A wrong user file only the board reads shows here, and stops no command.
func TestConfigShowsMachineProblems(t *testing.T) {
	repo := paceRepo(t, "", "")
	home := filepath.Dir(os.Getenv(storage.UserDirEnv))

	testkit.WriteUserFile(t, home, "board.md", "---\nnope: 1\n---\n")
	testkit.WriteUserFile(t, home, "atlas.md", "---\nprojects: {demo: {status: gone}}\n---\n")

	out := runApp(t, "-C", repo, "config").must(t)
	for _, want := range []string{"field nope not found", `projects.demo: status "gone" is not one of`} {
		if !strings.Contains(out, want) {
			t.Errorf("config lacks %q:\n%s", want, out)
		}
	}

	runApp(t, "-C", repo, "flow").must(t)

	if err := runApp(t, "-C", repo, "atlas").err; err == nil || !strings.Contains(out, err.Error()) {
		t.Errorf("atlas says %v, which config does not print", err)
	}
}
