package services

import (
	"context"
	"strconv"
	"strings"
)

// Listeners is every TCP port this user's processes listen on, read with
// lsof: the listening sockets first, then the folders of their processes.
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

	if dirs, err := output(ctx, "lsof", "-a", "-d", "cwd", "-Fpn", "-p", strings.Join(pids, ",")); err == nil {
		fillDirs(ls, parseLsofDirs(dirs))
	}

	readProcs(ctx).fill(ls)

	return ls, nil
}
