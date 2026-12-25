package main

import (
	"cmp"
	"fmt"
	"slices"
	"strings"
)

// report is a line per thing bought, sorted by name, then the total.
func report(entries []entry) string {
	sums := map[string]int{}
	total := 0

	for _, e := range entries {
		sums[e.what] += e.cents
		total += e.cents
	}

	names := make([]string, 0, len(sums))
	for what := range sums {
		names = append(names, what)
	}

	slices.SortFunc(names, cmp.Compare[string])

	var b strings.Builder

	for _, what := range names {
		fmt.Fprintf(&b, "%s %s\n", what, money(sums[what]))
	}

	fmt.Fprintf(&b, "total %s\n", money(total))

	return b.String()
}

func money(cents int) string {
	return fmt.Sprintf("%d.%02d", cents/100, cents%100)
}
