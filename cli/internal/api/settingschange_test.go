package api

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/encoding/protojson"

	f10v1 "github.com/amberpixels/f10/cli/gen/f10/v1"
	"github.com/amberpixels/f10/cli/gen/f10/v1/f10v1connect"
	"github.com/amberpixels/f10/cli/internal/daemon"
	"github.com/amberpixels/f10/cli/internal/facts"
	"github.com/amberpixels/f10/cli/internal/ledger"
	"github.com/amberpixels/f10/cli/internal/remote"
	"github.com/amberpixels/f10/cli/internal/seam"
	"github.com/amberpixels/f10/cli/internal/settings"
	"github.com/amberpixels/f10/cli/internal/storage"
	"github.com/amberpixels/f10/cli/internal/target"
	"github.com/amberpixels/f10/cli/internal/testkit"
)

func entryNamed(list []*f10v1.SettingEntry, name string, person bool) *f10v1.SettingEntry {
	for _, e := range list {
		if e.GetName() == name && e.GetPerson() == person {
			return e
		}
	}

	return nil
}

// A page is a client that keeps the marks it was given, as f10 web does.
type page struct {
	t     *testing.T
	c     f10v1connect.ProjectServiceClient
	dir   string
	marks map[string]string
}

func openPage(t *testing.T, c f10v1connect.ProjectServiceClient, dir string) *page {
	t.Helper()

	p := &page{t: t, c: c, dir: dir}
	p.read()

	return p
}

func (p *page) read() *f10v1.Settings {
	p.t.Helper()

	s := settingsOf(p.t, p.c, p.dir).GetSettings()
	p.marks = map[string]string{}

	for _, m := range s.GetMarks() {
		p.marks[filepath.Base(m.GetFile())] = m.GetMark()
	}

	return s
}

func (p *page) change(file string, req *f10v1.ChangeSettingRequest) (*f10v1.ChangeSettingResponse, error) {
	p.t.Helper()

	req.Project, req.Mark = p.dir, p.marks[file]

	res, err := p.c.ChangeSetting(p.t.Context(), connect.NewRequest(req))
	if err != nil {
		return nil, err
	}

	p.marks[file] = res.Msg.GetMark().GetMark()

	return res.Msg, nil
}

func (p *page) must(file string, req *f10v1.ChangeSettingRequest) *f10v1.ChangeSettingResponse {
	p.t.Helper()

	res, err := p.change(file, req)
	if err != nil {
		p.t.Fatalf("%v: %v", req, err)
	}

	return res
}

// undo is what a page does with a reply: a second change, or an unset where
// there was nothing.
func (p *page) undo(file string, req *f10v1.ChangeSettingRequest, was *f10v1.ChangeSettingResponse) {
	p.t.Helper()

	p.must(file, &f10v1.ChangeSettingRequest{
		Name: req.GetName(), Person: req.GetPerson(), Value: was.GetOld(), Unset: !was.GetWasSet(), Agreed: true,
	})
}

func refusedDetail(t *testing.T, err error) *f10v1.SettingRefused {
	t.Helper()

	ce := new(connect.Error)
	if !errors.As(err, &ce) {
		t.Fatalf("%v is no Connect error", err)
	}

	for _, d := range ce.Details() {
		if v, derr := d.Value(); derr == nil {
			if r, ok := v.(*f10v1.SettingRefused); ok {
				return r
			}
		}
	}

	t.Fatalf("%v has no detail", err)

	return nil
}

func projectMD(dir string) string { return filepath.Join(dir, ".f10", "instructions", "project.md") }

func textOf(t *testing.T, path string) string {
	t.Helper()

	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}

	return string(data)
}

func TestChangeSettingAndUndo(t *testing.T) {
	dir := secretProject(t, "traces: off # quiet\nmerge_method: squash\n")
	p := openPage(t, settingsServer(t, nil)["machine"], dir)
	before := textOf(t, projectMD(dir))

	for _, c := range []struct {
		file string
		req  *f10v1.ChangeSettingRequest
	}{
		{"project.md", &f10v1.ChangeSettingRequest{Name: "traces", Value: "on"}},
		{"project.md", &f10v1.ChangeSettingRequest{Name: "catchup", Value: "merge"}},
		{"project.md", &f10v1.ChangeSettingRequest{Name: "merge_method", Unset: true}},
		{"agents.md", &f10v1.ChangeSettingRequest{Name: "agents.default", Value: "sonnet", Person: true}},
		{"config.json", &f10v1.ChangeSettingRequest{Name: "remote.port", Value: "8000", Person: true}},
	} {
		res := p.must(c.file, c.req)
		e := res.GetEntry()

		if !res.GetWritten() || e.GetName() != c.req.GetName() || e.GetPerson() != c.req.GetPerson() ||
			!c.req.GetUnset() && e.GetValue() != c.req.GetValue() || !e.GetChangeable() {
			t.Errorf("%v answered %v", c.req, res)
		}

		if e.GetWrites() != res.GetMark().GetFile() || settings.MarkFile(e.GetWrites()) != res.GetMark().GetMark() {
			t.Errorf("%v: the mark %v is not of %s", c.req, res.GetMark(), e.GetWrites())
		}

		p.undo(c.file, c.req, res)

		if was, now := res.GetOld(), entryNamed(
			p.read().GetEntries(),
			c.req.GetName(),
			c.req.GetPerson(),
		); now != nil &&
			res.GetWasSet() &&
			now.GetValue() != was {
			t.Errorf("after the undo %s = %q, want %q", c.req.GetName(), now.GetValue(), was)
		}
	}

	if after := textOf(t, projectMD(dir)); !strings.Contains(after, "traces: off # quiet") ||
		strings.Contains(after, "catchup") || len(after) != len(before) {
		t.Errorf("the undos left\n%s\nof\n%s", after, before)
	}
}

func TestChangeSettingRefusesAnOldMark(t *testing.T) {
	dir := secretProject(t, "traces: off\n")
	home := filepath.Dir(dir)
	p := openPage(t, settingsServer(t, nil)["machine"], dir)

	for file, c := range map[string]struct{ path, text, name, value, now string }{
		"project.md":  {projectMD(dir), "---\ntraces: on\ncatchup: off\n---\n", "catchup", "merge", "off"},
		"paces.md":    {filepath.Join(home, ".f10", "paces.md"), "---\npace: slow\n---\n", "pace", "fast", "slow"},
		"config.json": {filepath.Join(home, ".f10", "remote", "config.json"), "{\"port\": 9000}\n", "remote.port", "8000", "9000"},
	} {
		write(t, c.path, c.text)

		req := &f10v1.ChangeSettingRequest{Name: c.name, Value: c.value, Person: file != "project.md"}

		_, err := p.change(file, req)
		if connect.CodeOf(err) != connect.CodeAborted {
			t.Fatalf("%s: %v, want it aborted", file, err)
		}

		if got := textOf(t, c.path); got != c.text {
			t.Errorf("%s was refused and changed to\n%s", file, got)
		}

		r := refusedDetail(t, err)
		if r.GetNow().GetValue() != c.now || r.GetMark().GetMark() != settings.MarkFile(c.path) {
			t.Errorf("%s was refused with %v, want %s as it is now", file, r, c.now)
		}

		// the mark of the refusal is the one to go on with
		p.marks[file] = r.GetMark().GetMark()
		p.must(file, req)
	}

	if _, err := p.c.ChangeSetting(t.Context(), connect.NewRequest(&f10v1.ChangeSettingRequest{
		Project: dir, Name: "traces", Value: "off",
	})); connect.CodeOf(err) != connect.CodeInvalidArgument {
		t.Errorf("no mark: %v", err)
	}
}

func TestChangeSettingAsksFirst(t *testing.T) {
	dir := secretProject(t, "traces: off\n")
	p := openPage(t, settingsServer(t, nil)["machine"], dir)

	if asks := entryNamed(p.read().GetEntries(), "watch_ci", false).GetAsks(); asks["on"] == "" {
		t.Errorf("watch_ci asks %v", asks)
	}

	_, err := p.change("project.md", &f10v1.ChangeSettingRequest{Name: "watch_ci", Value: "on"})
	if connect.CodeOf(err) != connect.CodeFailedPrecondition || len(refusedDetail(t, err).GetAsks()) != 1 {
		t.Errorf("unasked: %v", err)
	}

	p.must("project.md", &f10v1.ChangeSettingRequest{Name: "watch_ci", Value: "on", Agreed: true})
}

// What the change refuses is said in the words the command prints, which are
// those of settings.Apply.
func TestChangeSettingRefusesInTheCommandsWords(t *testing.T) {
	dir := secretProject(t, "traces: off\ntracker: {kind: github, status: off}\n")
	p := openPage(t, settingsServer(t, nil)["machine"], dir)

	for _, c := range []settings.Change{
		{Name: "watch", Value: "maybe"},
		{Name: "candidates.limit", Value: "none"},
		{Name: "flows.default", Value: "review:nosuch"},
		{Name: "tracker.status.started", Value: "Doing"},
		{Name: "nosuch", Value: "x"},
		{Name: "layering", Value: "extends"},
		{Name: "watch", Value: "off", User: true},
		{Name: "traces", Value: ""},
	} {
		_, want := settings.Apply(t.Context(), dir, c)
		_, err := p.change("project.md", &f10v1.ChangeSettingRequest{Name: c.Name, Value: c.Value, Person: c.User})

		ce := new(connect.Error)
		if want == nil || !errors.As(err, &ce) || ce.Message() != want.Error() ||
			ce.Code() != connect.CodeInvalidArgument {
			t.Errorf("%+v: %v, want %v", c, err, want)
		}
	}
}

// No token changes a setting, whatever it is called and may do, and a
// session is told that it can.
func TestChangeSettingOnlyHere(t *testing.T) {
	dir := secretProject(t, "traces: off\n")
	clients := settingsServer(t, map[string][]remote.Scope{"phone": remote.Scopes, remote.LocalToken: remote.Scopes})
	mark := openPage(t, clients["machine"], dir).marks["project.md"]
	before := textOf(t, projectMD(dir))

	for _, name := range []string{"phone", remote.LocalToken} {
		_, err := clients[name].ChangeSetting(t.Context(), connect.NewRequest(&f10v1.ChangeSettingRequest{
			Project: dir, Name: "traces", Value: "on", Mark: mark, Agreed: true,
		}))
		if connect.CodeOf(err) != connect.CodePermissionDenied || !strings.Contains(err.Error(), remote.OnlyHere()) {
			t.Errorf("%s: %v", name, err)
		}
	}

	// the handler refuses by itself too, with no token check in front
	ctx := daemon.WithCaller(t.Context(), daemon.Caller{Token: "phone"})
	s := &projectService{sup: &projSup{}, watch: &settingsWatch{sup: &projSup{}}}

	_, err := s.ChangeSetting(ctx, connect.NewRequest(&f10v1.ChangeSettingRequest{
		Project: dir, Name: "traces", Value: "on", Mark: mark,
	}))
	if connect.CodeOf(err) != connect.CodePermissionDenied {
		t.Errorf("the handler: %v", err)
	}

	if textOf(t, projectMD(dir)) != before {
		t.Error("a device changed the file")
	}
}

// The schema alone decides what a page can offer: each setting is there once
// for each place, with its words, set or not.
func TestEverySettingHasAnEntry(t *testing.T) {
	dir := secretProject(t, "")
	s := openPage(t, settingsServer(t, nil)["machine"], dir).read()
	n := 0

	for _, want := range facts.Settings {
		for person, there := range map[bool]bool{false: want.Project, true: want.User != ""} {
			if !there {
				continue
			}

			n++

			e := entryNamed(s.GetEntries(), want.Name(), person)
			if e.GetLabel() == "" || e.GetAbout() == "" || e.GetKind().GetName() == "" ||
				e.GetKind().GetName() != want.Kind.Shape().Name || len(e.GetPlaces()) == 0 || e.GetWrites() == "" {
				t.Errorf("%s, person %t = %v", want.Name(), person, e)
			}

			if want.Default == "" && want.DefaultNote != e.GetDefaultNote() || want.Default != e.GetDefault() {
				t.Errorf("%s's default = %q, %q", want.Name(), e.GetDefault(), e.GetDefaultNote())
			}

			if (want.ByHand == "") != e.GetChangeable() {
				t.Errorf("%s changeable = %t: %s", want.Name(), e.GetChangeable(), e.GetWhyNot())
			}
		}
	}

	if len(s.GetEntries()) != n {
		t.Errorf("%d entries, want %d", len(s.GetEntries()), n)
	}
}

// A device reads a plain value from its entry, and of a setting with parts
// only that it is set.
func TestEntriesOnADevice(t *testing.T) {
	dir := secretProject(t, secretKeys)
	list := settingsOf(
		t, settingsServer(t, map[string][]remote.Scope{"phone": {remote.ScopeRead}})["phone"], dir,
	).GetSettings().GetEntries()

	for name, want := range map[string]string{"watch_ci": "on", "tracker.kind": "files", "catchup": "rebase"} {
		if e := entryNamed(list, name, false); e.GetValue() != want || e.GetWithheld() {
			t.Errorf("%s = %v, want %s", name, e, want)
		}
	}

	for _, name := range []string{"services", "tracker.create", "verify", "tracker.create.assignee"} {
		if e := entryNamed(list, name, false); !e.GetWithheld() || e.GetValue() != "" || !e.GetOrigin().GetSet() &&
			name != "services" && name != "tracker.create" {
			t.Errorf("%s = %v, want it withheld", name, e)
		}
	}
}

// A device is told that a setting waits for another one only where it may
// read that one, and never what a reset brings back.
func TestWhatADeviceIsToldOfAWaitingSetting(t *testing.T) {
	read := map[string][]remote.Scope{"phone": {remote.ScopeRead}}

	for keys, told := range map[string]bool{"watch: off\n": true, "watch: off\nnope: 1\n": false} {
		dir := secretProject(t, keys)
		c := settingsServer(t, read)

		here := entryNamed(settingsOf(t, c["machine"], dir).GetSettings().GetEntries(), "watch_ci", false)
		there := settingsOf(t, c["phone"], dir).GetSettings().GetEntries()

		if told && here.GetIdle() == "" {
			t.Errorf("%q: watch_ci counts here", keys)
		}

		if got := entryNamed(there, "watch_ci", false); (got.GetIdle() != "") != told || got.GetGroup() == "" {
			t.Errorf("%q: a device reads %v, want it told: %t", keys, got, told)
		}

		if got := entryNamed(there, "watch", false); got.GetFallback() != nil || len(got.GetWords()) != 3 {
			t.Errorf("%q: watch = %v, want its words and no fallback", keys, got)
		}
	}
}

// fixture is what the tests and the stylebook of f10 web draw the settings
// page from, so a setting the page leaves out fails there.
const fixture = "../../../ts/web/src/settings/testdata/settings.json"

func TestSettingsFixture(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv(storage.UserDirEnv, filepath.Join(home, ".f10"))

	dir := filepath.Join(home, "widgets")
	write(t, projectMD(dir), "---\ntracker: {kind: github, id: WG-###}\n---\n# widgets\n")

	s := settingsOf(t, settingsServer(t, nil)["machine"], dir).GetSettings()
	for _, m := range s.GetMarks() {
		m.Mark = "mark of " + filepath.Base(m.GetFile())
	}

	raw, err := protojson.Marshal(s)
	if err != nil {
		t.Fatal(err)
	}

	// protojson spaces its output at random
	var b bytes.Buffer
	if err := json.Indent(&b, raw, "", "  "); err != nil {
		t.Fatal(err)
	}

	linked, err := filepath.EvalSymlinks(home)
	if err != nil {
		t.Fatal(err)
	}

	got := strings.NewReplacer(linked, "/home/ann", home, "/home/ann").Replace(b.String()) + "\n"

	if *testkit.UpdateGolden {
		write(t, fixture, got)
	}

	if textOf(t, fixture) != got {
		t.Errorf("%s is not what the schema gives now: rerun with -update and run the page's tests", fixture)
	}
}

// ledgerProject is the project as its rows name it: by the real path, since
// it has no remote.
func ledgerProject(t *testing.T, dir string) string {
	t.Helper()

	tg, err := target.At(t.Context(), dir, true, "config")
	if err != nil {
		t.Fatal(err)
	}

	return ledger.Where(t.Context(), mainRoot(tg)).Project
}

func changedRows(t *testing.T, dir string) [][]string {
	t.Helper()

	events, err := ledger.ReadEvents(t.Context(), ledger.Path(t.Context()), ledger.Filter{
		Project: ledgerProject(t, dir), Kinds: []string{ledger.SettingsChanged},
	})
	if err != nil {
		t.Fatal(err)
	}

	var out [][]string

	for _, e := range events {
		p, err := ledger.Decode[*ledger.SettingsChangedPayload](e)
		if err != nil {
			t.Fatal(err)
		}

		out = append(out, p.GetFiles())
	}

	return out
}

// One change is one row, whoever made it, and a call that changes nothing is
// none.
func TestAChangeIsToldOnce(t *testing.T) {
	dir := secretProject(t, "traces: off\n")
	p := openPage(t, settingsServer(t, nil)["machine"], dir)

	p.must("project.md", &f10v1.ChangeSettingRequest{Name: "traces", Value: "on"})
	p.must("project.md", &f10v1.ChangeSettingRequest{Name: "traces", Value: "on"})
	p.read()

	if got := changedRows(t, dir); len(got) != 1 || !slices.Equal(got[0], []string{"project.md"}) {
		t.Fatalf("a call told %v", got)
	}

	// by hand, with the page away: told once it is back
	write(t, projectMD(dir), "---\ntraces: off\n---\n")
	write(t, filepath.Join(filepath.Dir(dir), ".f10", "paces.md"), "---\npace: slow\n---\n")
	p.read()

	if got := changedRows(t, dir); len(got) != 2 || !slices.Equal(got[1], []string{"paces.md", "project.md"}) {
		t.Errorf("an edit by hand told %v", got)
	}
}

// watching is a watch on a project of its own, with the daemon it wakes.
func watching(t *testing.T, frontmatter string, every time.Duration) (*settingsWatch, *fakeSup, *target.Target) {
	t.Helper()

	seam.Swap(t, &SettingsPoll, every)

	tg, err := target.At(t.Context(), secretProject(t, frontmatter), true, "config")
	if err != nil {
		t.Fatal(err)
	}

	sup := &fakeSup{}
	w := &settingsWatch{sup: sup}
	w.hold(t.Context(), tg)

	return w, sup, tg
}

// release lets the project go, and waits for the loop to end.
func (w *settingsWatch) release(t *testing.T) {
	t.Helper()

	w.mu.Lock()
	for _, h := range w.projects {
		h.until = time.Time{}
	}
	w.mu.Unlock()

	for range 500 {
		w.mu.Lock()
		running := w.running
		w.mu.Unlock()

		if !running {
			return
		}

		time.Sleep(10 * time.Millisecond)
	}

	t.Fatal("the loop runs with no page open")
}

func TestAnEditByHandReachesAnOpenStream(t *testing.T) {
	seam.Swap(t, &EventPoll, 10*time.Millisecond)

	w, _, tg := watching(t, "traces: off\n", 10*time.Millisecond)

	s := watcher(t)(&f10v1.WatchEventsRequest{
		Tail: true, Project: ledgerProject(t, tg.Dir), Kinds: []string{ledger.SettingsChanged},
	})
	if !s.Receive() {
		t.Fatal(s.Err())
	}

	write(t, projectMD(tg.Dir), "---\ntraces: on\n---\n")

	if !s.Receive() {
		t.Fatal(s.Err())
	}

	if got := s.Msg().GetEvent().GetSettingsChanged().GetFiles(); !slices.Equal(got, []string{"project.md"}) {
		t.Errorf("the event names %v", got)
	}

	w.release(t)
}

func TestTheDaemonTakesAChange(t *testing.T) {
	w, sup, tg := watching(t, "watch: report\n", time.Hour)

	edit := func(text string) {
		t.Helper()
		write(t, projectMD(tg.Dir), text)
		w.look(tg)
	}

	// nobody handed this project over, and no edit but the watch does
	edit("---\nwatch: report\ntraces: on\n---\n")
	edit("---\nwatch: finish\n---\n")

	if len(sup.watched)+len(sup.nudges) > 0 {
		t.Fatalf("an edit had it watched: %v, %v", sup.watched, sup.nudges)
	}

	edit("---\nwatch: off\n---\n")
	edit("---\nwatch: nosuch\n---\n")
	edit("---\nwatch: finish\n---\n")

	if len(sup.watched) != 1 || !strings.HasSuffix(sup.watched[0], "/demo HERDR_ENV=1") {
		t.Errorf("turned on again it is watched as %v", sup.watched)
	}

	sup.watches = []daemon.Watch{{Root: tg.Layout.StorageRoot.Path()}}
	edit("---\nwatch: finish\nwatch_ci: on\n---\n")

	if len(sup.watched) != 1 || len(sup.nudges) != 1 {
		t.Errorf("a watched project had %v, %v, want one pass", sup.watched, sup.nudges)
	}

	// off and on again while it is still listed: the pass that read off ends by
	// dropping it, which only handing it over again prevents
	edit("---\nwatch: off\n---\n")
	edit("---\nwatch: finish\n---\n")

	if len(sup.watched) != 2 {
		t.Errorf("turned on again while listed it is watched as %v", sup.watched)
	}

	if sup.reconciled != 0 {
		t.Error("the listener was reconciled for another file")
	}

	write(t, filepath.Join(filepath.Dir(tg.Dir), ".f10", "remote", "config.json"), "{\"enabled\": true}\n")
	w.look(tg)

	if sup.reconciled != 1 {
		t.Errorf("the listener was reconciled %d times, want once", sup.reconciled)
	}
}

// A form tries a change as it is filled in: nothing is written, and each
// mistake comes with its place, as it does when the change is refused.
func TestCheckSetting(t *testing.T) {
	dir := secretProject(t, "traces: off\nflows: {slow: plan implement pr}\nflow_by_area: {money: slow}\n")
	clients := settingsServer(t, map[string][]remote.Scope{"phone": remote.Scopes})
	p := openPage(t, clients["machine"], dir)
	before := textOf(t, projectMD(dir))

	check := func(c f10v1connect.ProjectServiceClient, req *f10v1.CheckSettingRequest) (*f10v1.CheckSettingResponse, error) {
		req.Project = dir

		res, err := c.CheckSetting(t.Context(), connect.NewRequest(req))
		if err != nil {
			return nil, err
		}

		return res.Msg, nil
	}

	wrong := `[{"step":"implement"},{"step":"plan"}]`

	res, err := check(clients["machine"], &f10v1.CheckSettingRequest{Name: "flows.slow", Value: wrong})
	if err != nil || len(res.GetMistakes()) != 1 || res.GetMistakes()[0].GetStep() != 2 ||
		res.GetMistakes()[0].GetSetting() != "flows.slow" {
		t.Errorf("%v, %v", res, err)
	}

	_, err = p.change("project.md", &f10v1.ChangeSettingRequest{Name: "flows.slow", Value: wrong})
	if got := refusedDetail(t, err).GetMistakes(); len(got) != 1 || got[0].GetText() != res.GetMistakes()[0].GetText() {
		t.Errorf("the save says %v", got)
	}

	res, err = check(clients["machine"], &f10v1.CheckSettingRequest{Name: "flows.slow", Value: "implement pr finish"})
	if err != nil || len(res.GetMistakes()) > 0 || len(res.GetAsks()) != 1 {
		t.Errorf("a flow that merges: %v, %v", res, err)
	}

	if _, err := check(
		clients["phone"],
		&f10v1.CheckSettingRequest{Name: "traces", Value: "on"},
	); connect.CodeOf(
		err,
	) != connect.CodePermissionDenied {
		t.Errorf("a device tried a change: %v", err)
	}

	if textOf(t, projectMD(dir)) != before {
		t.Error("a try changed the file")
	}

	got := p.must("project.md", &f10v1.ChangeSettingRequest{Name: "flows.slow", Rename: "careful"})
	if got.GetEntry().GetName() != "flows.careful" || got.GetEntry().GetPartsJson() == "" {
		t.Errorf("renamed: %v", got.GetEntry())
	}

	s := p.read()
	if e := entryNamed(s.GetEntries(), "flows", false); len(e.GetSteps()) == 0 {
		t.Error("flows says no steps")
	}

	for _, f := range s.GetFlows() {
		if f.GetName() == "careful" && (len(f.GetTaken()) != 1 || !strings.Contains(f.GetTaken()[0], "money")) {
			t.Errorf("careful is taken %q", f.GetTaken())
		}
	}
}

// The value in parts would tell a device what its text may not.
func TestPartsStayOnThisComputer(t *testing.T) {
	dir := secretProject(t, secretKeys+"flows: {default: plan implement pr}\nagents: {review: opus}\n")
	clients := settingsServer(t, map[string][]remote.Scope{"phone": {remote.ScopeRead}})

	for _, e := range settingsOf(t, clients["phone"], dir).GetSettings().GetEntries() {
		if e.GetPartsJson() != "" || len(e.GetSteps())+len(e.GetKeys()) > 0 {
			t.Errorf("a device is given %v", e)
		}
	}
}
