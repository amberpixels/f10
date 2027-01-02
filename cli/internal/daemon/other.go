//go:build !unix

package daemon

import (
	"context"
	"errors"
	"log"
	"net/http"
	"time"
)

// Supported reports whether this platform runs a daemon; elsewhere drive
// runs in the foreground.
const Supported = false

// ExitDrained is a drive's exit when it stopped for an upgrade.
const ExitDrained = 6

var errUnsupported = errors.New("the f10 daemon needs a unix system")

// ErrRunning is a second daemon finding the first one running.
var ErrRunning = errors.New("an f10 daemon is already running")

// A Server is unsupported here.
type Server struct {
	Dir, Version          string
	Child                 func(argv []string) (string, []string)
	Idle, DrainWait, Tick time.Duration
	Log                   *log.Logger
	Handler               func(s *Server) http.Handler
	Key                   func(argv []string) string
	Remote                RemoteListener
	Local                 LocalListener
	Service               bool
}

// Serve refuses: there is no daemon on this platform.
func (*Server) Serve(context.Context) error { return errUnsupported }

// An Ensurer is unsupported here.
type Ensurer struct {
	Dir, Version         string
	Spawn                func(context.Context) error
	Follow               bool
	Draining, Kept       func(running string)
	Waiting              func(line string)
	StartWait, DrainWait time.Duration
}

// Ensure refuses: drive runs in the foreground on this platform.
func (*Ensurer) Ensure(context.Context) (Info, error) { return Info{}, errUnsupported }

// FindLog finds nothing: no daemon wrote one.
func FindLog(string, string, int) string { return "" }

// Status, WatchProject, RunDrive, ResumeDrive, SessionEnv and Remember have nothing
// to report or run on this platform.
func (*Server) Status() Status { return Status{} }

func (*Server) WatchProject(string, string, []string) (string, error) { return "", errUnsupported }

func (*Server) RunDrive(DriveSpec) (Started, error) { return Started{}, errUnsupported }

// Working counts nothing where no daemon runs.
func (*Server) Working(string) func() { return func() {} }

// Background refuses: no daemon outlives a call on this platform.
func (*Server) Background(string) (context.Context, func(), error) { return nil, nil, errUnsupported }

// Nudge wakes nothing where no daemon runs.
func (*Server) Nudge(string, string, string, bool) {}

// Unqueue drops nothing where no daemon runs.
func (*Server) Unqueue(string, func([]string) bool) int { return 0 }

func (*Server) ResumeDrive(string, string, []string, int) (Started, error) {
	return Started{}, errUnsupported
}

// ReconcileRemote has no listener to change where no daemon runs.
func (*Server) ReconcileRemote() {}

func (*Server) SessionEnv() []string { return nil }

func (*Server) Remember([]string) {}

func (s *Server) StateDir() string { return s.Dir }

// A QueuedStart is a start waiting for the daemon's refresh.
type QueuedStart struct {
	Dir  string
	Args []string
}

// Queued is empty where no daemon runs.
func Queued(string) (string, []QueuedStart) { return "", nil }
