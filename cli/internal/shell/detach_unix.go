//go:build unix

package shell

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"slices"
	"strings"
	"syscall"
	"time"
)

// A Detach is a process to start orphaned. A nil Env is this process's own,
// and a nil Stdout or Stderr is /dev/null.
type Detach struct {
	Exe            string
	Args           []string
	Env            []string
	Stdout, Stderr *os.File
}

// Start runs this binary as a middle process that starts d in a session of
// its own and exits at once, so init adopts d. Setsid alone keeps d the
// caller's child, and an agent host that stops the caller by killing its
// process tree would take d with it.
func (d Detach) Start() error {
	self, err := os.Executable()
	if err != nil {
		return err
	}

	devnull, err := os.Open(os.DevNull)
	if err != nil {
		return err
	}
	defer devnull.Close()

	env := d.Env
	if env == nil {
		env = os.Environ()
	}

	// the target gets its stdio on fd 3 and 4, never the stderr pipe read
	// here: Wait would block on a daemon holding it
	var stderr bytes.Buffer

	//nolint:noctx // waited on; it exits as soon as its target starts
	cmd := exec.Command(self, append([]string{d.Exe}, d.Args...)...)
	cmd.Env = append(withoutDetach(env), DetachEnv+"=1")
	cmd.Stderr = &stderr
	cmd.ExtraFiles = []*os.File{orNull(d.Stdout, devnull), orNull(d.Stderr, devnull)}
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	cmd.WaitDelay = 2 * time.Second

	if err := cmd.Run(); err != nil {
		if msg := strings.TrimSpace(stderr.String()); msg != "" {
			return fmt.Errorf("%w: %s", err, msg)
		}

		return err
	}

	return nil
}

// Detached starts exe orphaned, its output dropped: it outlives the hook
// that starts it and that hook's whole process tree.
func Detached(exe string, args ...string) error {
	return Detach{Exe: exe, Args: args}.Start()
}

// RunDetached is Detach's middle process: with DetachEnv set it starts its
// argv and exits, else it returns. main calls it first, so nothing else runs
// in the middle process.
func RunDetached() {
	if os.Getenv(DetachEnv) == "" {
		return
	}

	if err := startTarget(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}

	os.Exit(0)
}

func startTarget(argv []string) error {
	if len(argv) == 0 {
		return errors.New("detach: no command to start")
	}

	stdout, stderr := os.NewFile(3, "stdout"), os.NewFile(4, "stderr")

	// fd 3 and 4 reach the target as its fd 1 and 2, not again as 3 and 4
	syscall.CloseOnExec(3)
	syscall.CloseOnExec(4)

	//nolint:noctx,gosec // the argv Detach.Start passed; the target outlives this process by design
	cmd := exec.Command(argv[0], argv[1:]...)
	cmd.Env = withoutDetach(os.Environ())
	cmd.Stdout, cmd.Stderr = stdout, stderr
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}

	if err := cmd.Start(); err != nil {
		return err
	}

	return cmd.Process.Release()
}

func withoutDetach(env []string) []string {
	return slices.DeleteFunc(slices.Clone(env), func(kv string) bool {
		return strings.HasPrefix(kv, DetachEnv+"=")
	})
}

func orNull(f, devnull *os.File) *os.File {
	if f == nil {
		return devnull
	}

	return f
}
