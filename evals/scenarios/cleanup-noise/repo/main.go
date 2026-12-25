// Command tally sums the counts it reads on stdin, one `<name> <count>` per line.
package main

import (
	"bufio"
	"fmt"
	"os"
	"strconv"
	"strings"
)

// Previously this took a file name, but now it reads stdin instead.
func main() {
	totals := map[string]int{}

	in := bufio.NewScanner(os.Stdin)
	for in.Scan() {
		add(totals, in.Text())
	}

	for name, n := range totals {
		fmt.Println(name, n)
	}
}

func add(totals map[string]int, line string) {
	fields := strings.Fields(line)
	if len(fields) != 2 {
		return
	}

	if n, err := strconv.Atoi(fields[1]); err == nil {
		totals[fields[0]] += n
	}
}
