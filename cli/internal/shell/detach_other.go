//go:build !unix

package shell

import (
	"os/exec"
)

// Detached starts exe and lets it go.
func Detached(exe string, args ...string) error {
	cmd := exec.Command(exe, args...) //nolint:noctx // this binary, outliving its caller by design
	if err := cmd.Start(); err != nil {
		return err
	}

	return cmd.Process.Release()
}

// RunDetached returns at once: off unix, Detached starts its process directly.
func RunDetached() {}
