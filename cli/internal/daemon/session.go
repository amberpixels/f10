//go:build unix

package daemon

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"

	"github.com/amberpixels/f10/cli/internal/agenthost"
)

func sessionPath(dir string) string { return filepath.Join(dir, "session.json") }

// remember keeps env as the session the daemon's own host calls run
// under, when it comes from inside one. The caller holds mu. The daemon
// outlives the client that spawned it, so the newest session is the one
// most likely still alive.
func (s *Server) remember(env []string) {
	if !agenthost.HereIn(env).Inside || slices.Equal(env, s.session) {
		return
	}

	s.session = slices.Clone(env)

	raw, err := json.Marshal(s.session)
	if err == nil {
		err = os.WriteFile(sessionPath(s.Dir), raw, 0o600)
	}

	if err != nil {
		s.Log.Printf("keeping the session environment: %v", err)
	}
}

// loadSession reads the session a previous daemon kept.
func (s *Server) loadSession() {
	raw, err := os.ReadFile(sessionPath(s.Dir))
	if err != nil {
		return
	}

	var env []string
	if json.Unmarshal(raw, &env) == nil {
		s.mu.Lock()
		s.session = env
		s.mu.Unlock()
	}
}

// Remember keeps env as the newest local session, when it comes from inside
// one, as a watch or a drive call does.
func (s *Server) Remember(env []string) {
	s.mu.Lock()
	defer s.mu.Unlock()

	s.remember(env)
}

// StateDir is where the daemon keeps its files.
func (s *Server) StateDir() string { return s.Dir }

// SessionEnv is the newest local session's environment, nil before any
// client registered one.
func (s *Server) SessionEnv() []string {
	s.mu.Lock()
	defer s.mu.Unlock()

	return slices.Clone(s.session)
}
