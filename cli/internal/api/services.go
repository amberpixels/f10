package api

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/types/known/timestamppb"

	f10v1 "github.com/amberpixels/f10/cli/gen/f10/v1"
	"github.com/amberpixels/f10/cli/internal/agentctl"
	"github.com/amberpixels/f10/cli/internal/edition"
	"github.com/amberpixels/f10/cli/internal/facts"
	"github.com/amberpixels/f10/cli/internal/gitx"
	"github.com/amberpixels/f10/cli/internal/ledger"
	"github.com/amberpixels/f10/cli/internal/ref"
	"github.com/amberpixels/f10/cli/internal/services"
	"github.com/amberpixels/f10/cli/internal/target"
	"github.com/amberpixels/f10/cli/internal/taskid"
)

type serviceService struct{ sup Supervisor }

// Who asked for a start, as a run records it. Older records hold the word
// dashboard for f10 web, so it stays, and whoever prints it maps it.
const (
	byPerson    = "person"    // a command typed outside an agent's session
	byAgent     = "agent"     // a command run in an agent's session
	byDashboard = "dashboard" // a call from f10 web or another device
)

// systemdEnv is set in every process systemd starts from a unit.
const systemdEnv = "INVOCATION_ID"

// serviceSources is a project's services as one request reads them.
type serviceSources struct {
	t     *target.Target
	main  string
	place ledger.Place
	sup   services.Supervisor
	by    string
	// checkouts are the project's checkouts with each one's task, read on
	// the first ask and once: a project with no service never pays for it
	checkouts func() []services.Checkout
	// declaredIn is the services a checkout's own config declares
	declaredIn func(ctx context.Context, checkout string) ([]facts.Service, error)
	refs       func(ids []string) map[string]ledger.TaskRef
}

// servicesOf is the services of the project t is in, read for a caller
// that is not on this machine's terminal until sources says otherwise.
func servicesOf(ctx context.Context, t *target.Target) (*serviceSources, error) {
	self, err := os.Executable()
	if err != nil {
		return nil, err
	}

	main := cmp.Or(t.Layout.MainRoot, t.Layout.CheckoutRoot)
	place := ledger.Where(ctx, main)

	read := map[string][]facts.Service{}

	src := &serviceSources{
		t: t, main: main, place: place,
		by: byDashboard,
		declaredIn: func(ctx context.Context, checkout string) ([]facts.Service, error) {
			if checkout == t.Dir {
				return t.Effective.Services, nil
			}

			// a list asks once per task and once for main: read each config once
			if got, ok := read[checkout]; ok {
				return got, nil
			}

			at, err := target.At(ctx, checkout, true, "service")
			if err != nil {
				return nil, err
			}

			read[checkout] = at.Effective.Services

			return at.Effective.Services, nil
		},
		refs: func(ids []string) map[string]ledger.TaskRef { return ledger.LookupRefs(ctx, place.Project, ids) },
	}

	src.checkouts = sync.OnceValue(func() []services.Checkout {
		return checkoutsOf(ctx, main, t.Effective.IDPrefix)
	})
	src.sup = services.Supervisor{
		Reg:       services.Registry{Dir: t.Layout.StorageRoot.Services()},
		Wrapper:   []string{self, "service", "exec"},
		Listeners: services.Listeners,
		Checkouts: func(context.Context) []services.Checkout { return src.checkouts() },
		Scope:     os.Getenv(systemdEnv) != "",
	}

	return src, nil
}

// checkoutsOf is every checkout of the project at main with the task its
// branch names, "" for a branch of no task.
func checkoutsOf(ctx context.Context, main, prefix string) []services.Checkout {
	wts, err := gitx.Worktrees(ctx, main)
	if err != nil || len(wts) == 0 {
		return []services.Checkout{{Path: main}}
	}

	out := make([]services.Checkout, 0, len(wts))

	// the main checkout too: a task can be worked on there, with no worktree
	for _, wt := range wts {
		c := services.Checkout{Path: wt.Path}

		if r, err := (ref.Lookup{Prefix: prefix, Dir: wt.Path, NoSession: true}).Find(ctx, ""); err == nil {
			c.Task = r.Head().ID
		}

		out = append(out, c)
	}

	return out
}

// checkoutOfTask is the worktree whose branch is task's.
func (src *serviceSources) checkoutOfTask(task string) (string, bool) {
	for _, c := range src.checkouts() {
		if c.Task != "" && strings.EqualFold(c.Task, task) {
			return c.Path, true
		}
	}

	return "", false
}

// taskNumber is the task's tracker number, 0 for a transient one.
func taskNumber(task string) int {
	if taskid.IsTransient(task) {
		return 0
	}

	_, number, ok := taskid.Parse(task)
	if !ok {
		return 0
	}

	n, _ := strconv.Atoi(number)

	return n
}

// serviceURL is a port's address on this machine.
func serviceURL(port int) string {
	if port <= 0 {
		return ""
	}

	return "http://localhost:" + strconv.Itoa(port)
}

func (src *serviceSources) taskRef(task string, refs map[string]ledger.TaskRef) *f10v1.TaskRef {
	if task == "" {
		return nil
	}

	if r, ok := refs[task]; ok {
		return &f10v1.TaskRef{Id: r.ID, Title: r.Title, Url: r.URL, ApiUrl: r.APIURL}
	}

	return &f10v1.TaskRef{Id: task}
}

var serviceStates = map[string]f10v1.ServiceState{
	services.StateStarting: f10v1.ServiceState_SERVICE_STATE_STARTING,
	services.StateReady:    f10v1.ServiceState_SERVICE_STATE_READY,
	services.StateExited:   f10v1.ServiceState_SERVICE_STATE_EXITED,
	services.StateStopped:  f10v1.ServiceState_SERVICE_STATE_STOPPED,
	services.StateGone:     f10v1.ServiceState_SERVICE_STATE_GONE,
}

// runOf is a run as the API gives it.
//
//nolint:lostfield // the wrapper's pids and the lock stay on this machine
func (src *serviceSources) runOf(run services.Run, declared bool, refs map[string]ledger.TaskRef) *f10v1.ServiceRun {
	out := &f10v1.ServiceRun{
		Service: run.Service, Task: src.taskRef(run.Task, refs),
		State: serviceStates[run.State.State], Port: int32(run.Port), //nolint:gosec // a port number
		Url: serviceURL(run.Port), Run: run.ID, StartedBy: run.By,
		StartedAt: timestamppb.New(run.Started), ExitCode: int32(run.State.Code), //nolint:gosec // an exit code
		Note: run.State.Note, Checkout: run.Checkout, Declared: declared,
	}

	if !run.State.At.IsZero() {
		out.StateAt = timestamppb.New(run.State.At)
	}

	return out
}

// notStarted is a declared service nobody started for task, with the port
// it would take where that is known ahead of the start.
//
//nolint:lostfield // a row for a service with no run: only its name, task and port are known
func (src *serviceSources) notStarted(
	svc facts.Service,
	task string,
	refs map[string]ledger.TaskRef,
) *f10v1.ServiceRun {
	out := &f10v1.ServiceRun{
		Service: svc.Name, Task: src.taskRef(task, refs),
		State: f10v1.ServiceState_SERVICE_STATE_NOT_STARTED, Declared: true,
	}

	if port, ok := svc.PortFor(taskNumber(task)); ok {
		out.Port, out.Url = int32(port), serviceURL(port) //nolint:gosec // a port number
	}

	if svc.Shared {
		out.Checkout = src.main
	} else if dir, ok := src.checkoutOfTask(task); ok {
		out.Checkout = dir
	}

	return out
}

func (s *serviceService) ListServices(
	ctx context.Context, req *connect.Request[f10v1.ListServicesRequest],
) (*connect.Response[f10v1.ListServicesResponse], error) {
	m := req.Msg

	ctx, src, err := s.sources(ctx, req, m.GetProject(), m.GetCaller())
	if err != nil {
		return nil, err
	}

	out, err := src.list(ctx, strings.TrimSpace(m.GetTask()))
	if err != nil {
		return nil, err
	}

	return connect.NewResponse(out), nil
}

// list is the project's services, narrowed to task when it names one. A
// project that declares none and ran none answers empty and reads nothing.
func (src *serviceSources) list(ctx context.Context, task string) (*f10v1.ListServicesResponse, error) {
	out := &f10v1.ListServicesResponse{}

	runs, err := src.sup.Reg.List()
	if err != nil {
		return nil, err
	}

	// the tasks listed: the one asked for, else every task with a run
	var tasks []string

	if task != "" {
		tasks = []string{task}
	} else {
		for _, r := range runs {
			if r.Task != "" && !slices.Contains(tasks, r.Task) {
				tasks = append(tasks, r.Task)
			}
		}
	}

	// the shared services are main's, and a task's are its own checkout's,
	// which is the config a start of them reads
	shared := src.declaredAt(ctx, src.main)
	declared := slices.Clone(shared)
	own := map[string][]facts.Service{}

	for _, id := range tasks {
		own[id] = shared

		if dir, ok := src.checkoutOfTask(id); ok {
			own[id] = src.declaredAt(ctx, dir)
		}

		for _, d := range own[id] {
			if !d.Shared && !slices.ContainsFunc(declared, func(x facts.Service) bool { return x.Name == d.Name }) {
				declared = append(declared, d)
			}
		}
	}

	if len(declared) == 0 && len(runs) == 0 {
		return out, nil
	}

	runs = src.reap(ctx, runs)

	for _, d := range declared {
		out.Declared = append(out.Declared, &f10v1.ServiceDecl{
			Name: d.Name, Command: d.Command, Shared: d.Shared, Port: d.PortKind,
		})
	}

	var outside []services.Outside

	if listeners, err := services.Listeners(ctx); err != nil {
		out.Notes = append(
			out.Notes,
			"the listening ports could not be read, so nothing started outside "+
				edition.From(ctx).CLI()+" is listed: "+err.Error(),
		)
	} else {
		outside = services.Outsiders(listeners, runs, src.checkouts(), agentctl.IsAgent)
	}

	ids := slices.Clone(tasks)
	for _, o := range outside {
		ids = append(ids, o.Checkout.Task)
	}

	refs := src.refs(ids)

	isDeclared := func(in []facts.Service, name string, shared bool) bool {
		return slices.ContainsFunc(in, func(d facts.Service) bool { return d.Name == name && d.Shared == shared })
	}

	current := func(key, name string) (services.Run, bool) {
		i := slices.IndexFunc(runs, func(r services.Run) bool { return r.Key() == key && r.Service == name })
		if i < 0 {
			return services.Run{}, false
		}

		return runs[i], true
	}

	for _, id := range tasks {
		for _, d := range own[id] {
			if d.Shared {
				continue
			}

			if run, ok := current(id, d.Name); ok {
				out.Runs = append(out.Runs, src.runOf(run, true, refs))
			} else {
				out.Runs = append(out.Runs, src.notStarted(d, id, refs))
			}
		}

		for _, r := range runs {
			if r.Task == id && !isDeclared(own[id], r.Service, false) {
				out.Runs = append(out.Runs, src.runOf(r, false, refs))
			}
		}
	}

	for _, d := range shared {
		if !d.Shared {
			continue
		}

		if run, ok := current(services.SharedKey, d.Name); ok {
			out.Shared = append(out.Shared, src.runOf(run, true, refs))
		} else {
			out.Shared = append(out.Shared, src.notStarted(d, "", refs))
		}
	}

	for _, r := range runs {
		if r.Task == "" && !isDeclared(shared, r.Service, true) {
			out.Shared = append(out.Shared, src.runOf(r, false, refs))
		}
	}

	for _, o := range outside {
		if task != "" && !strings.EqualFold(o.Checkout.Task, task) {
			continue
		}

		out.Outside = append(out.Outside, &f10v1.OutsideServer{
			Task: src.taskRef(o.Checkout.Task, refs), Port: int32(o.Port), //nolint:gosec // a port number
			Url: serviceURL(o.Port), Pid: int32(o.PID), Command: o.Command, Dir: o.Dir, //nolint:gosec // a pid
		})
	}

	return out, nil
}

// declaredAt is the services checkout's config declares, none when it
// cannot be read: a list still shows what runs.
func (src *serviceSources) declaredAt(ctx context.Context, checkout string) []facts.Service {
	got, err := src.declaredIn(ctx, checkout)
	if err != nil {
		return nil
	}

	return got
}

// quiet reports a project with nothing to show without reading a checkout:
// its main checkout declares no service and no service ever ran in it. A
// service only a worktree declares is then shown once it is started.
func (src *serviceSources) quiet(ctx context.Context) bool {
	if len(src.declaredAt(ctx, src.main)) > 0 {
		return false
	}

	runs, err := src.sup.Reg.List()

	return err == nil && len(runs) == 0
}

// reap stops a run whose checkout is gone, since nothing can finish its
// task any more, and forgets one that is not up there.
func (src *serviceSources) reap(ctx context.Context, runs []services.Run) []services.Run {
	return slices.DeleteFunc(runs, func(r services.Run) bool {
		if _, err := os.Stat(r.Checkout); err == nil {
			return false
		}

		if r.Up() {
			_, _ = src.sup.Stop(ctx, r)
		}

		if got, ok := src.sup.Reg.Load(r.ID); ok && !got.Live {
			_ = src.sup.Reg.Forget(got)
		}

		return true
	})
}

// wanted is one service a request names, with where it runs.
type wanted struct {
	svc      facts.Service
	task     string // "" for a shared one
	checkout string
}

// resolve reads the services a start names: with none named, every service
// of the task and every shared one. The command comes from the config of
// the checkout the service runs in.
func (src *serviceSources) resolve(ctx context.Context, task string, names []string) ([]wanted, error) {
	shared, err := src.declaredIn(ctx, src.main)
	if err != nil {
		return nil, err
	}

	var (
		own      []facts.Service
		checkout string
	)

	if task != "" {
		dir, ok := src.checkoutOfTask(task)
		if !ok {
			return nil, failedPrecondition(fmt.Sprintf(
				"task %s has no worktree in this project, so nothing of it can run here", task))
		}

		checkout = dir

		if own, err = src.declaredIn(ctx, dir); err != nil {
			return nil, err
		}
	}

	pick := func(name string) (wanted, error) {
		for _, d := range own {
			if d.Name == name && !d.Shared {
				return wanted{svc: d, task: task, checkout: checkout}, nil
			}
		}

		for _, d := range shared {
			if d.Name == name && d.Shared {
				return wanted{svc: d, checkout: src.main}, nil
			}
		}

		if slices.ContainsFunc(shared, func(d facts.Service) bool { return d.Name == name }) {
			return wanted{}, invalid(fmt.Sprintf(
				"service %s runs once per task, and the request names no task: pass --task <id>", name))
		}

		return wanted{}, invalid(fmt.Sprintf("project.md declares no %q under services (it declares %s)",
			name, cmp.Or(serviceNames(append(slices.Clone(own), shared...)), "none")))
	}

	var out []wanted

	if len(names) == 0 {
		// the shared ones first: a task's service leans on them, never the reverse
		for _, d := range shared {
			if d.Shared {
				out = append(out, wanted{svc: d, checkout: src.main})
			}
		}

		for _, d := range own {
			if !d.Shared {
				out = append(out, wanted{svc: d, task: task, checkout: checkout})
			}
		}

		if len(out) == 0 {
			return nil, invalid("the project declares no service to start: add `services:` to its project.md")
		}

		return out, nil
	}

	for _, name := range names {
		w, err := pick(strings.TrimSpace(name))
		if err != nil {
			return nil, err
		}

		out = append(out, w)
	}

	slices.SortStableFunc(out, func(a, b wanted) int {
		return cmp.Compare(btoi(!a.svc.Shared), btoi(!b.svc.Shared))
	})

	return out, nil
}

func btoi(b bool) int {
	if b {
		return 1
	}

	return 0
}

func serviceNames(all []facts.Service) string {
	var names []string

	for _, d := range all {
		if !slices.Contains(names, d.Name) {
			names = append(names, d.Name)
		}
	}

	slices.Sort(names)

	return strings.Join(names, ", ")
}

func failedPrecondition(msg string) error {
	return connect.NewError(connect.CodeFailedPrecondition, errors.New(msg))
}

func (src *serviceSources) request(w wanted) services.StartRequest {
	return services.StartRequest{
		Service: w.svc, Task: w.task, Number: taskNumber(w.task), Checkout: w.checkout, By: src.by,
		Project: src.place.Project, ProjectLocal: src.place.ProjectLocal, Main: src.main,
	}
}

// requests is a start request per wanted service, each with its port
// settled and the ports of the others. So a command reads PORT_<NAME> of
// every service of the same start, whichever starts first. A shared
// service is given only the shared ones, since it serves every task. Two
// services that settle on one port are refused before either starts.
func (src *serviceSources) requests(ctx context.Context, want []wanted) ([]services.StartRequest, error) {
	reqs := make([]services.StartRequest, len(want))

	for i, w := range want {
		reqs[i] = src.request(w)

		port, err := src.sup.Port(ctx, reqs[i])
		if err != nil {
			return nil, err
		}

		reqs[i].Port = port

		for _, other := range reqs[:i] {
			// a service named twice is one run
			if port != 0 && other.Port == port && other.Service.Name != w.svc.Name {
				return nil, &services.TakenError{
					Service: w.svc.Name, Port: port, Given: other.Service.Name, Task: other.Task,
				}
			}
		}
	}

	for i := range reqs {
		for j, other := range reqs {
			if i == j || other.Port == 0 || (want[i].svc.Shared && !want[j].svc.Shared) {
				continue
			}

			if reqs[i].Peers == nil {
				reqs[i].Peers = map[string]int{}
			}

			reqs[i].Peers[other.Service.Name] = other.Port
		}
	}

	return reqs, nil
}

// maxWait bounds how long one call waits for services to be ready.
const maxWait = 10 * time.Minute

func waitOf(seconds int32) time.Duration {
	return min(time.Duration(seconds)*time.Second, maxWait)
}

func (s *serviceService) StartService(
	ctx context.Context, req *connect.Request[f10v1.StartServiceRequest],
) (*connect.Response[f10v1.StartServiceResponse], error) {
	m := req.Msg

	ctx, src, err := s.sources(ctx, req, m.GetProject(), m.GetCaller())
	if err != nil {
		return nil, err
	}

	task := strings.TrimSpace(m.GetTask())

	want, err := src.resolve(ctx, task, m.GetServices())
	if err != nil {
		return nil, err
	}

	var (
		started []services.Run
		fresh   []string
	)

	reqs, err := src.requests(ctx, want)
	if err != nil {
		return nil, startError(err)
	}

	for _, req := range reqs {
		run, isNew, err := src.sup.Start(ctx, req)
		if err != nil {
			return nil, startError(err)
		}

		started = append(started, run)

		if isNew {
			fresh = append(fresh, run.ID)
		}
	}

	started, err = src.await(ctx, started, waitOf(m.GetWaitSeconds()))
	if err != nil {
		return nil, err
	}

	return connect.NewResponse(&f10v1.StartServiceResponse{Runs: src.runsOf(started), Started: fresh}), nil
}

// startError is a refused start as the API answers it: a taken port is the
// state of the machine, not a bad request.
func startError(err error) error {
	if _, ok := errors.AsType[*services.TakenError](err); ok {
		return failedPrecondition(err.Error())
	}

	return err
}

// await waits for each run to be ready, when wait is set. One that ended or
// ran out of time refuses the call with its state and its log's last lines.
func (src *serviceSources) await(ctx context.Context, runs []services.Run, wait time.Duration) ([]services.Run, error) {
	if wait <= 0 {
		return runs, nil
	}

	for i, r := range runs {
		got, err := src.sup.Await(ctx, r.ID, wait)
		if errors.Is(err, services.ErrNotReady) {
			return nil, failedPrecondition(notReady(got, wait, lastLines(src.sup.Reg.LogPath(got.ID), 15)))
		}

		if err != nil {
			return nil, err
		}

		runs[i] = got
	}

	return runs, nil
}

func notReady(run services.Run, wait time.Duration, log string) string {
	what := fmt.Sprintf("%s is not ready after %s", run.Service, wait)

	switch run.State.State {
	case services.StateExited:
		what = fmt.Sprintf("%s exited with code %d before it was ready", run.Service, run.State.Code)
	case services.StateStopped:
		what = run.Service + " was stopped before it was ready"
	case services.StateGone:
		what = run.Service + " is gone: its wrapper ended with no last word"
	}

	if log == "" {
		return what + ", and it logged nothing"
	}

	return what + "; its log ends:\n" + log
}

// lastLines is the last n lines of the file at path, "" for none.
func lastLines(path string, n int) string {
	raw, err := os.ReadFile(path)
	if err != nil {
		return ""
	}

	lines := strings.Split(strings.TrimRight(string(raw), "\n"), "\n")
	if len(lines) > n {
		lines = lines[len(lines)-n:]
	}

	return strings.Join(lines, "\n")
}

func (src *serviceSources) runsOf(runs []services.Run) []*f10v1.ServiceRun {
	var ids []string
	for _, r := range runs {
		ids = append(ids, r.Task)
	}

	refs := src.refs(ids)
	out := make([]*f10v1.ServiceRun, 0, len(runs))

	for _, r := range runs {
		out = append(out, src.runOf(r, true, refs))
	}

	return out
}

// standing is the runs a stop or a restart names: with none named, every
// run of the task that is up, and never a shared one.
func (src *serviceSources) standing(task string, names []string) ([]services.Run, error) {
	all, err := src.sup.Reg.List()
	if err != nil {
		return nil, err
	}

	var out []services.Run

	if len(names) == 0 {
		if task == "" {
			return nil, invalid("name the shared services to stop, or pass a task")
		}

		for _, r := range all {
			if strings.EqualFold(r.Task, task) && r.Up() {
				out = append(out, r)
			}
		}

		return out, nil
	}

	for _, name := range names {
		name = strings.TrimSpace(name)

		// the task's own run first, then a shared one of that name
		i := slices.IndexFunc(all, func(r services.Run) bool {
			return r.Service == name && task != "" && strings.EqualFold(r.Task, task)
		})
		if i < 0 {
			i = slices.IndexFunc(all, func(r services.Run) bool { return r.Service == name && r.Task == "" })
		}

		if i < 0 {
			return nil, connect.NewError(connect.CodeNotFound, fmt.Errorf("%s was never started here", name))
		}

		out = append(out, all[i])
	}

	return out, nil
}

func (s *serviceService) StopService(
	ctx context.Context, req *connect.Request[f10v1.StopServiceRequest],
) (*connect.Response[f10v1.StopServiceResponse], error) {
	m := req.Msg

	ctx, src, err := s.sources(ctx, req, m.GetProject(), m.GetCaller())
	if err != nil {
		return nil, err
	}

	runs, err := src.standing(strings.TrimSpace(m.GetTask()), m.GetServices())
	if err != nil {
		return nil, err
	}

	stopped, err := src.stopAll(ctx, runs)
	if err != nil {
		return nil, err
	}

	return connect.NewResponse(&f10v1.StopServiceResponse{Runs: stopped}), nil
}

// stopAll stops each run, and names a process a stop left on its port.
func (src *serviceSources) stopAll(ctx context.Context, runs []services.Run) ([]*f10v1.ServiceRun, error) {
	var ended []services.Run

	left := map[string]string{}

	for _, r := range runs {
		st, err := src.sup.Stop(ctx, r)
		if err != nil {
			return nil, err
		}

		ended = append(ended, st.Run)

		if st.Left != nil {
			left[st.Run.ID] = fmt.Sprintf(
				"%s (pid %d) still listens on port %d",
				st.Left.Command,
				st.Left.PID,
				st.Left.Port,
			)
		}
	}

	out := src.runsOf(ended)
	for _, r := range out {
		if note := left[r.GetRun()]; note != "" {
			r.Note = note
		}
	}

	return out, nil
}

func (s *serviceService) RestartService(
	ctx context.Context, req *connect.Request[f10v1.RestartServiceRequest],
) (*connect.Response[f10v1.RestartServiceResponse], error) {
	m := req.Msg

	ctx, src, err := s.sources(ctx, req, m.GetProject(), m.GetCaller())
	if err != nil {
		return nil, err
	}

	task := strings.TrimSpace(m.GetTask())

	runs, err := src.standing(task, m.GetServices())
	if err != nil {
		return nil, err
	}

	var next []services.Run

	for _, r := range runs {
		want, err := src.resolve(ctx, r.Task, []string{r.Service})
		if err != nil {
			return nil, err
		}

		run, err := src.sup.Restart(ctx, r, src.request(want[0]))
		if err != nil {
			return nil, startError(err)
		}

		next = append(next, run)
	}

	next, err = src.await(ctx, next, waitOf(m.GetWaitSeconds()))
	if err != nil {
		return nil, err
	}

	return connect.NewResponse(&f10v1.RestartServiceResponse{Runs: src.runsOf(next)}), nil
}

// logChunk is the most log text one response carries.
const logChunk = 32 << 10

// logPoll is how often a followed log is read for more.
var logPoll = 300 * time.Millisecond

func (s *serviceService) WatchServiceLogs(
	ctx context.Context, req *connect.Request[f10v1.WatchServiceLogsRequest],
	stream *connect.ServerStream[f10v1.WatchServiceLogsResponse],
) error {
	m := req.Msg

	ctx, src, err := s.sources(ctx, req, m.GetProject(), m.GetCaller())
	if err != nil {
		return err
	}

	name := strings.TrimSpace(m.GetService())
	reg := src.sup.Reg

	// the task's own run first, then a shared one of that name
	current := func() (services.Run, bool) {
		if task := strings.TrimSpace(m.GetTask()); task != "" {
			if run, ok := reg.Current(task, name); ok {
				return run, true
			}
		}

		return reg.Current(services.SharedKey, name)
	}

	run, ok := current()
	if !ok {
		return connect.NewError(
			connect.CodeNotFound,
			fmt.Errorf("%s was never started here, so it has no log", name),
		)
	}

	offset := m.GetOffset()

	switch m.GetRun() {
	case run.ID:
	case "":
		offset = tailOffset(reg.LogPath(run.ID), int(m.GetTail()))
	default:
		// the client followed an earlier run: the service was started again
		// since, and its new log is read from its first line
		offset = 0
	}

	// a client that holds run knows its place in it
	placed := m.GetRun() == run.ID

	for {
		text, next, err := readLog(reg.LogPath(run.ID), offset)
		if err != nil {
			return err
		}

		// an empty log sends its place too, or a client that reconnects
		// starts over and misses what was written meanwhile
		if text != "" || (!placed && m.GetFollow()) {
			offset, placed = next, true

			if err := stream.Send(
				&f10v1.WatchServiceLogsResponse{Text: text, Run: run.ID, Offset: offset},
			); err != nil {
				return err
			}

			continue
		}

		if !m.GetFollow() {
			return nil
		}

		select {
		case <-ctx.Done():
			return nil
		case <-time.After(logPoll):
		}

		// a restart is a new run with a new log: follow it from its start
		if now, ok := current(); ok && now.ID != run.ID {
			run, offset = now, 0
		}
	}
}

func (s *serviceService) sources(
	ctx context.Context, req connect.AnyRequest, project string, caller *f10v1.CallerContext,
) (context.Context, *serviceSources, error) {
	ctx, c := withCaller(ctx, req, caller)

	t, err := callerTarget(ctx, s.sup, project, c, "service")
	if err != nil {
		return ctx, nil, err
	}

	src, err := servicesOf(ctx, t)
	if err != nil {
		return ctx, nil, err
	}

	switch {
	case c.GetSession() != "":
		src.by = byAgent
	case c != nil:
		src.by = byPerson
	}

	return ctx, src, nil
}

// readLog is the log's text from offset, at most a chunk, and the offset
// after it. A log shorter than offset was moved aside, so it reads from
// its start.
func readLog(path string, offset int64) (string, int64, error) {
	f, err := os.Open(path)
	if errors.Is(err, os.ErrNotExist) {
		return "", offset, nil
	}

	if err != nil {
		return "", offset, err
	}
	defer f.Close()

	fi, err := f.Stat()
	if err != nil {
		return "", offset, err
	}

	if fi.Size() < offset {
		offset = 0
	}

	buf := make([]byte, logChunk)

	n, err := f.ReadAt(buf, offset)
	if err != nil && !errors.Is(err, io.EOF) {
		return "", offset, err
	}

	// a chunk never ends inside a character
	text := strings.ToValidUTF8(string(trimPartialRune(buf[:n])), "\uFFFD")

	return text, offset + int64(len(trimPartialRune(buf[:n]))), nil
}

// trimPartialRune drops a multi-byte character cut by the chunk's end.
func trimPartialRune(b []byte) []byte {
	for i := 1; i <= 3 && i <= len(b); i++ {
		c := b[len(b)-i]
		if c < 0x80 {
			return b
		}

		if c >= 0xC0 {
			need := 2
			if c >= 0xF0 {
				need = 4
			} else if c >= 0xE0 {
				need = 3
			}

			if i < need {
				return b[:len(b)-i]
			}

			return b
		}
	}

	return b
}

// tailOffset is where the last n lines of the log at path start, 0 for a
// log to read from its first line.
func tailOffset(path string, n int) int64 {
	if n <= 0 {
		return 0
	}

	raw, err := os.ReadFile(path)
	if err != nil {
		return 0
	}

	i := len(raw)
	if i > 0 && raw[i-1] == '\n' {
		i--
	}

	for ; n > 0 && i > 0; n-- {
		i = strings.LastIndexByte(string(raw[:i]), '\n')
		if i < 0 {
			return 0
		}
	}

	return int64(i + 1)
}
