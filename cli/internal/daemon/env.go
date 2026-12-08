package daemon

import (
	"slices"
	"strings"

	"github.com/amberpixels/f10/cli/internal/agenthost"
	"github.com/amberpixels/f10/cli/internal/edition"
)

// driveEnvPrefixes and driveEnvKeys are the environment a drive passes to
// its commands: what git, gh, glab, the agent host, claude and f10 itself read.
var (
	driveEnvPrefixes = append([]string{"LC_", "XDG_", "GH_", "GLAB_", "F10_", "CLAUDE_"}, agenthost.EnvPrefixes()...)
	driveEnvKeys     = []string{
		"PATH", "HOME", "USER", "LOGNAME", "SHELL", "TMPDIR", "LANG", "TERM", "SSH_AUTH_SOCK",
		"GITHUB_TOKEN", "GITLAB_TOKEN",
	}
)

func DriveEnv(environ, extra []string) []string {
	var out []string

	for _, kv := range environ {
		key, _, ok := strings.Cut(kv, "=")
		if !ok {
			continue
		}

		// each batch types its own edition's prefix, never the daemon's
		if key == edition.Env {
			continue
		}

		if slices.Contains(driveEnvKeys, key) || slices.Contains(extra, key) ||
			slices.ContainsFunc(driveEnvPrefixes, func(p string) bool { return strings.HasPrefix(key, p) }) {
			out = append(out, kv)
		}
	}

	return out
}
