package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/amberpixels/f10/cli/internal/finish"
	"github.com/amberpixels/f10/cli/internal/ref"
	"github.com/amberpixels/f10/cli/internal/storage"
	"github.com/amberpixels/f10/cli/internal/testkit"
	"github.com/amberpixels/f10/cli/internal/ui"
)

// testServer is the argument that makes this binary a server a test's
// service runs: it listens on $PORT until it is ended.
const testServer = "f10-test-serve"

// testServerLife is longer than any test needs its server.
const testServerLife = 5 * time.Minute

func serveForTest() {
	l, err := net.Listen("tcp", "127.0.0.1:"+os.Getenv("PORT"))
	if err != nil {
		fmt.Println("cannot listen:", err)
		os.Exit(3)
	}

	fmt.Println("listening on", os.Getenv("PORT"))

	// a killed test run cleans nothing up, so the server ends by itself
	time.AfterFunc(testServerLife, func() { os.Exit(0) })

	_ = http.Serve(l, http.NotFoundHandler())
}

// stopAfter stops the task's services, or the named ones, once the test ends,
// and fails the test when they do not stop.
func stopAfter(t *testing.T, args ...string) {
	t.Helper()

	t.Cleanup(func() {
		ctx := context.WithoutCancel(t.Context())
		if r := runAppUnder(ctx, strings.NewReader(""), append([]string{"service", "stop"}, args...)...); r.err != nil {
			t.Errorf("stopping the test's services: %v\n%s", r.err, r.combined)
		}
	})
}

// serviceRepo is a repo on a task's branch whose project declares the
// services in block, and a plain shell for their commands to run under.
func serviceRepo(t *testing.T, branch, block string) string {
	t.Helper()

	repo := testkit.TracedRepo(t, branch, "")

	t.Setenv("SHELL", "/bin/sh")

	path := filepath.Join(repo, ".f10", "instructions", "project.md")
	if err := os.WriteFile(path, []byte("---\ntracker:\n  id: DM-###\n"+block+"---\n# demo\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	t.Chdir(repo)

	// with no task on the branch, a stop has to name what it stops
	if strings.Contains(branch, "/") {
		stopAfter(t)
	}

	return repo
}

type listedRun struct {
	Service string `json:"service"`
	State   string `json:"state"`
	Port    int    `json:"port"`
	URL     string `json:"url"`
	Run     string `json:"run"`
	By      string `json:"started_by"`
	Task    struct {
		ID string `json:"id"`
	} `json:"task"`
}

// listServices is the tasks' runs, then the shared ones.
func listServices(t *testing.T) ([]listedRun, []listedRun) {
	t.Helper()

	var got struct {
		Runs   []listedRun `json:"runs"`
		Shared []listedRun `json:"shared"`
	}

	if err := json.Unmarshal([]byte(runApp(t, "service", "list", "--json").must(t)), &got); err != nil {
		t.Fatal(err)
	}

	return got.Runs, got.Shared
}

// A start, a second start, the list and the log all name one run, and a
// stop ends it.
func TestServiceStartListLogsStop(t *testing.T) {
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}

	serviceRepo(t, "DM-12/thing", fmt.Sprintf(
		"panes: {commands: background}\nservices:\n  web:\n    command: exec '%s' %s\n    port: free\n"+
			"  worker:\n    command: sleep 300\n    scope: shared\n", self, testServer))

	runs, shared := listServices(t)
	if len(runs) != 0 || len(shared) != 1 || shared[0].State != "SERVICE_STATE_NOT_STARTED" {
		t.Fatalf("before a start: runs %+v, shared %+v", runs, shared)
	}

	out := runApp(t, "service", "start", "web", "--wait").must(t)
	if !strings.Contains(out, "DM-12") || !strings.Contains(out, "ready") ||
		!strings.Contains(out, "http://localhost:") {
		t.Fatalf("start printed %q", out)
	}

	runs, _ = listServices(t)
	if len(runs) != 1 || runs[0].State != "SERVICE_STATE_READY" || runs[0].Port == 0 || runs[0].Task.ID != "DM-12" ||
		runs[0].By != "person" {
		t.Fatalf("after a start: %+v", runs)
	}

	first := runs[0]

	conn, err := net.Dial("tcp", fmt.Sprintf("127.0.0.1:%d", first.Port))
	if err != nil {
		t.Fatalf("the address does not answer: %v", err)
	}

	_ = conn.Close()

	runApp(t, "service", "start", "web", "--wait").must(t)

	if runs, _ = listServices(t); len(runs) != 1 || runs[0].Run != first.Run || runs[0].Port != first.Port {
		t.Errorf("a second start made %+v of %+v", runs, first)
	}

	if log := runApp(t, "service", "logs", "web").must(t); log != fmt.Sprintf("listening on %d\n", first.Port) {
		t.Errorf("logs = %q", log)
	}

	text := runApp(t, "service", "list").must(t)
	if !strings.Contains(text, "DM-12") || !strings.Contains(text, first.URL) || !strings.Contains(text, "shared") {
		t.Errorf("list printed %q", text)
	}

	if out := runApp(t, "service", "stop").must(t); !strings.Contains(out, "stopped") {
		t.Errorf("stop printed %q", out)
	}

	if runs, _ = listServices(t); len(runs) != 1 || runs[0].State != "SERVICE_STATE_STOPPED" {
		t.Errorf("after a stop: %+v", runs)
	}

	if _, err := net.Dial("tcp", fmt.Sprintf("127.0.0.1:%d", first.Port)); err == nil {
		t.Error("the port still answers after the stop")
	}
}

// With no name, a start runs the task's services and the shared ones, and
// a stop with no name leaves the shared ones up.
func TestServiceStartWithNoNameStartsTheSharedOnesToo(t *testing.T) {
	serviceRepo(t, "DM-13/thing",
		"panes: {commands: background}\nservices:\n  jobs:\n    command: sleep 300\n"+
			"  worker:\n    command: sleep 300\n    scope: shared\n")

	stopAfter(t, "worker")

	runApp(t, "service", "start", "--wait").must(t)

	runs, shared := listServices(t)
	if len(runs) != 1 || runs[0].State != "SERVICE_STATE_READY" || len(shared) != 1 ||
		shared[0].State != "SERVICE_STATE_READY" {
		t.Fatalf("runs %+v, shared %+v", runs, shared)
	}

	runApp(t, "service", "stop").must(t)

	runs, shared = listServices(t)
	if runs[0].State != "SERVICE_STATE_STOPPED" || shared[0].State != "SERVICE_STATE_READY" {
		t.Errorf("after a stop with no name: runs %+v, shared %+v", runs, shared)
	}

	if out := runApp(t, "service", "stop", "worker").must(t); !strings.Contains(out, "shared") {
		t.Errorf("stopping the shared one printed %q", out)
	}
}

// A port something else holds is refused with what holds it, and a command
// that ends before it is ready with its code and its log.
func TestServiceStartRefusals(t *testing.T) {
	held, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer held.Close()

	port := held.Addr().(*net.TCPAddr).Port

	serviceRepo(t, "DM-14/thing", fmt.Sprintf(
		"panes: {commands: background}\nservices:\n  web: {command: sleep 300, port: %d}\n"+
			"  broken: {command: 'echo no database; exit 4', port: free}\n", port))

	_, err = runApp(t, "service", "start", "web").outErr()
	if err == nil || !strings.Contains(err.Error(), fmt.Sprintf("web: port %d is taken", port)) {
		t.Errorf("a taken port = %v", err)
	}

	_, err = runApp(t, "service", "start", "broken", "--wait").outErr()
	if err == nil || !strings.Contains(err.Error(), "broken exited with code 4 before it was ready") ||
		!strings.Contains(err.Error(), "no database") {
		t.Errorf("a command that ended first = %v", err)
	}

	if _, err := runApp(t, "service", "start", "nope").outErr(); err == nil ||
		!strings.Contains(err.Error(), `project.md declares no "nope" under services (it declares broken, web)`) {
		t.Errorf("an unknown name = %v", err)
	}
}

// A project that declares no service is as it was: the list says so, a
// start is refused, and nothing is written.
func TestServiceInAProjectThatDeclaresNone(t *testing.T) {
	repo := serviceRepo(t, "DM-15/thing", "")

	if out := runApp(t, "service", "list").must(t); !strings.Contains(out, "declares no service") {
		t.Errorf("list printed %q", out)
	}

	if _, err := runApp(
		t,
		"service",
		"start",
	).outErr(); err == nil ||
		!strings.Contains(err.Error(), "declares no service to start") {
		t.Errorf("start = %v", err)
	}

	if _, err := os.Stat(filepath.Join(repo, ".f10", "state", "services")); err == nil {
		t.Error("a services folder was written")
	}

	if _, err := runApp(t, "service", "show", "web").outErr(); demoExit(err) != ui.ExitUsage {
		t.Errorf("show of a service never started = %v; want exit %d", err, ui.ExitUsage)
	}
}

// Finishing a task stops its services and forgets their runs, and leaves a
// shared one up.
func TestFinishStopsTheTasksServices(t *testing.T) {
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}

	repo := serviceRepo(t, "DM-16/thing", fmt.Sprintf(
		"panes: {commands: background}\nservices:\n  web:\n    command: exec '%s' %s\n    port: free\n"+
			"  worker:\n    command: sleep 300\n    scope: shared\n", self, testServer))

	stopAfter(t, "worker")

	runApp(t, "service", "start", "--wait").must(t)

	runs, _ := listServices(t)
	port := runs[0].Port

	in := finish.FinishInput{
		Storage:  storage.Root(filepath.Join(repo, ".f10")),
		Task:     ref.Ref{ID: "DM-16"},
		Services: true,
	}

	rows, notes := finish.StopServices(t.Context(), in, "")
	if len(rows) != 1 || rows[0].Label != "services" || rows[0].Value != "web stopped" || len(notes) != 0 {
		t.Fatalf("rows %+v, notes %v", rows, notes)
	}

	if _, err := net.Dial("tcp", fmt.Sprintf("127.0.0.1:%d", port)); err == nil {
		t.Error("the port still answers after the finish")
	}

	runs, shared := listServices(t)
	if len(runs) != 0 || len(shared) != 1 || shared[0].State != "SERVICE_STATE_READY" {
		t.Errorf("after the finish: runs %+v, shared %+v", runs, shared)
	}
}

// One start gives a task's service the port of a shared one started with
// it, and says which services it started.
func TestServiceStartGivesPeersTheirPortsAndSaysWhatItStarted(t *testing.T) {
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}

	serviceRepo(t, "DM-17/thing", fmt.Sprintf(
		"panes: {commands: background}\nservices:\n"+
			"  api:\n    command: 'echo renderer at $PORT_RENDERER; sleep 300'\n"+
			"  renderer:\n    command: exec '%s' %s\n    port: free\n    scope: shared\n", self, testServer))

	stopAfter(t, "renderer")

	out := runApp(t, "service", "start", "--wait").must(t)
	if strings.Count(out, "started") != 2 || strings.Contains(out, "already up") {
		t.Fatalf("the first start printed %q", out)
	}

	_, shared := listServices(t)
	if len(shared) != 1 || shared[0].Port == 0 {
		t.Fatalf("shared = %+v", shared)
	}

	want := fmt.Sprintf("renderer at %d\n", shared[0].Port)
	if log := runApp(t, "service", "logs", "api").must(t); log != want {
		t.Errorf("api's log = %q; want %q", log, want)
	}

	runApp(t, "service", "stop").must(t)

	// the shared one stayed up, so the next start names it as such
	out = runApp(t, "service", "start", "--wait").must(t)
	if strings.Count(out, "started") != 1 || strings.Count(out, "already up") != 1 {
		t.Errorf("the second start printed %q", out)
	}
}

// A service only a task's worktree declares is listed as declared for that
// task, with what a start of it would read.
func TestServiceListReadsATasksOwnDeclaration(t *testing.T) {
	repo := serviceRepo(t, "main-side", "panes: {commands: background}\nservices:\n  web: {command: sleep 300}\n")

	wt := filepath.Join(filepath.Dir(repo), "wt-dm-21")
	testkit.Git(t, repo, "worktree", "add", "-q", "-b", "DM-21/admin", wt)

	path := filepath.Join(wt, ".f10", "instructions", "project.md")
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		t.Fatal(err)
	}

	block := "---\nservices:\n  admin: {command: sleep 300}\n---\n# demo\n"
	if err := os.WriteFile(path, []byte(block), 0o600); err != nil {
		t.Fatal(err)
	}

	stopAfter(t, "--task", "DM-21")

	runApp(t, "service", "start", "admin", "--task", "DM-21", "--wait").must(t)

	var got struct {
		Runs []struct {
			Service  string `json:"service"`
			State    string `json:"state"`
			Declared bool   `json:"declared"`
		} `json:"runs"`
	}

	if err := json.Unmarshal([]byte(runApp(t, "service", "list", "--json").must(t)), &got); err != nil {
		t.Fatal(err)
	}

	states := map[string]string{}
	for _, r := range got.Runs {
		if !r.Declared {
			t.Errorf("%s reads as not declared", r.Service)
		}

		states[r.Service] = r.State
	}

	if states["admin"] != "SERVICE_STATE_READY" || states["web"] != "SERVICE_STATE_NOT_STARTED" || len(states) != 2 {
		t.Errorf("the task's services = %v", states)
	}
}
