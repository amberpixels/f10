// Package agenthost chooses the terminal that hosts f10's agents. It is the
// only package outside the backend's own that imports one, and a leaf, so
// asknotify, the daemon and doctor reach the host without importing agents.
package agenthost

import (
	"github.com/amberpixels/f10/cli/internal/agentctl"
	"github.com/amberpixels/f10/cli/internal/herdr"
)

// New is the host's backend answering from dir, under env's session, or
// this process's environment when env is nil.
func New(dir string, env []string) agentctl.Backend {
	return herdr.Backend{Dir: dir, Env: env}
}

// Here is where this process runs inside the host.
func Here() agentctl.Place { return New("", nil).Here() }

// HereIn is where a client whose environment is env runs inside the host.
func HereIn(env []string) agentctl.Place { return New("", env).Here() }

// EnvPrefixes are the variable prefixes the host reads its session from.
func EnvPrefixes() []string { return New("", nil).EnvPrefixes() }

// NotInside is the host's refusal of a process outside it, for a refusal
// built without a backend call.
func NotInside() error { return herdr.ErrNotInside }
