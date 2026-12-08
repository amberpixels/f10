package mcp_test

import (
	"context"
	"net/http"
	"testing"

	"connectrpc.com/connect"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	agentsv1 "github.com/amberpixels/f10/cli/gen/agents/v1"
	"github.com/amberpixels/f10/cli/gen/agents/v1/agentsv1connect"
	"github.com/amberpixels/f10/cli/internal/edition"
	"github.com/amberpixels/f10/cli/internal/mcp"
)

// editionStub reads the edition a call reached the API with.
type editionStub struct {
	agentsv1connect.UnimplementedInboxServiceHandler

	seen string
}

func (e *editionStub) ListAsks(
	ctx context.Context, _ *connect.Request[agentsv1.ListAsksRequest],
) (*connect.Response[agentsv1.ListAsksResponse], error) {
	e.seen = edition.From(ctx).Name()

	return connect.NewResponse(&agentsv1.ListAsksResponse{}), nil
}

// An MCP server run as an edition reaches the daemon's API in that edition,
// though it drops the caller context: the header carries it.
func TestToolCallsCarryTheEdition(t *testing.T) {
	t.Parallel()

	stub := &editionStub{}
	mux := http.NewServeMux()
	mux.Handle(agentsv1connect.NewInboxServiceHandler(stub))

	server := mcp.New(mcp.Options{
		Allow:   func(string) bool { return true },
		HTTP:    edition.Client(mcp.InProcess(edition.Middleware(mux), ""), edition.Of("acme")),
		BaseURL: "http://f10-daemon",
	})

	st, ct := sdk.NewInMemoryTransports()

	ss, err := server.Connect(t.Context(), st, nil)
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { _ = ss.Close() })

	cs, err := sdk.NewClient(&sdk.Implementation{Name: "test"}, nil).Connect(t.Context(), ct, nil)
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { _ = cs.Close() })

	if res, err := cs.CallTool(t.Context(), &sdk.CallToolParams{Name: "list_asks"}); err != nil || res.IsError {
		t.Fatalf("list_asks = %v, %v", res, err)
	}

	if stub.seen != "acme" {
		t.Errorf("the API saw edition %q, want acme", stub.seen)
	}
}
