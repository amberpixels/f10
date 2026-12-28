package remote

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"

	f10v1 "github.com/amberpixels/f10/cli/gen/f10/v1"
	"github.com/amberpixels/f10/cli/gen/f10/v1/f10v1connect"
)

// A code is spent by its first exchange, and one older than a minute is
// refused, so what a url, a process list or a transcript keeps opens nothing.
func TestLocalCodeWorksOnceForAMinute(t *testing.T) {
	t.Parallel()

	now := time.Date(2026, 12, 28, 12, 0, 0, 0, time.UTC)
	l := &Local{Dir: t.TempDir(), Now: func() time.Time { return now }}

	if _, ok := l.Exchange("never issued"); ok {
		t.Error("a code never issued was exchanged")
	}

	code, err := l.Code()
	if err != nil {
		t.Fatal(err)
	}

	token, ok := l.Exchange(code)
	if !ok || !strings.HasPrefix(token, tokenPrefix) {
		t.Fatalf("exchange = %q, %v; want the session token", token, ok)
	}

	if _, ok := l.Exchange(code); ok {
		t.Error("a spent code was exchanged again")
	}

	// a second code gives the same session, so two tabs share one
	second, _ := l.Code()
	if again, ok := l.Exchange(second); !ok || again != token {
		t.Errorf("the second code gave %q, %v; want the same session", again, ok)
	}

	old, _ := l.Code()
	now = now.Add(codeLife)

	if _, ok := l.Exchange(old); ok {
		t.Error("a code a minute old was exchanged")
	}

	fresh, _ := l.Code()
	if _, ok := l.Exchange(fresh); !ok {
		t.Error("a fresh code was refused after an old one expired")
	}

	if len(l.codes) != 0 {
		t.Errorf("%d codes kept after every one was spent or expired", len(l.codes))
	}
}

func TestLocalPortFollowsTheSetting(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	l := &Local{Dir: dir}

	if l.Port() != DefaultLocalPort {
		t.Errorf("port = %d with no setting, want %d", l.Port(), DefaultLocalPort)
	}

	if err := WriteConfig(dir, Config{LocalPort: 7999}); err != nil {
		t.Fatal(err)
	}

	if l.Port() != 7999 {
		t.Errorf("port = %d, want the setting's 7999", l.Port())
	}
}

// The local listener answers only under its own name, keeps the token check
// on the API with the scope limits a saved token has, gives its own session
// every scope, and lets the code exchange through with no token.
func TestLocalHandlerChecksHostAndToken(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()

	reader, err := NewStore(dir).Add("reader", []Scope{ScopeRead}, time.Now())
	if err != nil {
		t.Fatal(err)
	}

	l := &Local{Dir: dir, App: http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("the page"))
	})}

	code, err := l.Code()
	if err != nil {
		t.Fatal(err)
	}

	session, _ := l.Exchange(code)

	mux := http.NewServeMux()
	mux.Handle(f10v1connect.NewTaskServiceHandler(f10v1connect.UnimplementedTaskServiceHandler{}))
	mux.Handle(f10v1connect.NewDaemonServiceHandler(f10v1connect.UnimplementedDaemonServiceHandler{}))

	// the handler needs the port it is served on, which the server picks
	var h http.Handler

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { h.ServeHTTP(w, r) }))
	t.Cleanup(srv.Close)

	u, _ := url.Parse(srv.URL)
	port, _ := strconv.Atoi(u.Port())
	h = l.Handler(mux, port)

	tasks := func(token string) f10v1connect.TaskServiceClient {
		return f10v1connect.NewTaskServiceClient(&http.Client{Transport: bearer{token}}, srv.URL)
	}
	daemons := func(token string) f10v1connect.DaemonServiceClient {
		return f10v1connect.NewDaemonServiceClient(&http.Client{Transport: bearer{token}}, srv.URL)
	}

	ctx := context.Background()

	for _, c := range []struct {
		name string
		call func() error
		code connect.Code
		says string
	}{
		{"no token", func() error {
			_, err := tasks("").GetTask(ctx, connect.NewRequest(&f10v1.GetTaskRequest{}))
			return err
		}, connect.CodeUnauthenticated, "device token"},
		{"a spent code is no token", func() error {
			_, err := tasks(code).GetTask(ctx, connect.NewRequest(&f10v1.GetTaskRequest{}))
			return err
		}, connect.CodeUnauthenticated, "unknown or revoked"},
		{"the session reads", func() error {
			_, err := tasks(session).FindTasks(ctx, connect.NewRequest(&f10v1.FindTasksRequest{}))
			return err
		}, connect.CodeUnimplemented, ""},
		{"the session creates", func() error {
			_, err := tasks(session).CreateTask(ctx, connect.NewRequest(&f10v1.CreateTaskRequest{}))
			return err
		}, connect.CodeUnimplemented, ""},
		{"a saved read token reads", func() error {
			_, err := tasks(reader).GetTask(ctx, connect.NewRequest(&f10v1.GetTaskRequest{}))
			return err
		}, connect.CodeUnimplemented, ""},
		{"a saved read token keeps its limits", func() error {
			_, err := tasks(reader).CreateTask(ctx, connect.NewRequest(&f10v1.CreateTaskRequest{}))
			return err
		}, connect.CodePermissionDenied, "lacks the start scope"},
		{"the exchange takes no token", func() error {
			_, err := daemons("").ExchangeDashboardCode(ctx, connect.NewRequest(&f10v1.ExchangeDashboardCodeRequest{}))
			return err
		}, connect.CodeUnimplemented, ""},
		{"opening the dashboard is socket only", func() error {
			_, err := daemons(session).OpenDashboard(ctx, connect.NewRequest(&f10v1.OpenDashboardRequest{}))
			return err
		}, connect.CodePermissionDenied, "unix socket"},
		{"stop is socket only", func() error {
			_, err := daemons(session).StopDaemon(ctx, connect.NewRequest(&f10v1.StopDaemonRequest{}))
			return err
		}, connect.CodePermissionDenied, "unix socket"},
	} {
		err := c.call()
		if got := connect.CodeOf(err); got != c.code || !strings.Contains(err.Error(), c.says) {
			t.Errorf("%s: %v (%s), want %s saying %q", c.name, err, got, c.code, c.says)
		}
	}

	get := func(host string) (int, string) {
		req, _ := http.NewRequestWithContext(ctx, http.MethodGet, srv.URL+"/project", http.NoBody)
		req.Host = host

		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()

		buf := make([]byte, 64)
		n, _ := res.Body.Read(buf)

		return res.StatusCode, string(buf[:n])
	}

	if code, body := get(u.Host); code != http.StatusOK || body != "the page" {
		t.Errorf("the page under the listener's own name = %d %q", code, body)
	}

	if code, _ := get("localhost:" + u.Port()); code != http.StatusOK {
		t.Errorf("the page as localhost = %d, want 200", code)
	}

	// a name another site rebound to 127.0.0.1, and another port's page
	for _, host := range []string{"evil.example:" + u.Port(), "127.0.0.1:1", "127.0.0.1"} {
		if code, _ := get(host); code != http.StatusForbidden {
			t.Errorf("host %s = %d, want 403", host, code)
		}
	}
}

// On the tailnet neither dashboard procedure answers, whatever the token.
func TestTailnetRefusesTheDashboardProcedures(t *testing.T) {
	t.Parallel()

	store := NewStore(t.TempDir())

	full, err := store.Add("full", Scopes, time.Now())
	if err != nil {
		t.Fatal(err)
	}

	mux := http.NewServeMux()
	mux.Handle(f10v1connect.NewDaemonServiceHandler(f10v1connect.UnimplementedDaemonServiceHandler{}))

	srv := httptest.NewServer(Auth(store, mux))
	t.Cleanup(srv.Close)

	c := f10v1connect.NewDaemonServiceClient(&http.Client{Transport: bearer{full}}, srv.URL)
	ctx := context.Background()

	_, err = c.OpenDashboard(ctx, connect.NewRequest(&f10v1.OpenDashboardRequest{}))
	if connect.CodeOf(err) != connect.CodePermissionDenied || !strings.Contains(err.Error(), "unix socket") {
		t.Errorf("open on the tailnet = %v, want the socket-only refusal", err)
	}

	_, err = c.ExchangeDashboardCode(ctx, connect.NewRequest(&f10v1.ExchangeDashboardCodeRequest{Code: "x"}))
	if connect.CodeOf(err) != connect.CodePermissionDenied || !strings.Contains(err.Error(), "local listener") {
		t.Errorf("exchange on the tailnet = %v, want the local-only refusal", err)
	}

	bare := f10v1connect.NewDaemonServiceClient(http.DefaultClient, srv.URL)
	_, err = bare.ExchangeDashboardCode(ctx, connect.NewRequest(&f10v1.ExchangeDashboardCodeRequest{}))
	if connect.CodeOf(err) != connect.CodeUnauthenticated {
		t.Errorf("exchange on the tailnet with no token = %v, want Unauthenticated", err)
	}

	// the way into the local listener, not a project's dashboard reads,
	// which any read token may call
	for _, p := range Procedures(Token{Scopes: Scopes}) {
		if p == f10v1connect.DaemonServiceOpenDashboardProcedure ||
			p == f10v1connect.DaemonServiceExchangeDashboardCodeProcedure {
			t.Errorf("a full token's procedures list %s", p)
		}
	}
}
