//go:build unix

package shell_test

import (
	"os"
	"testing"

	"github.com/amberpixels/f10/cli/internal/shell"
	"github.com/amberpixels/f10/cli/internal/testenv"
)

// The detach hook runs first: this test binary is Detached's middle process.
func TestMain(m *testing.M) {
	shell.RunDetached()

	if dir := os.Getenv(clientEnv); dir != "" {
		runClient(dir)
	}

	testenv.Main(m)
}
