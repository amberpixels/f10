package api

import (
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/proto"

	f10v1 "github.com/amberpixels/f10/cli/gen/f10/v1"
	"github.com/amberpixels/f10/cli/gen/f10/v1/f10v1connect"
	"github.com/amberpixels/f10/cli/internal/remote"
	"github.com/amberpixels/f10/cli/internal/storage"
	"github.com/amberpixels/f10/cli/internal/testkit"
)

// secret stands in every value and name that must stay on the machine.
const secret = "zq7secret"

// settingsServer is the API behind the real token checks: the local
// listener's session, and a device token of each name with its scopes.
func settingsServer(t *testing.T, scopes map[string][]remote.Scope) map[string]f10v1connect.ProjectServiceClient {
	t.Helper()

	dir := filepath.Join(os.Getenv(storage.UserDirEnv), "remote")
	local := &remote.Local{Dir: dir}

	code, err := local.Code()
	if err != nil {
		t.Fatal(err)
	}

	session, _ := local.Exchange(code)
	tokens := map[string]string{"machine": session}

	for name, list := range scopes {
		if tokens[name], err = remote.NewStore(dir).Add(name, list, time.Now()); err != nil {
			t.Fatal(err)
		}
	}

	var h http.Handler

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { h.ServeHTTP(w, r) }))
	t.Cleanup(srv.Close)

	h = local.Handler(Handler(&projSup{}), srv.Listener.Addr().(*net.TCPAddr).Port)

	out := map[string]f10v1connect.ProjectServiceClient{}
	for name, tok := range tokens {
		out[name] = f10v1connect.NewProjectServiceClient(&http.Client{Transport: tokenTransport(tok)}, srv.URL)
	}

	return out
}

// tokenTransport sends itself as the bearer token.
type tokenTransport string

func (tok tokenTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	r = r.Clone(r.Context())
	r.Header.Set("Authorization", "Bearer "+string(tok))

	return http.DefaultTransport.RoundTrip(r)
}

// secretProject is a checkout and a user's directory with the secret in
// every place a device may not read, and the project's path.
func secretProject(t *testing.T, frontmatter string) string {
	t.Helper()

	home := filepath.Join(t.TempDir(), secret)
	t.Setenv("HOME", home)
	t.Setenv(storage.UserDirEnv, filepath.Join(home, ".f10"))

	for name, body := range map[string]string{
		"agents.md": "---\nagents: {default: opus:high}\n---\n",
		"paces.md":  "---\npaces: {mine: {demo: off}}\n---\n",
		"inbox.md":  "---\nreports: notify\nnotify: say " + secret + "\n---\n",
		"board.md": "---\ngroups: {" + secret + ": [github.com/acme/" + secret + "], two: [" + secret + "]}\n" +
			"repos: [github.com/acme/" + secret + "]\npeople: [{name: " + secret + "}]\n---\n",
		"standup.md": "---\nworkdays: [mon]\ngroups: {" + secret + ": [~/" + secret + "]}\n---\n",
		"atlas.md":   "---\nprojects: {" + secret + ": {role: r}, b: {tagline: " + secret + "}}\n---\n",
	} {
		testkit.WriteUserFile(t, home, name, body)
	}

	dir := filepath.Join(home, "demo")
	write(t, filepath.Join(dir, ".f10", "instructions", "project.md"), "---\n"+frontmatter+"---\n# demo\n\n"+
		"## Verify\n\n"+secret+"\n\n## The "+secret+" rules\n\nbe kind\n")

	return dir
}

const secretKeys = "tracker: {kind: files, create: {status: Todo, assignee: " + secret + "}}\nbatch_env: [" + secret + "]\nverify: [{run: " + secret + "}]\n" +
	"review: {reviewer: bot " + secret + ", arrives: review, trigger: manual say " + secret + ", done: check " + secret + "}\n" +
	"standup: {upkeep: [" + secret + "/**]}\nwatch_ci: on\n" +
	"services: {web: {command: run it, env: {" + secret + ": " + secret + "}}}\n"

func settingsOf(t *testing.T, c f10v1connect.ProjectServiceClient, dir string) *f10v1.GetSettingsResponse {
	t.Helper()

	res, err := c.GetSettings(t.Context(), connect.NewRequest(&f10v1.GetSettingsRequest{Project: dir}))
	if err != nil {
		t.Fatal(err)
	}

	return res.Msg
}

func settingNamed(list []*f10v1.Setting, key string) *f10v1.Setting {
	i := slices.IndexFunc(list, func(s *f10v1.Setting) bool { return s.GetKey() == key })
	if i < 0 {
		return nil
	}

	return list[i]
}

// No byte of what a device gets holds a command, a person, a path or a
// name that is data, whatever the token is called and may do.
func TestSettingsWithheldFromDevices(t *testing.T) {
	for name, frontmatter := range map[string]string{
		"declared":  secretKeys,
		"wrong key": secretKeys + secret + ": 1\n",
		"wrong value": "tracker: {kind: files}\nwatch: " + secret + "\n" +
			"flows: {" + secret + ": plan implement}\npaces: {" + secret + ": {demo: off}}\nagents: {" + secret + ": opus}\n",
	} {
		t.Run(name, func(t *testing.T) {
			dir := secretProject(t, frontmatter)
			clients := settingsServer(t, map[string][]remote.Scope{
				"phone": {remote.ScopeRead}, remote.LocalToken: remote.Scopes,
			})

			for _, device := range []string{"phone", remote.LocalToken} {
				res := settingsOf(t, clients[device], dir)

				raw, err := proto.Marshal(res)
				if err != nil {
					t.Fatal(err)
				}

				text := string(raw)
				if at := strings.Index(text, secret); at >= 0 {
					t.Errorf("%s reads %q", device, text[max(0, at-60):at+len(secret)])
				}

				if len(res.GetSettings().GetMarks()) > 0 {
					t.Errorf("%s was given marks, which test a guess", device)
				}

				for _, e := range res.GetSettings().GetEntries() {
					if e.GetChangeable() || e.GetWhyNot() != remote.OnlyHere() || e.GetWrites() != "" ||
						len(e.GetEntries()) > 0 {
						t.Errorf("%s may change %v", device, e)
					}
				}

				if res.GetSettings().GetWhole() || len(res.GetView()) > 0 {
					t.Errorf("%s was given the whole view", device)
				}
			}

			whole := settingsOf(t, clients["machine"], dir)
			if !whole.GetSettings().GetWhole() || !strings.Contains(string(whole.GetView()), secret) {
				t.Error("this machine's session was not given the whole view")
			}
		})
	}
}

// The person's files that no project's settings are made of are checked by
// nobody before a value is read from them.
func TestSettingsWithholdWhatAPersonsFileHoldsWrong(t *testing.T) {
	dir := secretProject(t, "")
	home := filepath.Dir(dir)
	testkit.WriteUserFile(t, home, "standup.md", "---\nworkdays: "+secret+"\n---\n")
	testkit.WriteUserFile(t, home, "remote/config.json", "{\"port\": \""+secret+"\"}\n")

	clients := settingsServer(t, map[string][]remote.Scope{"phone": {remote.ScopeRead}})

	raw, err := proto.Marshal(settingsOf(t, clients["phone"], dir))
	if err != nil {
		t.Fatal(err)
	}

	if strings.Contains(string(raw), secret) {
		t.Error("a device reads a wrong value")
	}

	s := settingsOf(t, clients["machine"], dir).GetSettings()
	for _, name := range []string{"workdays", "remote.port"} {
		if e := entryNamed(s.GetEntries(), name, true); e.GetChangeable() ||
			!strings.Contains(e.GetWhyNot(), "has a mistake in it") {
			t.Errorf("%s = %v, want it kept from a change", name, e)
		}
	}
}

// A device still learns what is set, where, and every plain value.
func TestSettingsOnADevice(t *testing.T) {
	dir := secretProject(t, secretKeys)
	s := settingsOf(
		t,
		settingsServer(t, map[string][]remote.Scope{"phone": {remote.ScopeRead}})["phone"],
		dir,
	).GetSettings()

	ci := settingNamed(s.GetProject(), "watch_ci")
	if ci.GetValue() != "on" || ci.GetWithheld() || !ci.GetOrigin().GetSet() ||
		ci.GetOrigin().GetFile() != "project.md" {
		t.Errorf("watch_ci = %v", ci)
	}

	reports := settingNamed(s.GetProject(), "reports")
	if reports.GetValue() != "notify" || reports.GetOrigin().GetLayer() != "user" ||
		reports.GetOrigin().GetFile() != "inbox.md" {
		t.Errorf("reports = %v", reports)
	}

	for _, key := range []string{"verify", "review", "batch_env", "standup.upkeep", "tracker.dir", "tracker.create.assignee"} {
		if got := settingNamed(
			s.GetProject(),
			key,
		); got == nil || !got.GetWithheld() || got.GetValue() != "" ||
			got.GetAbout() == "" {
			t.Errorf("%s = %v, want it named and withheld", key, got)
		}
	}

	files := map[string]*f10v1.SettingsFile{}
	for _, f := range s.GetMachine() {
		files[f.GetName()] = f
	}

	if g := settingNamed(files["board.md"].GetSettings(), "groups"); g.GetCount() != 2 || !g.GetWithheld() {
		t.Errorf("groups = %v, want 2 counted", g)
	}

	if len(files["board.md"].GetProblems()) != 1 || files["board.md"].GetProblems()[0].GetMessage() != "" {
		t.Errorf("board.md problems = %v, want one with no message", files["board.md"].GetProblems())
	}

	if s.GetSections()[len(s.GetSections())-1].GetCount() != 1 {
		t.Errorf("sections = %v, want the project's own heading counted", s.GetSections())
	}
}

// A wrong key is an answer and not a refusal, and an edit shows in the
// next call.
func TestSettingsReadTheFilesEachTime(t *testing.T) {
	dir := secretProject(t, "watch_ci: on\n")
	c := settingsServer(t, nil)["machine"]

	if got := settingNamed(settingsOf(t, c, dir).GetSettings().GetProject(), "watch_ci").GetValue(); got != "on" {
		t.Fatalf("watch_ci = %q", got)
	}

	file := filepath.Join(dir, ".f10", "instructions", "project.md")
	write(t, file, "---\nwatch_ci: off\nnope: 1\n---\n")

	s := settingsOf(t, c, dir).GetSettings()
	if len(s.GetProblems()) != 1 || !s.GetProblems()[0].GetError() ||
		!strings.Contains(s.GetProblems()[0].GetMessage(), "nope") ||
		filepath.Base(s.GetProblems()[0].GetFile()) != "project.md" {
		t.Errorf("problems = %v", s.GetProblems())
	}

	write(t, file, "---\nwatch_ci: off\nagents: {default: sonnet}\n---\n")

	s = settingsOf(t, c, dir).GetSettings()
	if got := settingNamed(s.GetProject(), "watch_ci").GetValue(); got != "off" {
		t.Errorf("watch_ci = %q after the edit", got)
	}

	if got := settingNamed(
		s.GetMachine()[0].GetSettings(),
		"agents.default",
	); !got.GetOverridden() ||
		got.GetValue() != "opus:high" {
		t.Errorf("agents.md's default = %v, want it overridden by the project", got)
	}
}

func TestSettingsPaces(t *testing.T) {
	dir := secretProject(t, "pace: fast\nflows: {default: plan implement, prose: implement}\n")
	s := settingsOf(t, settingsServer(t, nil)["machine"], dir).GetSettings()

	got := map[string]string{}

	for _, p := range s.GetPaces() {
		var parts []string
		for _, c := range p.GetChanges() {
			parts = append(parts, c.GetKey()+" "+c.GetValue())
		}

		got[p.GetName()] = strings.Join(parts, "; ")

		if p.GetDefault() != (p.GetName() == "fast") {
			t.Errorf("%s default = %v", p.GetName(), p.GetDefault())
		}
	}

	if got["fast"] != "judge effort low; review by local, rounds 1" || got["medium"] != "" ||
		got["mine"] != "demo off" {
		t.Errorf("paces = %v", got)
	}

	if f := s.GetFlows(); len(f) != 2 || f[0].GetName() != "default" ||
		!slices.Equal(f[1].GetSteps(), []string{"implement"}) {
		t.Errorf("flows = %v", f)
	}
}

// A default pace nothing declares is a warning, and still never leaves.
func TestSettingsWithholdAnUnknownPace(t *testing.T) {
	for _, frontmatter := range []string{"", "pace: fast\n"} {
		dir := secretProject(t, frontmatter)
		home := filepath.Dir(dir)
		testkit.WriteUserFile(t, home, "paces.md", "---\npace: "+secret+"\n---\n")
		clients := settingsServer(t, map[string][]remote.Scope{"phone": {remote.ScopeRead}})

		raw, err := proto.Marshal(settingsOf(t, clients["phone"], dir))
		if err != nil {
			t.Fatal(err)
		}

		if strings.Contains(string(raw), secret) {
			t.Errorf("with %q a device reads the pace", frontmatter)
		}

		// with the project's own pace in force nothing is wrong here
		said := settingsOf(t, clients["machine"], dir).GetSettings().GetMachine()[1].GetProblems()
		if want := frontmatter == ""; (len(said) == 1) != want {
			t.Errorf("with %q paces.md's problems = %v", frontmatter, said)
		}
	}
}

// An off somebody wrote is set, not a default, and a pace with no dials
// says where it is from.
func TestSettingsOriginOfWhatChangesNothing(t *testing.T) {
	dir := secretProject(t, "paces: {plain: {}}\n")
	testkit.WriteUserFile(t, filepath.Dir(dir), "remote/config.json", "{\"enabled\": false}\n")

	s := settingsOf(t, settingsServer(t, nil)["machine"], dir).GetSettings()
	files := s.GetMachine()
	list := files[len(files)-1].GetSettings()

	if on, port := settingNamed(
		list,
		"enabled",
	), settingNamed(
		list,
		"port",
	); !on.GetOrigin().GetSet() ||
		on.GetValue() != "off" ||
		port.GetOrigin().GetSet() {
		t.Errorf("enabled = %v, port = %v", on, port)
	}

	for _, p := range s.GetPaces() {
		if want := p.GetName() == "plain"; len(p.GetChanges()) == 0 && p.GetOrigin().GetSet() != want {
			t.Errorf("%s origin = %v", p.GetName(), p.GetOrigin())
		}
	}
}
