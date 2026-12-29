package services

import (
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// parseLsofListeners reads `lsof -Fpcn` of listening sockets: a p line
// opens a process, c names it, and each n line is one socket's address.
// A port listened on over IPv4 and IPv6 is one listener.
func parseLsofListeners(out string) []Listener {
	var (
		ls  []Listener
		cur Listener
	)

	for line := range strings.SplitSeq(out, "\n") {
		if len(line) < 2 {
			continue
		}

		switch value := line[1:]; line[0] {
		case 'p':
			pid, _ := strconv.Atoi(value)
			cur = Listener{PID: pid}
		case 'c':
			cur.Command = value
		case 'n':
			port, ok := portOf(value)
			if !ok || cur.PID == 0 {
				continue
			}

			if !slices.ContainsFunc(ls, func(l Listener) bool { return l.PID == cur.PID && l.Port == port }) {
				l := cur
				l.Port = port
				ls = append(ls, l)
			}
		}
	}

	return ls
}

// parseLsofFiles reads `lsof -d cwd,txt -Fpfn`: each process's working
// folder, and the file it runs, which is the first of its txt files. The
// libraries it loaded follow.
func parseLsofFiles(out string) (map[int]string, map[int]string) {
	dirs, exes := map[int]string{}, map[int]string{}
	pid, fd := 0, ""

	for line := range strings.SplitSeq(out, "\n") {
		if len(line) < 2 {
			continue
		}

		switch line[0] {
		case 'p':
			pid, _ = strconv.Atoi(line[1:])
		case 'f':
			fd = line[1:]
		case 'n':
			switch {
			case pid == 0:
			case fd == "cwd":
				dirs[pid] = line[1:]
			case fd == "txt" && exes[pid] == "":
				exes[pid] = line[1:]
			}
		}
	}

	return dirs, exes
}

func fillFiles(ls []Listener, dirs, exes map[int]string) {
	for i := range ls {
		ls[i].Dir, ls[i].Exe = dirs[ls[i].PID], exes[ls[i].PID]
	}
}

// parseArgs reads `ps -o pid=,args=`: each process's first words. ps joins
// them with spaces, so a path that holds one is cut there.
func parseArgs(out string) map[int][]string {
	args := map[int][]string{}

	for line := range strings.SplitSeq(out, "\n") {
		f := strings.Fields(line)
		if len(f) < 2 {
			continue
		}

		if pid, err := strconv.Atoi(f[0]); err == nil {
			args[pid] = firstArgs(f[1:])
		}
	}

	return args
}

// ssUsers is one process in the users:(("name",pid=1,fd=2),...) column.
var ssUsers = regexp.MustCompile(`\("([^"]*)",pid=(\d+)`)

// parseSS reads `ss -ltnpH`: the local address is the fourth column, and
// the processes are in the last. A socket of another user has no process
// column and is left out.
func parseSS(out string) []Listener {
	var ls []Listener

	for line := range strings.SplitSeq(out, "\n") {
		f := strings.Fields(line)
		if len(f) < 4 {
			continue
		}

		port, ok := portOf(f[3])
		if !ok {
			continue
		}

		for _, m := range ssUsers.FindAllStringSubmatch(line, -1) {
			pid, _ := strconv.Atoi(m[2])

			if !slices.ContainsFunc(ls, func(l Listener) bool { return l.PID == pid && l.Port == port }) {
				ls = append(ls, Listener{Port: port, PID: pid, Command: m[1]})
			}
		}
	}

	return ls
}
