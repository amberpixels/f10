package services

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
)

// A Listener is one TCP port a process of this user listens on.
type Listener struct {
	Port    int
	PID     int
	Command string
	// Dir is the process's working folder, "" when it could not be read.
	Dir string
	// PGID is the process's group, and Parents its ancestors, nearest first.
	PGID    int
	Parents []int
}

// A Checkout is one of the project's checkouts and the task its branch
// belongs to, "" for the main checkout or a branch of no task.
type Checkout struct {
	Path string
	Task string
}

// CheckoutOf is the checkout dir is inside, the deepest one when they nest.
func CheckoutOf(checkouts []Checkout, dir string) (Checkout, bool) {
	var (
		best  Checkout
		found bool
	)

	for _, c := range checkouts {
		if inside(dir, c.Path) && (!found || len(c.Path) > len(best.Path)) {
			best, found = c, true
		}
	}

	return best, found
}

// inside reports dir being root or below it, with symlinks resolved, since
// a process reports its folder resolved and a checkout may be named through one.
func inside(dir, root string) bool {
	if dir == "" || root == "" {
		return false
	}

	dir, root = resolved(dir), resolved(root)

	rel, err := filepath.Rel(root, dir)

	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

// resolved is path with its symlinks resolved, as far as it exists: a
// folder removed since the read still resolves through its parents.
func resolved(path string) string {
	path = filepath.Clean(path)

	for dir, rest := path, ""; ; {
		if target, err := filepath.EvalSymlinks(dir); err == nil {
			return filepath.Join(target, rest)
		}

		parent := filepath.Dir(dir)
		if parent == dir {
			return path
		}

		dir, rest = parent, filepath.Join(filepath.Base(dir), rest)
	}
}

// Owns reports whether a listener is the run's own: its process is in the
// command's group, descends from the wrapper, or holds the run's port from
// inside the run's folder. The last two keep a command that starts a
// process manager, or a child that takes a session of its own, one entry.
func Owns(run Run, l Listener) bool {
	if !run.Up() {
		return false
	}

	if run.State.PGID > 0 && l.PGID == run.State.PGID {
		return true
	}

	if run.State.PID > 0 {
		if slices.Contains(l.Parents, run.State.PID) {
			return true
		}
	}

	return run.Port > 0 && l.Port == run.Port && inside(l.Dir, run.Checkout)
}

// An Outside is a server nobody started through f10, found by its port and
// the checkout its process runs in.
type Outside struct {
	Listener

	Checkout Checkout
}

// Outsiders are the listeners inside one of checkouts that no run owns.
// The process asking is left out: a daemon started from a checkout listens too.
func Outsiders(listeners []Listener, runs []Run, checkouts []Checkout) []Outside {
	var out []Outside

	self := os.Getpid()

next:
	for _, l := range listeners {
		if l.PID == self {
			continue
		}

		c, ok := CheckoutOf(checkouts, l.Dir)
		if !ok {
			continue
		}

		for _, r := range runs {
			if Owns(r, l) {
				continue next
			}
		}

		out = append(out, Outside{Listener: l, Checkout: c})
	}

	return out
}

// procs is each process's parent and group, as `ps` prints them.
type procs map[int][2]int

// readProcs reads every process's parent and group in one call.
func readProcs(ctx context.Context) procs {
	out, err := output(ctx, "ps", "-axo", "pid=,ppid=,pgid=")
	if err != nil {
		return nil
	}

	return parseProcs(out)
}

func parseProcs(out string) procs {
	ps := procs{}

	for line := range strings.SplitSeq(out, "\n") {
		f := strings.Fields(line)
		if len(f) != 3 {
			continue
		}

		pid, err1 := strconv.Atoi(f[0])
		ppid, err2 := strconv.Atoi(f[1])
		pgid, err3 := strconv.Atoi(f[2])

		if err1 == nil && err2 == nil && err3 == nil {
			ps[pid] = [2]int{ppid, pgid}
		}
	}

	return ps
}

// fill gives each listener its group and its ancestors.
func (ps procs) fill(ls []Listener) {
	for i := range ls {
		p, ok := ps[ls[i].PID]
		if !ok {
			continue
		}

		ls[i].PGID = p[1]

		// bounded, so a parent loop in a torn read ends
		for pid, n := p[0], 0; pid > 1 && n < 64; n++ {
			ls[i].Parents = append(ls[i].Parents, pid)

			next, ok := ps[pid]
			if !ok {
				break
			}

			pid = next[0]
		}
	}
}

// portOf is the port at the end of an address such as *:3000 or [::1]:3000.
func portOf(addr string) (int, bool) {
	_, after, ok := strings.CutLast(addr, ":")
	if !ok {
		return 0, false
	}

	port, err := strconv.Atoi(after)

	return port, err == nil && port > 0
}

// output runs a system tool and gives what it printed. lsof exits 1 when
// one of the pids it was asked about is gone, with the rest printed, so
// output wins over the exit code.
func output(ctx context.Context, name string, args ...string) (string, error) {
	out, err := exec.CommandContext(ctx, name, args...).Output()
	if len(out) > 0 {
		return string(out), nil
	}

	return "", err
}
