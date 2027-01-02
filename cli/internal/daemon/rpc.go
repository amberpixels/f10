//go:build unix

package daemon

import (
	"context"
	"errors"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/types/known/timestamppb"

	f10v1 "github.com/amberpixels/f10/cli/gen/f10/v1"
	"github.com/amberpixels/f10/cli/internal/edition"
)

// daemonService serves DaemonService over the server itself, which the
// daemon owns whatever API the rest of the socket serves.
type daemonService struct{ sup *Server }

func (d *daemonService) Hello(
	ctx context.Context,
	req *connect.Request[f10v1.HelloRequest],
) (*connect.Response[f10v1.HelloResponse], error) {
	// Only a client on this machine's socket says which release is
	// installed. A tailnet caller's version would let any token make the
	// daemon exit, or refuse new batches, for a release that does not exist.
	if _, remote := CallerOf(ctx); !remote && IsLocal(req) {
		d.sup.markRefresh(req.Msg.GetVersion(), req.Msg.GetExecutable())
		d.sup.checkRebuilt()
	}

	info := d.sup.Info()

	return connect.NewResponse(&f10v1.HelloResponse{
		Version:    info.Version,
		ApiVersion: int32(info.API), //nolint:gosec // a small constant
		Pid:        int32(info.PID), //nolint:gosec // a process id
		StartedAt:  timestamppb.New(info.Started),
		Stopping:   info.Stopping,
		Caller:     callerOf(ctx),
		Refreshes:  info.Refreshes,
		HandsOver:  info.HandsOver,
		Refresh:    refreshMsg(info.Refresh),
	}), nil
}

func refreshMsg(r *Refresh) *f10v1.Refresh {
	if r == nil {
		return nil
	}

	//nolint:gosec // a batch count
	return &f10v1.Refresh{Version: r.Version, Batches: int32(r.Batches), Rebuilt: r.Rebuilt}
}

func (d *daemonService) GetDaemonStatus(
	_ context.Context,
	_ *connect.Request[f10v1.GetDaemonStatusRequest],
) (*connect.Response[f10v1.GetDaemonStatusResponse], error) {
	// so f10 remote on and off report the listener as it now is, not as
	// the last tick left it
	d.sup.reconcileRemote()

	st := d.sup.Status()
	out := &f10v1.GetDaemonStatusResponse{Refresh: refreshMsg(st.Refresh)}

	for _, r := range st.Runs {
		out.Batches = append(out.Batches, &f10v1.SupervisedBatch{
			Root:  r.Root,
			Dir:   r.Dir,
			Batch: int32(r.Drive), //nolint:gosec // a batch number
			Pid:   int32(r.PID),   //nolint:gosec // a process id
			Since: timestamppb.New(r.Since),
			Log:   r.Log,
		})
	}

	for _, w := range st.Watches {
		wp := &f10v1.WatchedProject{
			Root: w.Root,
			Dir:  w.Dir,
			Exit: int32(w.Exit), //nolint:gosec // an exit code
			Log:  w.Log,
		}
		if !w.Last.IsZero() {
			wp.LastPassAt = timestamppb.New(w.Last)
		}

		if !w.Since.IsZero() {
			wp.PassSince = timestamppb.New(w.Since)
		}

		out.Watches = append(out.Watches, wp)
	}

	if d := st.Drain; d != nil {
		out.Drain = &f10v1.DaemonDrain{Since: timestamppb.New(d.Since), Until: timestamppb.New(d.Until)}
		for _, c := range d.Calls {
			out.Drain.Calls = append(out.Drain.Calls, &f10v1.PendingCall{Name: c.Name, Since: timestamppb.New(c.Since)})
		}
	}

	if r := st.Remote; r != (RemoteState{}) {
		out.Remote = remoteMsg(r)
	}

	return connect.NewResponse(out), nil
}

func remoteMsg(r RemoteState) *f10v1.RemoteListener {
	return &f10v1.RemoteListener{
		Enabled: r.Enabled, Addr: r.Addr, Reason: r.Reason,
		Url: r.URL, Https: r.HTTPS, HttpsReason: r.HTTPSReason,
	}
}

func (d *daemonService) RetryCertificate(
	_ context.Context,
	_ *connect.Request[f10v1.RetryCertificateRequest],
) (*connect.Response[f10v1.RetryCertificateResponse], error) {
	return connect.NewResponse(&f10v1.RetryCertificateResponse{Remote: remoteMsg(d.sup.retryRemoteTLS())}), nil
}

func (d *daemonService) OpenDashboard(
	_ context.Context,
	req *connect.Request[f10v1.OpenDashboardRequest],
) (*connect.Response[f10v1.OpenDashboardResponse], error) {
	// the way into the local listener is handed out on the socket alone
	if !IsLocal(req) {
		return nil, connect.NewError(connect.CodePermissionDenied,
			errors.New(edition.CLI()+" web is opened only on the daemon's unix socket"))
	}

	addr, code, reason := d.sup.openDashboard()

	return connect.NewResponse(&f10v1.OpenDashboardResponse{
		Addr: addr, Code: code, Reason: reason, NamesProjects: true,
	}), nil
}

func (d *daemonService) ExchangeDashboardCode(
	ctx context.Context,
	req *connect.Request[f10v1.ExchangeDashboardCodeRequest],
) (*connect.Response[f10v1.ExchangeDashboardCodeResponse], error) {
	if !fromLoopback(ctx) || d.sup.Local == nil {
		return nil, connect.NewError(connect.CodePermissionDenied,
			errors.New("a sign-in code is exchanged only on the daemon's local listener"))
	}

	token, ok := d.sup.Local.Exchange(req.Msg.GetCode())
	if !ok {
		return nil, connect.NewError(connect.CodeUnauthenticated,
			errors.New("this link was used already or is older than a minute: run "+edition.CLI()+" web again"))
	}

	return connect.NewResponse(&f10v1.ExchangeDashboardCodeResponse{Token: token}), nil
}

func (d *daemonService) StopDaemon(
	_ context.Context,
	req *connect.Request[f10v1.StopDaemonRequest],
) (*connect.Response[f10v1.StopDaemonResponse], error) {
	d.sup.Stop(req.Msg.GetDrain(), req.Msg.GetUpgrade())

	return connect.NewResponse(&f10v1.StopDaemonResponse{}), nil
}

func (d *daemonService) WatchProject(
	_ context.Context,
	req *connect.Request[f10v1.WatchProjectRequest],
) (*connect.Response[f10v1.WatchProjectResponse], error) {
	m := req.Msg

	log, err := d.sup.WatchProject(m.GetRoot(), m.GetDir(), LocalEnv(req, m.GetEnv()))
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err)
	}

	return connect.NewResponse(&f10v1.WatchProjectResponse{Log: log}), nil
}

func (d *daemonService) Nudge(
	_ context.Context,
	req *connect.Request[f10v1.NudgeRequest],
) (*connect.Response[f10v1.NudgeResponse], error) {
	m := req.Msg
	d.sup.Nudge(m.GetRoot(), m.GetWorktree(), m.GetEvent(), m.GetPass())

	return connect.NewResponse(&f10v1.NudgeResponse{}), nil
}

func callerOf(ctx context.Context) *f10v1.Caller {
	c, ok := CallerOf(ctx)
	if !ok {
		return &f10v1.Caller{Local: true}
	}

	return &f10v1.Caller{Token: c.Token, Scopes: c.Scopes, Procedures: c.Procedures}
}
