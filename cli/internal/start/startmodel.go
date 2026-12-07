package start

import (
	"cmp"
	"fmt"
	"os"

	"github.com/amberpixels/f10/cli/internal/agentctl"
	"github.com/amberpixels/f10/cli/internal/facts"
	"github.com/amberpixels/f10/cli/internal/launch"
	"github.com/amberpixels/f10/cli/internal/storage"
)

// AgentArgs is the agent's command line: the profile's flags through its
// kind, and each task-file dir of the storage root plus extra when that root
// sits outside the worktree, so writing plans and findings there asks no
// permission. extra is a dir only some projects use, such as FilesTasksDir.
func AgentArgs(p agentctl.Profile, root storage.Root, worktree string, extra ...string) []string {
	args := p.Args()
	if !root.Outside(worktree) {
		return args
	}

	for _, d := range grantedDirs(root, extra) {
		args = append(args, "--add-dir", d)
	}

	return args
}

// drivenSettings sets launch.DrivenEnv for the session: Claude Code applies
// a settings env to its own process, so every hook it runs inherits it.
var drivenSettings = `{"env":{"` + launch.DrivenEnv + `":"1"}}`

// LaunchArgs is AgentArgs for a launch, marked as a drive's when driven:
// the mark goes first, because --add-dir takes every argument after it.
func LaunchArgs(p agentctl.Profile, root storage.Root, worktree string, driven bool, extra ...string) []string {
	args := AgentArgs(p, root, worktree, extra...)
	if !driven || cmp.Or(p.Kind, agentctl.DefaultKind) != agentctl.DefaultKind {
		return args
	}

	return append([]string{"--settings", drivenSettings}, args...)
}

// makeStorageDirs creates the dirs AgentArgs names, since claude refuses a
// write under an --add-dir that was missing at launch.
func makeStorageDirs(root storage.Root, extra ...string) error {
	for _, d := range grantedDirs(root, extra) {
		if err := os.MkdirAll(d, 0o750); err != nil {
			return fmt.Errorf("creating the storage dirs: %w", err)
		}
	}

	return nil
}

// grantedDirs is the one list the grant and the mkdir both read, so a dir is
// never granted without existing or created without its grant.
func grantedDirs(root storage.Root, extra []string) []string {
	dirs := root.TaskFileDirs()
	for _, d := range extra {
		if d != "" {
			dirs = append(dirs, d)
		}
	}

	return dirs
}

// FilesTasksDir is the files tracker's task dir when it lies at the storage
// root's tasks/, the one place start grants it; any other tracker, or a
// tracker.dir declared elsewhere, gets "".
func FilesTasksDir(e *facts.Effective, root storage.Root) string {
	if e == nil || root == "" || e.TrackerKind != facts.TrackerFiles || e.TasksDir != root.Tasks() {
		return ""
	}

	return e.TasksDir
}
