package hostops

import (
	"context"
	"strings"
	"testing"

	"github.com/amberpixels/f10/cli/internal/seam"
	"github.com/amberpixels/f10/cli/internal/shell"
)

// A read list, a host without statuses included, is reused until statusTTL
// passes, so a long-lived daemon sees a repository turn statuses on.
func TestStatusesExpire(t *testing.T) {
	ForgetStatuses()
	t.Cleanup(ForgetStatuses)

	reads := 0
	answer := `{"data":{"repository":{"planningStatuses":{"nodes":[]}}}}`

	seam.Swap(t, &shell.Capture, func(_ context.Context, _, _ string, args ...string) (shell.Result, error) {
		if !strings.Contains(strings.Join(args, " "), "planningStatuses") {
			t.Fatalf("unexpected call %v", args)
		}

		reads++

		return shell.Result{Stdout: answer}, nil
	})

	h := NewHost("gh", t.TempDir())
	for range 2 {
		if h.HasStatuses(t.Context()) {
			t.Fatal("statuses on a host that has none")
		}
	}

	if reads != 1 {
		t.Fatalf("reads %d, want one cached unsupported answer", reads)
	}

	seam.Swap(t, &statusTTL, 0)

	answer = `{"data":{"repository":{"planningStatuses":{"nodes":[` +
		`{"id":"IS_1","name":"Done","category":{"key":"completed","state":"CLOSED"}}]}}}}`
	if !h.HasStatuses(t.Context()) || reads != 2 {
		t.Errorf("reads %d after the TTL, want a fresh read that finds statuses", reads)
	}
}
