//go:build unix

package daemon

import (
	"context"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/reflect/protoregistry"

	_ "github.com/amberpixels/f10/cli/gen/agents/v1" // registers its services' descriptors
	"github.com/amberpixels/f10/cli/gen/f10/v1/f10v1connect"
)

// A stream ends only when its client goes, so a drain that waited for one
// would wait out its whole limit.
func TestNoStreamHoldsUpADrain(t *testing.T) {
	t.Parallel()

	streams := 0

	for _, pkg := range []protoreflect.FullName{"f10.v1", "agents.v1"} {
		protoregistry.GlobalFiles.RangeFilesByPackage(pkg, func(fd protoreflect.FileDescriptor) bool {
			for i := range fd.Services().Len() {
				svc := fd.Services().Get(i)
				for j := range svc.Methods().Len() {
					m := svc.Methods().Get(j)
					stream := m.IsStreamingServer() || m.IsStreamingClient()
					path := "/" + string(svc.FullName()) + "/" + string(m.Name())

					want := 1
					if stream || path == f10v1connect.DaemonServiceHelloProcedure {
						want = 0
					}

					if stream {
						streams++
					}

					s := &Server{}
					h := s.stamp(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
						if s.calls != 1 || len(s.waits) != want {
							t.Errorf("%s in flight: calls %d, waited for %d; want it open and %d waited for",
								path, s.calls, len(s.waits), want)
						}
					}))
					h.ServeHTTP(
						httptest.NewRecorder(),
						httptest.NewRequestWithContext(t.Context(), http.MethodPost, path, nil),
					)
				}
			}

			return true
		})
	}

	if streams == 0 {
		t.Error("no stream found in the services' descriptors")
	}
}

// open starts a request on path over the socket in dir, and ends once its
// reply did. The channel says whether the reply came whole.
func open(t *testing.T, dir, path string) <-chan bool {
	t.Helper()

	whole := make(chan bool, 1)

	go func() {
		req, _ := http.NewRequestWithContext(t.Context(), http.MethodPost, SocketURL+path, http.NoBody)

		res, err := SocketHTTP(dir).Do(req)
		if err == nil {
			_ = res.Body.Close()
		}

		whole <- err == nil && res.StatusCode == http.StatusOK
	}()

	return whole
}

// holding serves every call by holding it until release closes or its
// client goes.
func holding(release <-chan struct{}) func(*Server) http.Handler {
	return func(*Server) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			select {
			case <-release:
			case <-r.Context().Done():
			}

			w.WriteHeader(http.StatusOK)
		})
	}
}

func inFlight(s *Server) int {
	s.mu.Lock()
	defer s.mu.Unlock()

	return s.calls
}

// A stream that is cut starts the newer daemon, because its client only asks
// again. Nothing open starts none, and a hello in flight is nothing open.
func TestAHandoverCutsAStreamAndStartsTheNextDaemon(t *testing.T) {
	t.Parallel()

	for name, path := range map[string]string{
		"a followed log": f10v1connect.ServiceServiceWatchServiceLogsProcedure,
		"nothing open":   "",
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			var started atomic.Int32

			s := &Server{
				Dir: runDir(t), Version: "0.1.0", Child: shellChild, Handler: holding(nil),
				HandOver: func(context.Context, string, string) error {
					started.Add(1)

					return nil
				},
			}
			done := serve(t, s)

			want := int32(0)

			if path != "" {
				want = 1

				open(t, s.Dir, path)
				waitFor(t, "the stream", func() bool { return inFlight(s) > 0 })
			}

			if _, err := Hello(t.Context(), s.Dir, "0.2.0"); err != nil {
				t.Fatal(err)
			}

			select {
			case <-done:
			case <-time.After(10 * time.Second):
				t.Fatal("the handover waits for the stream")
			}

			if got := started.Load(); got != want {
				t.Errorf("started the next daemon %d times, want %d", got, want)
			}
		})
	}
}

// Only a stream over the socket has a client that follows into the next
// daemon: a page on this machine loses its session with the old one.
func TestWhichStreamsStartTheNextDaemon(t *testing.T) {
	t.Parallel()

	for name, c := range map[string]struct {
		path, addr string
		want       int
	}{
		"a log over the socket": {f10v1connect.ServiceServiceWatchServiceLogsProcedure, "@", 1},
		"a log on a local page": {f10v1connect.ServiceServiceWatchServiceLogsProcedure, "127.0.0.1:5000", 0},
		"a hello":               {f10v1connect.DaemonServiceHelloProcedure, "@", 0},
		"a call":                {f10v1connect.RunServiceFinishProcedure, "@", 0},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			s := &Server{}
			got := -1
			req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, c.path, nil)
			req.RemoteAddr = c.addr

			s.stamp(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { got = s.streams })).
				ServeHTTP(httptest.NewRecorder(), req)

			if got != c.want || s.streams != 0 {
				t.Errorf("streams %d in flight and %d after, want %d and 0", got, s.streams, c.want)
			}
		})
	}
}

// A call that ends by itself gets its time: the daemon stays until it
// replied, says meanwhile what it waits for, and a client that waits says so
// once and then goes on.
func TestADrainWaitsForACallAndSaysSo(t *testing.T) {
	t.Parallel()

	release := make(chan struct{})
	s := &Server{Dir: runDir(t), Version: "0.1.0", Child: shellChild, Handler: holding(release)}
	done := serve(t, s)

	if st, err := GetStatus(t.Context(), s.Dir, "0.1.0"); err != nil || st.Drain != nil {
		t.Fatalf("a daemon that runs on reports a drain: %+v, %v", st.Drain, err)
	}

	began := time.Now()
	whole := open(t, s.Dir, f10v1connect.RunServiceFinishProcedure)

	waitFor(t, "the finish", func() bool { return inFlight(s) > 0 })

	var (
		lines []string
		next  = make(chan error, 1)
	)

	e := &Ensurer{
		Dir: s.Dir, Version: "0.2.0", Driven: new(bool),
		Waiting: func(line string) { lines = append(lines, line) },
		Spawn: func(context.Context) error {
			serve(t, &Server{Dir: s.Dir, Version: "0.2.0", Child: shellChild})

			return nil
		},
	}

	// the hello that starts the handover, as the client's first
	if _, err := Hello(t.Context(), s.Dir, "0.2.0"); err != nil {
		t.Fatal(err)
	}

	go func() {
		_, err := e.Ensure(t.Context())
		next <- err
	}()

	time.Sleep(waitQuiet + time.Second)

	st, err := GetStatus(t.Context(), s.Dir, "0.2.0")
	if err != nil || st.Drain == nil {
		t.Fatalf("the draining daemon reports no drain: %v", err)
	}

	if c := st.Drain.Calls; len(c) != 1 || c[0].Name != "RunService/Finish" ||
		c[0].Since.Before(began.Add(-time.Second)) {
		t.Errorf("it waits for %+v, want the finish alone", c)
	}

	if left := st.Drain.Until.Sub(st.Drain.Since); left < callsWait-time.Second || left > callsWait+time.Minute {
		t.Errorf("it waits %s at the latest, want about %s", left, callsWait)
	}

	select {
	case <-done:
		t.Fatal("the daemon went before the finish replied")
	default:
	}

	close(release)

	if !<-whole {
		t.Error("the finish lost its reply")
	}

	if err := <-next; err != nil {
		t.Errorf("the client did not go on: %v", err)
	}

	if !slices.Equal(lines, []string{
		"the f10 daemon is upgrading to 0.2.0 once the work in flight ends: f10 daemon status shows it",
	}) {
		t.Errorf("the client said %q, want the upgrade once", lines)
	}
}

// A handover that is over in a moment is not worth a line, and a held lease
// with no answer may be a daemon that is starting.
func TestAShortWaitSaysNothing(t *testing.T) {
	t.Parallel()

	said := func(line string) { t.Errorf("said %q", line) }

	dir := runDir(t)
	serve(t, &Server{Dir: dir, Version: "0.1.0", Child: shellChild})

	e := &Ensurer{Dir: dir, Version: "0.2.0", Driven: new(bool), Waiting: said, Spawn: func(context.Context) error {
		serve(t, &Server{Dir: dir, Version: "0.2.0", Child: shellChild})

		return nil
	}}
	if _, err := e.Ensure(t.Context()); err != nil {
		t.Fatal(err)
	}

	held := runDir(t)

	l, err := lock(held, lockDaemon)
	if err != nil {
		t.Fatal(err)
	}
	defer l.Release()

	e = &Ensurer{Dir: held, Version: "0.2.0", Waiting: said, DrainWait: waitQuiet + 500*time.Millisecond}
	if err := e.gone(t.Context(), ""); err == nil {
		t.Error("a held lease reads as gone")
	}
}

// The line names what the wait is for: another release, the same one
// rebuilt, or a plain stop.
func TestWaitingLine(t *testing.T) {
	t.Parallel()

	for want, c := range map[string]struct {
		info Info
		to   string
	}{
		"is upgrading to 0.2.0 ":              {Info{Refresh: &Refresh{Version: "0.2.0"}}, ""},
		"is upgrading to 0.3.0 ":              {Info{}, "0.3.0"},
		"is restarting on its rebuilt binary": {Info{Refresh: &Refresh{Version: "0.1.0", Rebuilt: true}}, ""},
		"is stopping ":                        {Info{}, ""},
	} {
		if got := c.info.waitingLine(c.to); !strings.Contains(got, want) {
			t.Errorf("%q lacks %q", got, want)
		}
	}
}
