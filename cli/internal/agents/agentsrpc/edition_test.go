package agentsrpc_test

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"connectrpc.com/connect"

	agentsv1 "github.com/amberpixels/f10/cli/gen/agents/v1"
	"github.com/amberpixels/f10/cli/gen/agents/v1/agentsv1connect"
	"github.com/amberpixels/f10/cli/internal/agents/agentsrpc"
	"github.com/amberpixels/f10/cli/internal/asks"
	"github.com/amberpixels/f10/cli/internal/edition"
	"github.com/amberpixels/f10/cli/internal/testkit"
)

// The daemon's inbox answers in the caller's edition: an acme client lists
// acme's asks, and a client that sends no edition lists f10's.
func TestInboxIsTheCallersEditions(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("F10_INBOX_DIR", "")

	acme := edition.Of("acme")
	testkit.Raised(t, asks.DirOf(acme), asks.Ask{Task: "FT-1", Root: "/r", Project: "r"})

	mux := http.NewServeMux()
	agentsrpc.Mount(mux, agentsrpc.Options{})

	srv := httptest.NewServer(edition.Middleware(mux))
	t.Cleanup(srv.Close)

	list := func(c connect.HTTPClient) int {
		t.Helper()

		res, err := agentsv1connect.NewInboxServiceClient(c, srv.URL).
			ListAsks(t.Context(), connect.NewRequest(&agentsv1.ListAsksRequest{}))
		if err != nil {
			t.Fatal(err)
		}

		return len(res.Msg.GetOpen())
	}

	if n := list(edition.Client(srv.Client(), acme)); n != 1 {
		t.Errorf("an acme caller lists %d asks, want acme's one", n)
	}

	if n := list(srv.Client()); n != 0 {
		t.Errorf("a caller with no edition lists %d asks, want f10's none", n)
	}
}
