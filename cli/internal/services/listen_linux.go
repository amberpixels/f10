package services

import (
	"context"
	"os"
	"strconv"
	"strings"
)

// Listeners is every TCP port this user's processes listen on, read with
// ss, each process's folder and program from /proc.
func Listeners(ctx context.Context) ([]Listener, error) {
	out, err := output(ctx, "ss", "-ltnpH")
	if err != nil {
		return nil, err
	}

	ls := parseSS(out)

	for i := range ls {
		proc := "/proc/" + strconv.Itoa(ls[i].PID)

		if dir, err := os.Readlink(proc + "/cwd"); err == nil {
			ls[i].Dir = dir
		}

		// an update removes the file of a program still running
		if exe, err := os.Readlink(proc + "/exe"); err == nil {
			ls[i].Exe = strings.TrimSuffix(exe, " (deleted)")
		}

		if words, err := os.ReadFile(proc + "/cmdline"); err == nil {
			ls[i].Args = firstArgs(strings.Split(strings.TrimRight(string(words), "\x00"), "\x00"))
		}
	}

	readProcs(ctx).fill(ls)

	return ls, nil
}
