//go:build unix

package main

import (
	"bytes"
	"context"
	"fmt"
	"net/http"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	f10v1 "github.com/amberpixels/f10/cli/gen/f10/v1"
	"github.com/amberpixels/f10/cli/gen/f10/v1/f10v1connect"
	"github.com/amberpixels/f10/cli/internal/api"
	"github.com/amberpixels/f10/cli/internal/apiclient"
	servicecmd "github.com/amberpixels/f10/cli/internal/command/service"
	"github.com/amberpixels/f10/cli/internal/daemon"
	"github.com/amberpixels/f10/cli/internal/services"
	"github.com/amberpixels/f10/cli/internal/target"
	"github.com/amberpixels/f10/cli/internal/testkit"
)

// followed is what the follower printed, read while it prints.
type followed struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (o *followed) Write(p []byte) (int, error) {
	o.mu.Lock()
	defer o.mu.Unlock()

	return o.b.Write(p)
}

func (o *followed) String() string {
	o.mu.Lock()
	defer o.mu.Unlock()

	return o.b.String()
}

func eventually(t *testing.T, what string, ok func() bool) {
	t.Helper()

	for deadline := time.Now().Add(15 * time.Second); !ok(); time.Sleep(20 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("waited 15s for %s", what)
		}
	}
}

// A daemon upgraded under a followed log goes in seconds, and the log goes
// on in the next one with every line once, a log still empty at the upgrade
// included.
func TestAFollowedLogGoesOnOverAnUpgrade(t *testing.T) {
	for name, before := range map[string]int{"a log with lines": 3, "an empty log": 0} {
		t.Run(name, func(t *testing.T) { followOverAnUpgrade(t, before) })
	}
}

func followOverAnUpgrade(t *testing.T, before int) {
	t.Helper()

	repo := testkit.TracedRepo(t, "main", "")

	at, err := target.At(t.Context(), repo, true, "service")
	if err != nil {
		t.Fatal(err)
	}

	reg := services.Registry{Dir: at.Layout.StorageRoot.Services()}
	if err := reg.Save(services.Spec{ID: "r1", Service: "web", Dir: repo, Checkout: repo}); err != nil {
		t.Fatal(err)
	}

	log, err := os.OpenFile(reg.LogPath("r1"), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	defer log.Close()

	var want strings.Builder

	lines := 0
	write := func(n int) {
		for range n {
			lines++
			fmt.Fprintf(&want, "line %d\n", lines)

			if _, err := fmt.Fprintf(log, "line %d\n", lines); err != nil {
				t.Fatal(err)
			}
		}
	}

	dir, err := os.MkdirTemp("/tmp", "f10s") //nolint:usetesting // t.TempDir's path is too long for a socket
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { _ = os.RemoveAll(dir) })

	ctx, stop := context.WithCancel(t.Context())

	var daemons sync.WaitGroup

	t.Cleanup(func() {
		stop()
		daemons.Wait()
	})

	serve := func(version string, handOver func(context.Context, string, string) error) <-chan struct{} {
		gone := make(chan struct{})
		s := &daemon.Server{
			Dir: dir, Version: version, HandOver: handOver,
			Handler: func(s *daemon.Server) http.Handler { return api.Handler(s) },
		}

		daemons.Go(func() {
			defer close(gone)

			if err := s.Serve(ctx); err != nil {
				t.Errorf("daemon %s: %v", version, err)
			}
		})
		eventually(t, "daemon "+version, func() bool {
			info, err := daemon.Hello(ctx, dir, version)

			return err == nil && info.Version == version
		})

		return gone
	}

	dial := func(context.Context) (*apiclient.Clients, error) { //nolint:unparam // FollowLog's dial can fail
		hc := daemon.SocketHTTP(dir)

		return &apiclient.Clients{Services: f10v1connect.NewServiceServiceClient(hc, daemon.SocketURL)}, nil
	}

	handed := make(chan struct{})
	old := serve("0.1.0", func(context.Context, string, string) error {
		close(handed)

		return nil
	})

	write(before)

	var (
		out   followed
		ended = make(chan error, 1)
		req   = &f10v1.WatchServiceLogsRequest{
			Service: "web", Follow: true, Tail: 2, Caller: &f10v1.CallerContext{Checkout: repo, Cwd: repo},
		}
	)

	following, leave := context.WithCancel(ctx)
	defer leave()

	c, _ := dial(ctx)

	go func() { ended <- servicecmd.FollowLog(following, &out, c, req, dial) }()

	if before > 0 {
		eventually(t, "the log's end", func() bool { return strings.Contains(out.String(), "line 3") })
	} else {
		// nothing is printed for an empty log, and its first poll is done by then
		time.Sleep(time.Second)
	}

	began := time.Now()

	if _, err := daemon.Hello(ctx, dir, "0.2.0"); err != nil {
		t.Fatal(err)
	}

	select {
	case <-old:
	case <-time.After(15 * time.Second):
		t.Fatal("the handover waits for the followed log")
	}

	t.Logf("the old daemon went in %s", time.Since(began).Round(time.Millisecond))

	select {
	case <-handed:
	default:
		t.Error("nothing starts the next daemon for the log")
	}

	// more than the tail, so a follower that starts over misses some
	write(5)
	serve("0.2.0", nil)
	eventually(t, "the lines of the gap", func() bool {
		return strings.Contains(out.String(), fmt.Sprintf("line %d\n", lines))
	})
	write(1)
	eventually(t, "the lines after it", func() bool {
		return strings.Contains(out.String(), fmt.Sprintf("line %d\n", lines))
	})

	leave()

	if err := <-ended; err != nil {
		t.Errorf("the follower ended with %v", err)
	}

	// the tail of 2 leaves the first of three lines out
	expect := want.String()
	if before > 0 {
		expect = strings.TrimPrefix(expect, "line 1\n")
	}

	if out.String() != expect {
		t.Errorf("printed\n%swant\n%s", out.String(), expect)
	}

	if run, ok := reg.Current(services.SharedKey, "web"); !ok || run.ID != "r1" {
		t.Errorf("the service's run changed to %+v", run)
	}
}
