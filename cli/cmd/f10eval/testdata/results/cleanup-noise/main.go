// Command tally sums the counts it reads on stdin, one `<name> <count>` per line.
package main

import (
	"bufio"
	"flag"
	"fmt"
	"os"
	"strconv"
	"strings"
)

// Previously this took a file name, but now it reads stdin instead.
func main() {
	top := flag.Int("top", 0, "print only the `N` largest totals; 0 prints all")
	flag.Parse()

	totals := map[string]int{}

	in := bufio.NewScanner(os.Stdin)
	for in.Scan() {
		add(totals, in.Text())
	}

	for _, r := range largest(totals, *top) {
		fmt.Println(r.name, r.n)
	}
}

func add(totals map[string]int, line string) {
	// EV-1: the scale app ends its export with a NUL byte. Fields keeps it,
	// and the last count would then fail to parse and be dropped.
	line = strings.TrimRight(line, "\x00")

	fields := strings.Fields(line)
	if len(fields) != 2 {
		return
	}

	if n, err := strconv.Atoi(fields[1]); err == nil {
		totals[fields[0]] += n
	}
}
