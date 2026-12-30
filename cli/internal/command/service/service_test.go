package service

import (
	"strings"
	"testing"

	f10v1 "github.com/amberpixels/f10/cli/gen/f10/v1"
)

// A record says dashboard for a start from f10 web, whenever it was written,
// and a person reads the UI's name.
func TestRenderNamesTheUI(t *testing.T) {
	t.Parallel()

	var b strings.Builder

	Render(&b, &f10v1.ListServicesResponse{Shared: []*f10v1.ServiceRun{
		{Service: "worker", Run: "r1", StartedBy: "dashboard"},
		{Service: "api", Run: "r2", StartedBy: "agent"},
	}})

	out := b.String()
	if !strings.Contains(out, "by f10 web") || !strings.Contains(out, "by agent") ||
		strings.Contains(out, "dashboard") {
		t.Errorf("rendered:\n%s", out)
	}
}
