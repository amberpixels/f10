//go:build unix

package daemon

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/reflect/protoregistry"

	"github.com/amberpixels/f10/cli/gen/f10/v1/f10v1connect"
	"github.com/amberpixels/f10/cli/internal/drivestore"
	"github.com/amberpixels/f10/cli/internal/edition"
)

// Supported reports whether this platform runs a daemon; elsewhere drive
// runs in the foreground.
const Supported = true

// ExitDrained is a drive's exit when it stopped for an upgrade, to be
// resumed by the next daemon.
const ExitDrained = 6

// ErrRunning is a second daemon finding the first one's lease held.
var ErrRunning = errors.New("an f10 daemon is already running")

// A Server supervises drive processes for one user.
type Server struct {
	Dir     string // the run dir
	Version string
	// Child is the command a drive's argv runs as: by default the daemon's
	// own binary, `start --foreground <argv>`.
	Child func(argv []string) (string, []string)
	// Pass is the command one watch pass runs as in a project's main
	// checkout: by default the daemon's own binary, `watch --pass`.
	Pass       func(dir string) (string, []string)
	WatchEvery time.Duration // how often each watched project gets a pass
	NudgeEvery time.Duration // the least time between two passes a nudge starts
	Idle       time.Duration // no drive, no watched project and no call this long: exit
	DrainWait  time.Duration // how long a drain waits for drives before SIGTERM
	Tick       time.Duration // how often idleness is checked
	// PassDeadline ends a watch pass that runs longer, and PassGrace is how
	// long its group has between SIGTERM and SIGKILL
	PassDeadline, PassGrace time.Duration
	// RefreshQuiet is how often the daemon checks its binary for a rebuild.
	RefreshQuiet time.Duration
	// HandOverGrace is how long a daemon that handed batches over keeps its
	// socket once they drained: a client that kept it a moment ago may still
	// be making its call.
	HandOverGrace time.Duration
	// HandOver starts the newer release's daemon from its binary when a
	// refresh has work to hand over. By default it is startNewer.
	HandOver func(ctx context.Context, exe, dir string) error
	Log      *log.Logger
	// Handler is the API the socket serves, built over this server; the
	// daemon command passes the Connect handlers, a test its own.
	Handler func(s *Server) http.Handler
	// Key is the attach key of a drive's arguments, "" for a drive that must
	// start its own process (one given answers).
	Key func(argv []string) string
	// Remote is the tailnet listener, nil for the socket alone. While its
	// setting is on the daemon never idles out.
	Remote RemoteListener
	// Local is the loopback listener f10 web opens, nil for none. It
	// is bound on the first ask, never at start.
	Local LocalListener
	// Service is a daemon launchd or systemd keeps: it never idles out, and
	// while another daemon holds the lease it waits to take over.
	Service bool
	// AwaitLease is how long a plain daemon waits for a held lease before it
	// gives up: one a newer client starts while an older daemon drains.
	AwaitLease time.Duration
	// Router delivers ledger events to panes on each DeliverEvery. Nil
	// delivers nothing.
	Router       Router
	DeliverEvery time.Duration
	// Binary is the daemon's own executable, watched for a rebuild in place.
	// "" watches nothing, and by default it is os.Executable.
	Binary string

	mu       sync.Mutex
	runs     []*child
	watches  []*watcher
	last     time.Time
	started  time.Time
	draining bool
	drained  []drained
	ln       net.Listener
	http     *http.Server
	api      http.Handler  // what both listeners serve
	remote   *remoteServer // the tailnet listener, nil while none is bound
	rmu      sync.Mutex    // one reconcile at a time, so a tick never undoes an off
	remoteAt RemoteState
	local    *localServer // the loopback listener, nil until f10 web asks
	lmu      sync.Mutex   // guards local and localWhy, so one bind runs at a time
	localWhy string       // why the last bind failed, so it is logged once
	session  []string     // the newest local session's environment
	calls    int          // calls in flight, an event stream among them
	// waits are the calls in flight that end by themselves, such as a
	// finish, and the work done for no call: what a drain waits for
	waits map[*PendingCall]struct{}
	// streams are the streams open over the socket, whose clients ask the
	// next daemon again and never start one
	streams int
	// drainSince is when the drain began, and callsBy when its wait for the
	// calls ends, zero until that wait begins
	drainSince, callsBy time.Time
	ctx                 context.Context //nolint:containedctx // the serve call's, for the drives it starts
	// background is Background's context, nil until the first ask
	background    context.Context //nolint:containedctx // it outlives the call that asked
	endBackground context.CancelFunc
	behind        sync.WaitGroup
	stop          chan stopMode
	escalate      chan struct{} // closed by a stop --now during a drain
	upgrade       bool          // the drain is for a newer daemon, which resumes its drives
	refresh       *pendingRefresh
	built         os.FileInfo   // Binary as the daemon started, nil when unread
	queued        []queuedDrive // new drives started after the refresh
	seq           int
	// queuedFor is the release queued drives left by a predecessor wait for
	queuedFor string
	// signalled is a shutdown the system asked for (SIGTERM at a reboot or
	// logout), which keeps live.json so the next daemon resumes the batches
	signalled bool
}

// pendingRefresh is the newer release a client asked for, and the binary
// a local client of it runs, which the daemon starts when it hands over.
type pendingRefresh struct {
	Version string
	Exe     string
	Rebuilt bool // the daemon's own binary was rebuilt at the same release
}

// queuedDrive is a drive a start or a resume queued while the daemon handed
// over, for the next daemon to start.
type queuedDrive struct {
	Root   string   `json:"root"`
	Dir    string   `json:"dir"`
	Argv   []string `json:"argv"`
	Env    []string `json:"env"`
	Key    string   `json:"key"`
	Resume int      `json:"resume,omitempty"`
}

type child struct {
	Run

	key     string // the record's command line, joined
	env     []string
	cmd     *exec.Cmd
	done    chan struct{}
	indexed bool // its log is in the logs index, guarded by mu
	// numbered is the drive having written its number file, which it does
	// only after it registered for a nudge's SIGUSR2. Guarded by mu.
	numbered bool
}

// drained is a drive a drain stopped, for the next daemon to resume.
type drained struct {
	Root  string   `json:"root"`
	Dir   string   `json:"dir"`
	Drive int      `json:"drive"`
	Env   []string `json:"env"`
}

// stopMode is how a stop ends the drives: a drain lets each reach its next
// tick, and an upgrade's drain hands them to the next daemon. A refresh has
// no drive left to stop, and hands the rest over to the newer release.
type stopMode struct{ drain, upgrade, refresh bool }

func logsDir(dir string) string { return filepath.Join(dir, "logs") }

func drainedPath(dir string) string { return filepath.Join(dir, "drained.json") }

// livePath lists the numbered batches running now. A daemon that dies
// leaves it behind, and its successor resumes what it names.
func livePath(dir string) string { return filepath.Join(dir, "live.json") }

func queuedPath(dir string) string { return filepath.Join(dir, "queued.json") }

// RefreshPath holds a pending refresh as `<version> <batches>`, for the
// status line, which reads files and never calls the daemon.
func RefreshPath(dir string) string { return filepath.Join(dir, "refresh") }

// Serve holds the daemon's lease, listens, and supervises until it is idle,
// stopped, or ctx ends (a drain).
func (s *Server) Serve(ctx context.Context) error {
	s.Idle = cmp.Or(s.Idle, 10*time.Minute)
	s.DrainWait = cmp.Or(s.DrainWait, 10*time.Minute)
	s.Tick = cmp.Or(s.Tick, time.Minute)
	s.WatchEvery = cmp.Or(s.WatchEvery, 3*time.Minute)
	s.NudgeEvery = cmp.Or(s.NudgeEvery, 30*time.Second)
	s.PassDeadline = cmp.Or(s.PassDeadline, 15*time.Minute)
	s.PassGrace = cmp.Or(s.PassGrace, 10*time.Second)
	s.RefreshQuiet = cmp.Or(s.RefreshQuiet, 5*time.Second)
	s.HandOverGrace = cmp.Or(s.HandOverGrace, time.Second)
	s.DeliverEvery = cmp.Or(s.DeliverEvery, 15*time.Second)

	if s.Log == nil {
		s.Log = log.New(io.Discard, "", 0)
	}

	if s.Child == nil {
		exe, err := os.Executable()
		if err != nil {
			return fmt.Errorf("daemon: %w", err)
		}

		s.Child = func(argv []string) (string, []string) {
			return exe, append([]string{"start", "--foreground"}, argv...)
		}

		if s.Pass == nil {
			s.Pass = func(string) (string, []string) { return exe, []string{"watch", "--pass"} }
		}

		s.Binary = cmp.Or(s.Binary, exe)
	}

	if err := os.MkdirAll(logsDir(s.Dir), 0o700); err != nil {
		return fmt.Errorf("daemon: %w", err)
	}

	_ = os.Chmod(s.Dir, 0o700) //nolint:gosec // a directory needs its x bit; 0700 keeps it to this user

	if err := ownDir(s.Dir); err != nil {
		return err
	}

	own, err := s.lease(ctx)
	if err != nil || own == nil {
		return err
	}
	defer own.Release()

	sock := SocketPath(s.Dir)
	_ = os.Remove(sock) // the lease is ours, so any socket left is a dead daemon's

	ln, err := (&net.ListenConfig{}).Listen(ctx, "unix", sock)
	if err != nil {
		return fmt.Errorf("daemon: %w", err)
	}

	_ = os.Chmod(sock, 0o600)

	s.ln, s.stop, s.escalate, s.ctx = ln, make(chan stopMode, 1), make(chan struct{}), ctx
	s.started, s.last = time.Now(), time.Now()
	s.watchBinary()
	s.Log.Printf("daemon %s started, pid %d", s.Version, os.Getpid())

	pruneLogs(s.Dir, time.Now())
	_ = os.Remove(RefreshPath(s.Dir)) // a dead predecessor's
	s.loadSession()
	s.resumeDrained()
	s.resumeLive()
	s.startQueued()
	s.loadWatches()

	s.api = s.stamp(s.handler())
	s.http = &http.Server{Handler: s.api, ReadHeaderTimeout: callTimeout}

	go func() { _ = s.http.Serve(ln) }()

	// now, not on the first tick: f10 remote on and a service starting at
	// login should not wait a minute for the listener
	s.reconcileRemote()

	tick := time.NewTicker(s.Tick)
	defer tick.Stop()

	quiet := time.NewTicker(s.RefreshQuiet)
	defer quiet.Stop()

	deliver := time.NewTicker(s.DeliverEvery)
	defer deliver.Stop()

	mode := stopMode{drain: true}

loop:
	for {
		select {
		case <-ctx.Done():
			s.mu.Lock()
			s.signalled = true
			s.mu.Unlock()

			break loop
		case mode = <-s.stop:
			break loop
		case <-quiet.C:
			s.checkRebuilt()
		case <-deliver.C:
			s.deliver(ctx)
		case now := <-tick.C:
			s.passDue(now)
			s.reconcileRemote()

			if s.idle() {
				s.Log.Printf("idle for %s: exiting", s.Idle)

				break loop
			}
		}
	}

	// only a daemon handing batches over has clients that kept it
	s.mu.Lock()
	busy := len(s.runs) > 0
	s.mu.Unlock()

	// the socket stays up through the drain: status answers, and a stop
	// --now cuts it short
	s.shutdown(mode)

	if mode.drain {
		s.awaitCalls(callsWait)
	}

	s.stopBackground()

	if mode.refresh && busy {
		s.grace(s.HandOverGrace)
	}

	// before closeHTTP, which cuts them
	s.mu.Lock()
	streaming := s.streams > 0
	s.mu.Unlock()

	s.closeHTTP()
	_ = ln.Close()
	_ = os.Remove(sock)
	_ = os.Remove(RefreshPath(s.Dir))
	s.Log.Printf("daemon %s stopped", s.Version)

	if mode.refresh {
		s.handOver(ctx, own, streaming)
	}

	return nil
}

// Info is who this daemon is.
func (s *Server) Info() Info {
	s.mu.Lock()
	defer s.mu.Unlock()

	return Info{
		Version: s.Version, API: APIVersion, PID: os.Getpid(), Started: s.started, Stopping: s.draining,
		Refreshes: true, HandsOver: true, Refresh: s.pending(),
	}
}

// Status is what this daemon runs and watches.
func (s *Server) Status() Status {
	s.mu.Lock()
	remote := s.remoteAt
	s.mu.Unlock()

	return Status{Info: s.Info(), Runs: s.list(), Watches: s.watchList(), Remote: remote, Drain: s.drain()}
}

// Stop stops the daemon: drain lets each drive reach its next tick, and
// upgrade hands the drained ones to the next daemon. A second stop can only
// cut a drain short.
func (s *Server) Stop(drain, upgrade bool) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if s.draining {
		if !drain {
			s.stopNow()
		}

		return
	}

	s.beginDrain(upgrade)
	s.stop <- stopMode{drain: drain, upgrade: upgrade}
}

// RunDrive attaches to the drive already running this record, else starts
// it, and returns its log.
func (s *Server) RunDrive(spec DriveSpec) (Started, error) {
	key := ""
	if s.Key != nil && spec.Resume == 0 {
		key = s.Key(spec.Argv)
	}

	return s.run(spec, key)
}

// ResumeDrive starts drive n again with --resume, as a stopped drive's
// answer does.
func (s *Server) ResumeDrive(root, dir string, env []string, n int) (Started, error) {
	return s.run(DriveSpec{Argv: ResumeCall(dir, env, n).Args, Dir: dir, Root: root, Env: env, Resume: n}, "")
}

// Working counts work done for no call as a call in flight, until the func
// it returns runs. A drain then waits for a host read made for a followed
// project, and the daemon does not idle out under it. what names the work
// in the daemon's status.
func (s *Server) Working(what string) func() {
	return s.begin(&PendingCall{Name: what}, 0)
}

// Background is a context for work that outlives the call that began it,
// counted as Working until the func it returns runs. It ends when the daemon
// does, after the drain. A daemon already draining takes no such work, since
// the drain may not wait long enough for it.
func (s *Server) Background(what string) (context.Context, func(), error) {
	s.mu.Lock()

	if s.draining {
		s.mu.Unlock()

		return nil, nil, ErrStopping
	}

	if s.background == nil {
		s.background, s.endBackground = context.WithCancel(context.WithoutCancel(s.ctx))
	}

	ctx := s.background
	s.behind.Add(1)
	s.mu.Unlock()

	worked := s.Working(what)

	return ctx, sync.OnceFunc(func() {
		worked()
		s.behind.Done()
	}), nil
}

// beginDrain marks the daemon as stopping. The caller holds mu.
func (s *Server) beginDrain(upgrade bool) {
	s.draining, s.upgrade = true, upgrade

	if s.drainSince.IsZero() {
		s.drainSince = time.Now()
	}
}

// drain is what the drain in progress waits for, nil for none.
func (s *Server) drain() *Drain {
	s.mu.Lock()
	defer s.mu.Unlock()

	if !s.draining {
		return nil
	}

	d := &Drain{Since: s.drainSince, Until: s.callsBy}
	if d.Until.IsZero() {
		// the batches and the watch passes stop first, in DrainWait at most
		d.Until = s.drainSince.Add(s.DrainWait + callsWait)
	}

	for c := range s.waits {
		// the status call that asks is in flight itself
		if c.Name != statusCall {
			d.Calls = append(d.Calls, *c)
		}
	}

	slices.SortFunc(d.Calls, func(a, b PendingCall) int {
		return cmp.Or(a.Since.Compare(b.Since), cmp.Compare(a.Name, b.Name))
	})

	return d
}

// begin counts one call in flight until the func it returns runs. call is
// what a drain waits for, nil for a call it does not, and streams is 1 for a
// stream whose client follows into the next daemon.
func (s *Server) begin(call *PendingCall, streams int) func() {
	s.mu.Lock()
	defer s.mu.Unlock()

	s.last = time.Now()
	s.calls++
	s.streams += streams

	if call != nil {
		call.Since = s.last

		if s.waits == nil {
			s.waits = map[*PendingCall]struct{}{}
		}

		s.waits[call] = struct{}{}
	}

	return func() {
		s.mu.Lock()
		defer s.mu.Unlock()

		s.last = time.Now()
		s.calls--
		s.streams -= streams

		if call != nil {
			delete(s.waits, call)
		}
	}
}

// backgroundWait is how long the daemon waits for cancelled work to kill
// what it started, which would otherwise outlive the daemon.
const backgroundWait = 5 * time.Second

func (s *Server) stopBackground() {
	s.mu.Lock()
	end := s.endBackground
	s.mu.Unlock()

	if end == nil {
		return
	}

	end()

	ended := make(chan struct{})
	go func() {
		s.behind.Wait()
		close(ended)
	}()

	select {
	case <-ended:
	case <-time.After(backgroundWait):
		s.Log.Printf("work begun by a call was still ending after %s", backgroundWait)
	}
}

func (s *Server) idle() bool {
	// a report waiting for a busy pane keeps the daemon up. The router drops
	// it once every target is past its wait
	if s.Router != nil && s.Router.Pending() {
		return false
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	return !s.Service && !s.remoteAt.Enabled &&
		len(s.runs) == 0 && len(s.watches) == 0 && s.calls == 0 && time.Since(s.last) >= s.Idle
}

// callsWait bounds how long a drain waits on the calls in flight: a finish
// waiting on checks or a start opening its agent ends the client's command if
// it is cut, so it gets to reply first.
const callsWait = 10 * time.Minute

// awaitCalls waits until no call that ends by itself is in flight, at most
// limit, and no longer once a stop --now escalates the drain.
func (s *Server) awaitCalls(limit time.Duration) {
	s.mu.Lock()
	s.callsBy = time.Now().Add(limit)
	s.mu.Unlock()

	deadline := time.NewTimer(limit)
	defer deadline.Stop()

	tick := time.NewTicker(100 * time.Millisecond)
	defer tick.Stop()

	for {
		s.mu.Lock()
		n := len(s.waits)
		s.mu.Unlock()

		if n == 0 {
			return
		}

		select {
		case <-deadline.C:
			s.Log.Printf("%d calls still in flight after %s: closing them: %s", n, limit, s.pendingNames())

			return
		case <-s.escalate:
			return
		case <-tick.C:
		}
	}
}

// pendingNames lists the calls in flight, for the log.
func (s *Server) pendingNames() string {
	s.mu.Lock()
	defer s.mu.Unlock()

	names := make([]string, 0, len(s.waits))
	for c := range s.waits {
		names = append(names, c.Name)
	}

	slices.Sort(names)

	return strings.Join(names, ", ")
}

// grace keeps the socket a moment longer, unless a stop --now cut the drain
// short. A client that kept the stopping daemon makes its call right after
// its hello, so the call is answered, or queued, instead of finding the
// socket gone. It is a fixed time, not a quiet period, because a follower
// polls the stopping daemon until it is gone.
func (s *Server) grace(d time.Duration) {
	select {
	case <-s.escalate:
	case <-time.After(d):
	}
}

// closeHTTP lets the calls in flight, the stop that ended the daemon among
// them, write their replies; a stream never ends by itself, so it is cut.
func (s *Server) closeHTTP() {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(s.ctx), time.Second)
	defer cancel()

	if s.http.Shutdown(ctx) != nil {
		_ = s.http.Close()
	}

	s.mu.Lock()
	r := s.remote
	s.remote = nil
	s.mu.Unlock()

	if r != nil {
		_ = r.srv.Close()
	}

	s.closeLocal()
}

// handler is DaemonService, which the daemon serves itself, and whatever
// else Handler mounts.
func (s *Server) handler() http.Handler {
	mux := http.NewServeMux()
	mux.Handle(f10v1connect.NewDaemonServiceHandler(&daemonService{sup: s}))

	if s.Handler != nil {
		mux.Handle("/", s.Handler(s))
	}

	return mux
}

// stamp marks every call as activity, and counts it while it runs, so a
// daemon serving a long call, such as an event stream, never idles out.
func (s *Server) stamp(h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var (
			call    *PendingCall
			streams int
		)

		switch path := r.URL.Path; {
		case path == f10v1connect.DaemonServiceHelloProcedure:
			// a hello is no work to wait for: a client waiting for this
			// daemon to go sends one every moment
		case isStream(path):
			// a page's stream on the loopback listener ends for good with its
			// session, and a tailnet one comes back by the listener's setting
			if localAddr(r.RemoteAddr) {
				streams = 1
			}
		default:
			call = &PendingCall{Name: callName(path)}
		}

		defer s.begin(call, streams)()

		h.ServeHTTP(w, r)
	})
}

// isStream reports an API method that streams, read from the services' own
// descriptors so a new one needs no entry here. A stream ends only when its
// client goes, so a drain never waits for one.
func isStream(path string) bool {
	name := protoreflect.FullName(strings.ReplaceAll(strings.TrimPrefix(path, "/"), "/", "."))

	d, err := protoregistry.GlobalFiles.FindDescriptorByName(name)
	if err != nil {
		return false
	}

	m, ok := d.(protoreflect.MethodDescriptor)

	return ok && (m.IsStreamingServer() || m.IsStreamingClient())
}

// statusCall is callName of GetDaemonStatus.
var statusCall = callName(f10v1connect.DaemonServiceGetDaemonStatusProcedure)

// callName is a procedure as people read it, such as RunService/Finish.
func callName(path string) string {
	service, method := filepath.Split(strings.TrimPrefix(path, "/"))

	return service[strings.LastIndex(service, ".")+1:] + method
}

// run attaches to the drive already running this record, else starts it.
func (s *Server) run(req DriveSpec, key string) (Started, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	// a plain stop takes no new work, and a handover queues it below
	if s.draining && s.refresh == nil {
		return Started{}, ErrStopping
	}

	if len(req.Env) > 0 {
		s.remember(req.Env)
	}

	// a drive reports its number only once it has taken its answers, so a
	// resume matches by its record's command line too, and its child is
	// numbered at start
	if req.Resume > 0 {
		key = cmp.Or(liveKey(req.Root, req.Resume), key)
	}

	for _, c := range s.runs {
		if c.is(req.Root, key, req.Resume) {
			// the caller may have written a resume or a cap into the batch's
			// record: it reads them now, not a tick later. Only a numbered
			// batch catches the signal (Nudge)
			if c.numbered {
				_ = c.cmd.Process.Signal(syscall.SIGUSR2)
			}

			return Started{Log: c.Log, Attach: true, Drive: c.Drive}, nil
		}
	}

	// the batch runs as its caller's edition, queued or started now
	if req.Edition != "" {
		req.Env = append(slices.Clone(req.Env), edition.Env+"="+req.Edition)
	}

	if len(req.CutSkills) > 0 {
		req.Env = append(slices.Clone(req.Env), edition.CutSkillsEnv+"="+strings.Join(req.CutSkills, ","))
	}

	// while the batches move to the newer release, a new batch or a resume
	// waits for that release's daemon, which starts it as it comes up
	if s.draining {
		if err := s.queue(req, key); err != nil {
			return Started{}, err
		}

		return Started{Queued: true}, nil
	}

	c, err := s.start(req.Root, req.Dir, req.Argv, req.Env)
	if err != nil {
		return Started{}, err
	}

	c.key = key
	s.writeRefresh()

	// a resume's number is known now: indexed at once, a run that ends
	// before it prints its number is still found by FindLog
	if req.Resume > 0 {
		c.Drive = req.Resume
		s.index(c)
	}

	return Started{Log: c.Log, Drive: c.Drive}, nil
}

// is reports c as the drive a request names: in the same project, by its
// command line's key, or by the record number a resume names. The key is
// compared without case, because an older client sends it as typed.
func (c *child) is(root, key string, resume int) bool {
	return c.Root == root && ((key != "" && strings.EqualFold(c.key, key)) || (resume > 0 && c.Drive == resume))
}

// start runs one drive process; the caller holds mu.
func (s *Server) start(root, dir string, argv, env []string) (*child, error) {
	s.seq++

	file := fmt.Sprintf("%s-%d-%d.log", time.Now().Format("20060102-150405"), os.Getpid(), s.seq)
	path := filepath.Join(logsDir(s.Dir), file)

	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return nil, fmt.Errorf("batch log: %w", err)
	}

	name, args := s.Child(argv)

	c := &child{env: env, done: make(chan struct{})}
	c.Root, c.Dir, c.Since, c.Log = root, dir, time.Now(), path

	// a drive outlives the call that started it, and stops by its own signals
	cmd := exec.CommandContext(context.WithoutCancel(s.ctx), name, args...)
	numberFile := path + ".drive"
	cmd.Dir, cmd.Stdout, cmd.Stderr = dir, f, f
	cmd.Env = append(
		slices.Clone(env),
		NumberFileEnv+"="+numberFile,
		ReportFileEnv+"="+ReportPath(path),
		ResumeEnv+"=1",
	)

	if err := cmd.Start(); err != nil {
		_ = f.Close()
		_ = os.Remove(path)

		return nil, fmt.Errorf("starting the batch: %w", err)
	}

	c.cmd, c.PID = cmd, cmd.Process.Pid
	s.runs = append(s.runs, c)
	s.Log.Printf("batch started in %s, pid %d, log %s", dir, c.PID, path)

	go s.reap(c, f)
	go s.awaitNumber(c, numberFile)

	return c, nil
}

func (s *Server) awaitNumber(c *child, numberFile string) {
	tick := time.NewTicker(100 * time.Millisecond)
	defer tick.Stop()

	defer os.Remove(numberFile)

	for {
		if raw, err := os.ReadFile(numberFile); err == nil {
			if n, err := strconv.Atoi(strings.TrimSpace(string(raw))); err == nil && n > 0 {
				s.numbered(c, n)

				return
			}
		}

		select {
		case <-c.done:
			return
		case <-tick.C:
		}
	}
}

// numbered records the drive number the child printed, and the record's
// command line, so another client of the same drive attaches.
func (s *Server) numbered(c *child, n int) {
	key := liveKey(c.Root, n)

	s.mu.Lock()
	defer s.mu.Unlock()

	c.Drive, c.numbered = n, true
	if key != "" {
		c.key = key
	}

	s.saveLive()

	s.index(c)
}

// index appends c's log to the logs index once. The caller holds mu.
func (s *Server) index(c *child) {
	if c.indexed {
		return
	}

	idx, err := os.OpenFile(filepath.Join(logsDir(s.Dir), "index"), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return
	}

	_, _ = fmt.Fprintf(idx, "%s\t%d\t%s\n", c.Root, c.Drive, c.Log)
	_ = idx.Close()
	c.indexed = true
}

func (s *Server) reap(c *child, f *os.File) {
	err := c.cmd.Wait()
	_ = f.Close()

	code := 0
	if exit := (&exec.ExitError{}); errors.As(err, &exit) {
		code = exit.ExitCode()
	} else if err != nil {
		code = 1
	}

	s.mu.Lock()
	s.runs = slices.DeleteFunc(s.runs, func(o *child) bool { return o == c })
	s.last = time.Now()

	if !s.signalled {
		s.saveLive()
	}

	exit := Exit{Code: code, Drive: c.Drive}
	if code == ExitDrained || (code == ExitResume && c.Drive > 0) {
		exit.Reason = ReasonStopped

		switch {
		case s.upgrade && c.Drive > 0:
			exit.Reason = ReasonUpgrade
			s.drained = append(s.drained, drained{Root: c.Root, Dir: c.Dir, Drive: c.Drive, Env: c.env})
		case code == ExitResume && !s.draining:
			// under the same mu that dropped c, so no rerun starts a second one
			if err := s.startResume(c.Root, c.Dir, c.env, c.Drive); err == nil {
				exit.Reason = ReasonResumed
			} else {
				s.Log.Printf("resuming batch %d in %s: %v", c.Drive, c.Dir, err)
			}
		}
	}

	// after a resume above, which runs again in this daemon
	s.writeRefresh()

	n := c.Drive
	s.mu.Unlock()

	_ = writeExit(c.Log, exit)

	s.Log.Printf("batch %d (pid %d) exited %d", n, c.PID, code)
	close(c.done)
}

func (s *Server) list() []Run {
	s.mu.Lock()
	defer s.mu.Unlock()

	out := make([]Run, 0, len(s.runs))
	for _, c := range s.runs {
		out = append(out, c.Run)
	}

	return out
}

// FindLog is drive n's newest log under root, from the index; "" for none.
func FindLog(dir, root string, n int) string {
	raw, err := os.ReadFile(filepath.Join(logsDir(dir), "index"))
	if err != nil {
		return ""
	}

	found := ""

	for line := range strings.SplitSeq(string(raw), "\n") {
		f := strings.Split(line, "\t")
		if len(f) == 3 && f[0] == root && f[1] == strconv.Itoa(n) {
			found = f[2]
		}
	}

	return found
}

// shutdown ends every drive: a drain asks each to stop at its next tick
// (SIGUSR1) and keeps the ones that did for the next daemon; otherwise,
// or past DrainWait, SIGTERM.
func (s *Server) shutdown(mode stopMode) {
	s.mu.Lock()
	s.beginDrain(mode.upgrade)
	runs := slices.Clone(s.runs)

	if !mode.drain {
		s.stopNow()
	}
	s.mu.Unlock()

	if mode.drain {
		for _, c := range runs {
			_ = c.cmd.Process.Signal(syscall.SIGUSR1)
		}
	}

	deadline := time.NewTimer(s.DrainWait)
	defer deadline.Stop()

	// a pass finishing a task ends like a drive at its tick: let it
	passes := make(chan struct{})
	go func() {
		s.endPasses(time.After(s.DrainWait))
		close(passes)
	}()
	defer func() { <-passes }()

	late := false

	for _, c := range runs {
		if !late {
			select {
			case <-c.done:
				continue
			case <-s.escalate:
			case <-deadline.C:
				// past the deadline every drive left is stopped, not only this one
				late = true
			}
		}

		// numbered may write the number while the drain waits
		s.mu.Lock()
		n := c.Drive
		s.mu.Unlock()

		s.Log.Printf("batch %d did not drain: stopping it", n)
		_ = c.cmd.Process.Signal(syscall.SIGTERM)
		<-c.done
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	if len(s.drained) == 0 {
		return
	}

	raw, err := json.Marshal(s.drained)
	if err == nil {
		err = os.WriteFile(drainedPath(s.Dir), raw, 0o600)
	}

	if err != nil {
		s.Log.Printf("keeping drained batches: %v", err)
	}
}

// stopNow ends every drive at once; the caller holds mu.
func (s *Server) stopNow() {
	select {
	case <-s.escalate:
	default:
		close(s.escalate)
	}

	for _, c := range s.runs {
		_ = c.cmd.Process.Signal(syscall.SIGTERM)
	}
}

// saveLive writes the numbered batches running now. The caller holds mu.
func (s *Server) saveLive() {
	var list []drained

	for _, c := range s.runs {
		if c.numbered {
			list = append(list, drained{Root: c.Root, Dir: c.Dir, Drive: c.Drive, Env: c.env})
		}
	}

	if len(list) == 0 {
		_ = os.Remove(livePath(s.Dir))

		return
	}

	raw, err := json.Marshal(list)
	if err == nil {
		err = os.WriteFile(livePath(s.Dir), raw, 0o600)
	}

	if err != nil {
		s.Log.Printf("keeping the running batches: %v", err)
	}
}

// restartMax is how many daemon deaths in a row a batch is resumed after.
// A resume more than restartWindow after the last one starts the count over.
const (
	restartMax    = 3
	restartWindow = time.Hour
)

// resumeLive starts again every batch a predecessor was running when it went
// away. A batch that ended on its own left the list as it ended, so f10
// stop, a halt and an ask are never resumed here.
func (s *Server) resumeLive() {
	path := livePath(s.Dir)

	raw, err := os.ReadFile(path)
	if err != nil {
		return
	}

	_ = os.Remove(path)

	var list []drained
	if err := json.Unmarshal(raw, &list); err != nil {
		s.Log.Printf("running batches unreadable: %v", err)

		return
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	for _, d := range list {
		if slices.ContainsFunc(s.runs, func(c *child) bool { return c.Root == d.Root && c.Drive == d.Drive }) {
			continue // an upgrade's drain already handed it over
		}

		l, ok := drivestore.ActiveOne(d.Root, d.Drive)
		if !ok || l.Running {
			continue
		}

		restarts := 1
		if at := l.RestartedAt; at != nil && time.Since(*at) < restartWindow {
			restarts = l.Restarts + 1
		}

		if restarts > restartMax {
			s.Log.Printf("batch %d in %s went down with the daemon %d times in a row: left stopped, %s",
				d.Drive, d.Dir, restartMax, edition.CLI()+" resume "+l.Name(d.Root)+" runs it again")

			continue
		}

		now := time.Now()
		if _, err := drivestore.Update(d.Root, d.Drive, func(r *drivestore.Record) {
			r.Restarts, r.RestartedAt = restarts, &now
		}); err != nil {
			s.Log.Printf("recording batch %d's restart: %v", d.Drive, err)
		}

		if err := s.startResume(d.Root, d.Dir, d.Env, d.Drive); err != nil {
			s.Log.Printf("resuming batch %d in %s: %v", d.Drive, d.Dir, err)

			continue
		}

		s.Log.Printf("batch %d in %s resumed: its daemon went away while it ran", d.Drive, d.Dir)
	}
}

// resumeDrained starts every drive a drained predecessor left.
func (s *Server) resumeDrained() {
	path := drainedPath(s.Dir)

	raw, err := os.ReadFile(path)
	if err != nil {
		return
	}

	_ = os.Remove(path)

	var list []drained
	if err := json.Unmarshal(raw, &list); err != nil {
		s.Log.Printf("drained batches unreadable: %v", err)

		return
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	for _, d := range list {
		if err := s.startResume(d.Root, d.Dir, d.Env, d.Drive); err != nil {
			s.Log.Printf("resuming batch %d in %s: %v", d.Drive, d.Dir, err)
		}
	}
}

// startResume starts drive n again with --resume, numbered and keyed at
// start so a rerun attaches before it reports; the caller holds mu.
func (s *Server) startResume(root, dir string, env []string, n int) error {
	c, err := s.start(root, dir, ResumeCall(dir, env, n).Args, env)
	if err != nil {
		return err
	}

	c.Drive, c.key = n, liveKey(root, n)

	return nil
}

// liveKey is the key of record n while it runs, the key a rerun of its
// command line sends; "" when it will not read, and for a cancelled or done
// one, which shares its command line with a newer drive it must not attach to.
func liveKey(root string, n int) string {
	rec, err := drivestore.Read(root, n)
	if err != nil || rec.Cancelled != nil || rec.Done() {
		return ""
	}

	return rec.Key()
}

// A Router delivers ledger events, such as a batch's end, to whoever should
// hear of them. The daemon only paces it.
type Router interface {
	Pass(ctx context.Context) error
	Pending() bool
}

// deliverDeadline bounds one delivery pass, so a hung host call never
// holds the loop.
const deliverDeadline = 30 * time.Second

func (s *Server) deliver(ctx context.Context) {
	if s.Router == nil {
		return
	}

	ctx, cancel := context.WithTimeout(ctx, deliverDeadline)
	defer cancel()

	if err := s.Router.Pass(ctx); err != nil {
		s.Log.Printf("delivering events: %v", err)
	}
}
