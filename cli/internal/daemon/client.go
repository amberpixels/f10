package daemon

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"strconv"
	"time"

	"connectrpc.com/connect"
	"github.com/urfave/cli/v3"

	f10v1 "github.com/amberpixels/f10/cli/gen/f10/v1"
	"github.com/amberpixels/f10/cli/gen/f10/v1/f10v1connect"
	"github.com/amberpixels/f10/cli/internal/edition"
	"github.com/amberpixels/f10/cli/internal/ownbinary"
)

// SocketURL is the base every call on the socket goes to; the host is a
// placeholder, since the transport dials the socket whatever it names.
const SocketURL = "http://f10-daemon"

// A Client calls the daemon listening in a run dir.
type Client struct {
	Dir    string
	Daemon f10v1connect.DaemonServiceClient
	Runs   f10v1connect.RunServiceClient

	Projects f10v1connect.ProjectServiceClient
}

// Dial is the client of the daemon in dir; nothing is dialled until a call.
func Dial(dir string) *Client {
	hc := SocketHTTP(dir)

	return &Client{
		Dir:    dir,
		Daemon: f10v1connect.NewDaemonServiceClient(hc, SocketURL),
		Runs:   f10v1connect.NewRunServiceClient(hc, SocketURL),

		Projects: f10v1connect.NewProjectServiceClient(hc, SocketURL),
	}
}

// SocketHTTP is an HTTP client whose every request goes to the socket in dir.
func SocketHTTP(dir string) *http.Client {
	return &http.Client{Transport: &http.Transport{
		DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			d := net.Dialer{Timeout: time.Second}

			return d.DialContext(ctx, "unix", SocketPath(dir))
		},
		DisableKeepAlives: true,
	}}
}

// listening reports whether anything accepts on the socket, so a refused
// dial reads as no daemon rather than as a protocol error.
func listening(ctx context.Context, dir string) error {
	d := net.Dialer{Timeout: time.Second}

	conn, err := d.DialContext(ctx, "unix", SocketPath(dir))
	if err != nil {
		return fmt.Errorf("%w: %w", ErrNotRunning, err)
	}

	return conn.Close()
}

// Hello asks the daemon in dir who it is. A daemon serving another API
// version answers, and APIError says so.
func Hello(ctx context.Context, dir, version string) (Info, error) {
	if err := listening(ctx, dir); err != nil {
		return Info{}, err
	}

	ctx, cancel := context.WithTimeout(ctx, callTimeout)
	defer cancel()

	exe, _ := os.Executable()

	res, err := Dial(dir).Daemon.Hello(ctx, connect.NewRequest(&f10v1.HelloRequest{
		Version:    version,
		ApiVersion: APIVersion,
		Executable: exe,
	}))
	if err != nil {
		return Info{}, fmt.Errorf(edition.CLI()+" daemon hello: %w", err)
	}

	m := res.Msg

	return Info{
		Version:   m.GetVersion(),
		API:       int(m.GetApiVersion()),
		PID:       int(m.GetPid()),
		Started:   m.GetStartedAt().AsTime(),
		Stopping:  m.GetStopping(),
		Refreshes: m.GetRefreshes(),
		HandsOver: m.GetHandsOver(),
		Refresh:   refreshOf(m.GetRefresh()),
	}, nil
}

func refreshOf(r *f10v1.Refresh) *Refresh {
	if r == nil || r.GetVersion() == "" {
		return nil
	}

	return &Refresh{Version: r.GetVersion(), Batches: int(r.GetBatches()), Rebuilt: r.GetRebuilt()}
}

// APIError is a daemon kept by the release rule whose API this client does
// not speak: the two say so instead of failing on a decode.
func APIError(info Info, version string) error { return apiError(info, version, ownbinary.Here()) }

func apiError(info Info, version string, own ownbinary.Own) error {
	if info.API == APIVersion {
		return nil
	}

	if info.API > APIVersion {
		fix := "update f10"
		if own := updateOwn(own, info.Version); own != "" && edition.Process().IsDefault() {
			fix = own
		}

		return fmt.Errorf(
			"the "+edition.CLI()+" daemon (%s) serves API v%d and this f10 (%s) speaks v%d: %s",
			info.Version, info.API, version, APIVersion, fix)
	}

	return fmt.Errorf(
		"the "+edition.CLI()+" daemon (%s) serves API v%d and this f10 (%s) speaks v%d: "+edition.CLI()+" daemon stop replaces it",
		info.Version,
		info.API,
		version,
		APIVersion,
	)
}

// GetStatus is who the daemon in dir is, and what it runs and watches.
func GetStatus(ctx context.Context, dir, version string) (Status, error) {
	info, err := Hello(ctx, dir, version)
	if err != nil {
		return Status{}, err
	}

	ctx, cancel := context.WithTimeout(ctx, callTimeout)
	defer cancel()

	res, err := Dial(dir).Daemon.GetDaemonStatus(ctx, connect.NewRequest(&f10v1.GetDaemonStatusRequest{}))
	if err != nil {
		return Status{}, fmt.Errorf(edition.CLI()+" daemon status: %w", err)
	}

	st := Status{Info: info}
	st.Refresh = refreshOf(res.Msg.GetRefresh())

	for _, d := range res.Msg.GetBatches() {
		st.Runs = append(st.Runs, Run{
			Root: d.GetRoot(), Dir: d.GetDir(), Drive: int(d.GetBatch()), PID: int(d.GetPid()),
			Since: d.GetSince().AsTime(), Log: d.GetLog(),
		})
	}

	for _, w := range res.Msg.GetWatches() {
		wt := Watch{Root: w.GetRoot(), Dir: w.GetDir(), Exit: int(w.GetExit()), Log: w.GetLog()}
		if w.GetLastPassAt() != nil {
			wt.Last = w.GetLastPassAt().AsTime()
		}

		if w.GetPassSince() != nil {
			wt.Since = w.GetPassSince().AsTime()
		}

		st.Watches = append(st.Watches, wt)
	}

	if d := res.Msg.GetDrain(); d != nil {
		st.Drain = &Drain{Since: d.GetSince().AsTime(), Until: d.GetUntil().AsTime()}
		for _, c := range d.GetCalls() {
			st.Drain.Calls = append(st.Drain.Calls, PendingCall{Name: c.GetName(), Since: c.GetSince().AsTime()})
		}
	}

	if r := res.Msg.GetRemote(); r != nil {
		st.Remote = RemoteState{
			Enabled: r.GetEnabled(), Addr: r.GetAddr(), Reason: r.GetReason(),
			URL: r.GetUrl(), HTTPS: r.GetHttps(), HTTPSReason: r.GetHttpsReason(),
		}
	}

	return st, nil
}

// Stop stops the daemon in dir: drain lets each drive reach its next tick,
// and upgrade hands the drained drives to the next daemon.
func Stop(ctx context.Context, dir string, drain, upgrade bool) error {
	if err := listening(ctx, dir); err != nil {
		return err
	}

	ctx, cancel := context.WithTimeout(ctx, callTimeout)
	defer cancel()

	_, err := Dial(dir).Daemon.StopDaemon(ctx, connect.NewRequest(&f10v1.StopDaemonRequest{
		Drain:   drain,
		Upgrade: upgrade,
	}))
	if err != nil {
		return fmt.Errorf(edition.CLI()+" daemon stop: %w", err)
	}

	return nil
}

// WatchProject hands the project at root, its main checkout dir, to the
// daemon's watch passes, and returns the pass log.
func WatchProject(ctx context.Context, runDir, root, dir string, env []string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, callTimeout)
	defer cancel()

	res, err := Dial(runDir).Daemon.WatchProject(ctx, connect.NewRequest(&f10v1.WatchProjectRequest{
		Root: root,
		Dir:  dir,
		Env:  env,
	}))
	if err != nil {
		return "", fmt.Errorf(edition.CLI()+" daemon watch: %w", err)
	}

	return res.Msg.GetLog(), nil
}

// nudgeTimeout bounds a nudge, dial and call together: a hook or an f10
// state call waits on it, and polling covers a nudge that never lands.
const nudgeTimeout = 300 * time.Millisecond

// Nudge tells the daemon in runDir that the agent at worktree moved, asking
// for a watch pass when pass is set. It never starts a daemon: with none
// listening the dial is refused at once.
func Nudge(ctx context.Context, runDir, root, worktree, event string, pass bool) error {
	if root == "" {
		return errors.New("a nudge needs the storage root")
	}

	ctx, cancel := context.WithTimeout(ctx, nudgeTimeout)
	defer cancel()

	_, err := Dial(runDir).Daemon.Nudge(ctx, connect.NewRequest(&f10v1.NudgeRequest{
		Root:     root,
		Worktree: worktree,
		Event:    event,
		Pass:     pass,
	}))
	if err != nil {
		return fmt.Errorf(edition.CLI()+" daemon nudge: %w", err)
	}

	return nil
}

// A DriveCall is one drive for the daemon to run, or to attach to.
type DriveCall struct {
	Args   []string // the drive's arguments, as f10 start takes them
	Dir    string   // where the drive was typed
	Env    []string // the allowlisted environment
	Resume int      // the record --resume names
	// AfterRefresh asks a daemon that waits for its batches (Info.Waits) to
	// queue the drive. Without it such a daemon refuses the drive.
	AfterRefresh bool
}

// Started is a drive the daemon runs: its log, and whether the call joined
// one already running.
type Started struct {
	Log    string
	Attach bool
	Drive  int
	Queued bool // the next release's daemon starts it: no log or number yet
}

// RunDrive asks the daemon in dir to run the drive, or to attach to it.
func RunDrive(ctx context.Context, dir string, c DriveCall) (Started, error) {
	ctx, cancel := context.WithTimeout(ctx, callTimeout)
	defer cancel()

	req := &f10v1.StartBatchRequest{
		Args:         c.Args,
		Dir:          c.Dir,
		Env:          c.Env,
		Resume:       int32(c.Resume), //nolint:gosec // a batch number
		AfterRefresh: c.AfterRefresh,
	}

	res, err := Dial(dir).Runs.StartBatch(ctx, connect.NewRequest(req))
	if err != nil {
		return Started{}, ExitError(err)
	}

	m := res.Msg

	return Started{Log: m.GetLog(), Attach: m.GetAttached(), Drive: int(m.GetBatch()), Queued: m.GetQueued()}, nil
}

// ResumeCall is the call that picks drive n up again.
func ResumeCall(dir string, env []string, n int) DriveCall {
	return DriveCall{Args: []string{"--resume", strconv.Itoa(n)}, Dir: dir, Env: env, Resume: n}
}

// ExitError is a refusal the daemon worded, without Connect's code prefix,
// exiting with the code its F10-Exit header names. An unreachable daemon
// with no header keeps Connect's code, because that code says what is wrong.
func ExitError(err error) error {
	ce, ok := errors.AsType[*connect.Error](err)
	if !ok || ce.Message() == "" {
		return err
	}

	header := ce.Meta().Get(ExitHeader)
	if connect.CodeOf(err) == connect.CodeUnavailable && header == "" {
		return err
	}

	if code, cerr := strconv.Atoi(header); cerr == nil && code != 0 {
		return cli.Exit(ce.Message(), code)
	}

	return errors.New(ce.Message())
}

// ExitHeader carries a command's exit code on its error, which Connect has
// no field for, so the CLI exits with the code it exited with in process.
const ExitHeader = "F10-Exit"

// LocalEnv is the environment a request passes, honored only from the unix
// socket; a request from any other listener runs under the daemon's session.
func LocalEnv(req connect.AnyRequest, env []string) []string {
	if !IsLocal(req) {
		return nil
	}

	return env
}

// IsLocal reports whether req came over the unix socket, or from this
// process: a unix socket's peer has no network address.
func IsLocal(req connect.AnyRequest) bool {
	return localAddr(req.Peer().Addr)
}

func localAddr(addr string) bool { return addr == "" || addr == "@" }

// A Dashboard is the loopback listener as the daemon opened it: its address
// and a code to sign a browser in, or why none is bound.
type Dashboard struct {
	Addr, Code, Reason string
	// NamesProjects is false for an older daemon, whose page takes a
	// project's path in the query
	NamesProjects bool
}

// OpenDashboard has the daemon in runDir bind its loopback listener, when
// it is not bound yet, and issue a code for it.
func OpenDashboard(ctx context.Context, runDir string) (Dashboard, error) {
	ctx, cancel := context.WithTimeout(ctx, callTimeout)
	defer cancel()

	res, err := Dial(runDir).Daemon.OpenDashboard(ctx, connect.NewRequest(&f10v1.OpenDashboardRequest{}))
	if err != nil {
		return Dashboard{}, fmt.Errorf("opening %s web: %w", edition.CLI(), err)
	}

	return Dashboard{
		Addr: res.Msg.GetAddr(), Code: res.Msg.GetCode(), Reason: res.Msg.GetReason(),
		NamesProjects: res.Msg.GetNamesProjects(),
	}, nil
}

// NameOf is the name the page in runDir's daemon has for the project at dir,
// "" when dir is in no project.
func NameOf(ctx context.Context, runDir, dir string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, callTimeout)
	defer cancel()

	res, err := Dial(
		runDir,
	).Projects.ResolveProject(
		ctx,
		connect.NewRequest(&f10v1.ResolveProjectRequest{Project: dir}),
	)
	if connect.CodeOf(err) == connect.CodeNotFound {
		return "", nil
	}

	if err != nil {
		return "", fmt.Errorf("naming the project at %s: %w", dir, err)
	}

	return res.Msg.GetProject().GetSlug(), nil
}

// retryTimeout bounds a certificate retry: the daemon waits up to three
// minutes for tailscale cert, as its own fetch does.
const retryTimeout = 3*time.Minute + callTimeout

// RetryCertificate has the daemon in runDir fetch the tailnet listener's
// certificate now and returns the listener as it then stands.
func RetryCertificate(ctx context.Context, runDir string) (RemoteState, error) {
	ctx, cancel := context.WithTimeout(ctx, retryTimeout)
	defer cancel()

	res, err := Dial(runDir).Daemon.RetryCertificate(ctx, connect.NewRequest(&f10v1.RetryCertificateRequest{}))
	if err != nil {
		return RemoteState{}, fmt.Errorf("retrying the certificate: %w", err)
	}

	r := res.Msg.GetRemote()

	return RemoteState{
		Enabled: r.GetEnabled(), Addr: r.GetAddr(), Reason: r.GetReason(),
		URL: r.GetUrl(), HTTPS: r.GetHttps(), HTTPSReason: r.GetHttpsReason(),
	}, nil
}
