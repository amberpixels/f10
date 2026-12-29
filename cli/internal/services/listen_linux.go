package services

import (
	"context"
	"os"
	"strconv"
)

// Listeners is every TCP port this user's processes listen on, read with
// ss, each process's folder from /proc.
func Listeners(ctx context.Context) ([]Listener, error) {
	out, err := output(ctx, "ss", "-ltnpH")
	if err != nil {
		return nil, err
	}

	ls := parseSS(out)

	for i := range ls {
		if dir, err := os.Readlink("/proc/" + strconv.Itoa(ls[i].PID) + "/cwd"); err == nil {
			ls[i].Dir = dir
		}
	}

	readProcs(ctx).fill(ls)

	return ls, nil
}
