package layout

import (
	"os"
	"testing"

	"github.com/amberpixels/f10/cli/internal/testenv"
)

// The loader tests move HOME per case and can reach the shim's go build, so
// the Go caches are pinned to the runner's before any case moves it.
func TestMain(m *testing.M) {
	testenv.PinGoDirs(os.Getenv("HOME"))
	os.Exit(m.Run())
}
