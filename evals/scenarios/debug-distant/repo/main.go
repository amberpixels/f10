// Command expenses prints what was spent on each thing, and the total.
// It reads `<what> <amount>` lines on stdin.
package main

import (
	"fmt"
	"os"
)

func main() {
	entries, err := readEntries(os.Stdin)
	if err != nil {
		fmt.Fprintln(os.Stderr, "expenses:", err)
		os.Exit(1)
	}

	fmt.Print(report(entries))
}
