//go:build unix

package daemon

import (
	"context"
	"net"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"connectrpc.com/connect"

	f10v1 "github.com/amberpixels/f10/cli/gen/f10/v1"
	"github.com/amberpixels/f10/cli/gen/f10/v1/f10v1connect"
)

// fakeLocal stands in for the loopback listener's check: every call passes,
// so a test sees what the daemon itself refuses.
type fakeLocal struct {
	port int

	mu    sync.Mutex
	codes map[string]bool
	n     int
}

func (f *fakeLocal) Port() int { return f.port }

func (*fakeLocal) Handler(api http.Handler, _ int) http.Handler { return api }

func (f *fakeLocal) Code() (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()

	f.n++
	code := "code-" + strconv.Itoa(f.n)

	if f.codes == nil {
		f.codes = map[string]bool{}
	}

	f.codes[code] = true

	return code, nil
}

func (f *fakeLocal) Exchange(code string) (string, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()

	ok := f.codes[code]
	delete(f.codes, code)

	return "session", ok
}

func portOf(t *testing.T, addr string) int {
	t.Helper()

	_, p, err := net.SplitHostPort(addr)
	if err != nil {
		t.Fatal(err)
	}

	n, _ := strconv.Atoi(p)

	return n
}

func exchange(ctx context.Context, base, code string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, time.Second)
	defer cancel()

	res, err := f10v1connect.NewDaemonServiceClient(http.DefaultClient, base).
		ExchangeDashboardCode(ctx, connect.NewRequest(&f10v1.ExchangeDashboardCodeRequest{Code: code}))
	if err != nil {
		return "", err
	}

	return res.Msg.GetToken(), nil
}

// No listener exists until the dashboard is asked for. The ask binds one on
// 127.0.0.1, a second ask keeps it and issues another code, and a code is
// exchanged there once and nowhere else.
func TestLocalListenerBindsOnTheFirstAsk(t *testing.T) {
	t.Parallel()

	want := freeAddr(t)
	fl := &fakeLocal{port: portOf(t, want)}

	s := &Server{Dir: runDir(t), Version: "v1", Child: shellChild, Local: fl, Tick: time.Hour}
	serve(t, s)

	if c, err := net.DialTimeout("tcp", want, 200*time.Millisecond); err == nil {
		_ = c.Close()

		t.Fatal("the local listener is bound before anything asked for the dashboard")
	}

	d, err := OpenDashboard(t.Context(), s.Dir)
	if err != nil || d.Addr != want || d.Code != "code-1" || d.Reason != "" {
		t.Fatalf("open = %+v, %v; want %s and the first code", d, err, want)
	}

	again, err := OpenDashboard(t.Context(), s.Dir)
	if err != nil || again.Addr != want || again.Code != "code-2" {
		t.Fatalf("a second open = %+v, %v; want the same listener and a new code", again, err)
	}

	base := "http://" + want

	if token, err := exchange(t.Context(), base, d.Code); err != nil || token != "session" {
		t.Fatalf("exchange on the local listener = %q, %v", token, err)
	}

	_, err = exchange(t.Context(), base, d.Code)
	if connect.CodeOf(err) != connect.CodeUnauthenticated || !strings.Contains(err.Error(), "dashboard again") {
		t.Errorf("a reused code = %v, want a refusal that says to run the command again", err)
	}

	// the socket hands out codes and never takes them
	_, err = Dial(s.Dir).Daemon.ExchangeDashboardCode(t.Context(),
		connect.NewRequest(&f10v1.ExchangeDashboardCodeRequest{Code: again.Code}))
	if connect.CodeOf(err) != connect.CodePermissionDenied {
		t.Errorf("exchange on the socket = %v, want PermissionDenied", err)
	}

	// and the listener never hands them out, even to a call its check passed
	_, err = f10v1connect.NewDaemonServiceClient(http.DefaultClient, base).
		OpenDashboard(t.Context(), connect.NewRequest(&f10v1.OpenDashboardRequest{}))
	if connect.CodeOf(err) != connect.CodePermissionDenied {
		t.Errorf("open on the local listener = %v, want PermissionDenied", err)
	}

	if token, err := exchange(t.Context(), base, again.Code); err != nil || token != "session" {
		t.Errorf("the second code = %q, %v; want it still good", token, err)
	}
}

// A port another program holds does not stop the dashboard: the daemon
// binds a free one and says which.
func TestLocalListenerFallsBackToAFreePort(t *testing.T) {
	t.Parallel()

	held, err := (&net.ListenConfig{}).Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { _ = held.Close() })

	taken := portOf(t, held.Addr().String())
	s := &Server{Dir: runDir(t), Version: "v1", Child: shellChild, Local: &fakeLocal{port: taken}, Tick: time.Hour}
	serve(t, s)

	d, err := OpenDashboard(t.Context(), s.Dir)
	if err != nil || d.Addr == "" || d.Reason != "" {
		t.Fatalf("open = %+v, %v; want a listener", d, err)
	}

	if got := portOf(t, d.Addr); got == taken || !strings.HasPrefix(d.Addr, "127.0.0.1:") {
		t.Fatalf("bound %s, want another port on 127.0.0.1 than the taken %d", d.Addr, taken)
	}

	if token, err := exchange(t.Context(), "http://"+d.Addr, d.Code); err != nil || token != "session" {
		t.Errorf("exchange on the fallback port = %q, %v", token, err)
	}
}

// A bind that fails comes back as a reason, and the daemon goes on
// answering; a daemon with no local listener says so.
func TestLocalListenerFailureLeavesTheDaemonUp(t *testing.T) {
	t.Parallel()

	// a port no listener can take, which is not "in use", so nothing falls back
	s := &Server{Dir: runDir(t), Version: "v1", Child: shellChild, Local: &fakeLocal{port: 1 << 20}, Tick: time.Hour}
	serve(t, s)

	for range 2 {
		d, err := OpenDashboard(t.Context(), s.Dir)
		if err != nil || d.Addr != "" || d.Code != "" || !strings.Contains(d.Reason, "127.0.0.1") {
			t.Fatalf("open = %+v, %v; want a reason and no listener", d, err)
		}
	}

	if _, err := GetStatus(t.Context(), s.Dir, "test"); err != nil {
		t.Errorf("status after a failed bind = %v, want the daemon still up", err)
	}

	bare := &Server{Dir: runDir(t), Version: "v1", Child: shellChild, Tick: time.Hour}
	serve(t, bare)

	if d, err := OpenDashboard(t.Context(), bare.Dir); err != nil || d.Addr != "" || d.Reason == "" {
		t.Errorf("open on a daemon with no local listener = %+v, %v; want a reason", d, err)
	}
}
