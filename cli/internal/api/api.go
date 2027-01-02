// Package api serves f10's control plane as Connect services: the f10.v1
// handlers over the core packages, and the agents.v1 ones from the agents
// core, on one mux the daemon mounts on its socket.
package api

import (
	"context"
	"net/http"

	f10v1 "github.com/amberpixels/f10/cli/gen/f10/v1"
	"github.com/amberpixels/f10/cli/gen/f10/v1/f10v1connect"
	"github.com/amberpixels/f10/cli/internal/agents/agentsrpc"
	"github.com/amberpixels/f10/cli/internal/daemon"
	"github.com/amberpixels/f10/cli/internal/edition"
	"github.com/amberpixels/f10/cli/internal/follow"
	"github.com/amberpixels/f10/cli/internal/projectname"
	"github.com/amberpixels/f10/cli/internal/shell"
	"github.com/amberpixels/f10/cli/internal/taskfiles"
)

// Supervisor is what the handlers need of the daemon: who it is, the drives
// and watches it runs, and the session environment Herdr calls run under,
// which a local caller's session replaces.
type Supervisor interface {
	Status() daemon.Status
	WatchProject(root, dir string, env []string) (string, error)
	RunDrive(spec daemon.DriveSpec) (daemon.Started, error)
	ResumeDrive(root, dir string, env []string, n int) (daemon.Started, error)
	// Unqueue drops the starts waiting for a refresh whose command line names accepts
	Unqueue(root string, names func(argv []string) bool) int
	// Nudge runs the watch pass of the project at root now, held to one per
	// interval: a request there just merged, closed or turned red
	Nudge(root, worktree, event string, pass bool)
	// Working counts work done for no call as one in flight until the func
	// it returns runs, so a drain waits for it and the status names it
	Working(what string) func()
	// Background is a context for work that outlives its call, ended with the
	// daemon. A daemon that is draining refuses with daemon.ErrStopping
	Background(what string) (context.Context, func(), error)
	// ReconcileRemote has the tailnet listener follow its setting now
	ReconcileRemote()
	SessionEnv() []string
	Remember(env []string)
	// StateDir is where the daemon keeps its files, "" for none
	StateDir() string
}

// Handler is every service on one mux, over sup.
func Handler(sup Supervisor) http.Handler {
	mux := http.NewServeMux()
	opts := errorOptions()

	mux.Handle(f10v1connect.NewRunServiceHandler(&runService{sup: sup}, opts...))
	mux.Handle(f10v1connect.NewTaskServiceHandler(&taskService{sup: sup}, opts...))
	mux.Handle(f10v1connect.NewBoardServiceHandler(&boardService{sup: sup}, opts...))
	// one poller, so Now's check and a followed page share a read
	days := &dayService{
		sup:    sup,
		poller: &follow.Poller{Work: func() func() { return sup.Working("reading the host") }},
	}
	// one watch, so a call and an open page tell a change once
	watch := &settingsWatch{sup: sup}

	mux.Handle(f10v1connect.NewEventServiceHandler(&eventService{days: days, settings: watch}, opts...))
	mux.Handle(f10v1connect.NewArtifactServiceHandler(&artifactService{sup: sup, kinds: taskfiles.All()}, opts...))
	mux.Handle(f10v1connect.NewRecordServiceHandler(&recordService{sup: sup}, opts...))
	mux.Handle(f10v1connect.NewExplainServiceHandler(newExplainService(sup), opts...))
	mux.Handle(
		f10v1connect.NewProjectServiceHandler(
			&projectService{sup: sup, watch: watch, names: &projectname.Store{Dir: sup.StateDir()}},
			opts...),
	)
	mux.Handle(f10v1connect.NewDayServiceHandler(days, opts...))
	mux.Handle(f10v1connect.NewNowServiceHandler(days, opts...))
	mux.Handle(f10v1connect.NewBundleServiceHandler(&bundleService{sup: sup}, opts...))
	mux.Handle(f10v1connect.NewServiceServiceHandler(&serviceService{sup: sup}, opts...))

	agentsrpc.Mount(mux, agentsrpc.Options{
		Deliverer: deliverer(sup),
		Session: func(ctx context.Context, env []string) context.Context {
			return inSession(shell.WithEnv(ctx, env), sup, &f10v1.CallerContext{Env: env}, nil)
		},
		Links: askLinks,
	}, opts...)

	return edition.Middleware(mux)
}
