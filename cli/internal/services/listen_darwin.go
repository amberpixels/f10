package services

import (
	"context"
	"strconv"
	"strings"
)

// Listeners is every TCP port this user's processes listen on, read with
// lsof: the listening sockets first, then the folder and the program of each
// process.
func Listeners(ctx context.Context) ([]Listener, error) {
	out, err := output(ctx, "lsof", "-nP", "-iTCP", "-sTCP:LISTEN", "-Fpcn")
	if err != nil {
		return nil, err
	}

	ls := parseLsofListeners(out)
	if len(ls) == 0 {
		return nil, nil
	}

	pids := make([]string, 0, len(ls))
	for _, l := range ls {
		pids = append(pids, strconv.Itoa(l.PID))
	}

	list := strings.Join(pids, ",")

	if files, err := output(ctx, "lsof", "-nP", "-a", "-d", "cwd,txt", "-Fpfn", "-p", list); err == nil {
		dirs, exes := parseLsofFiles(files)
		fillFiles(ls, dirs, exes)
	}

	if out, err := output(ctx, "ps", "-o", "pid=,args=", "-p", list); err == nil {
		args := parseArgs(out)
		for i := range ls {
			ls[i].Args = args[ls[i].PID]
		}
	}

	readProcs(ctx).fill(ls)

	return ls, nil
}
