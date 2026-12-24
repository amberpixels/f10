package main

import (
	"cmp"
	"slices"
)

type row struct {
	name string
	n    int
}

// largest is the top rows by total, or every row when top is 0. Equal totals
// sort by name, because map order would shuffle them between runs.
func largest(totals map[string]int, top int) []row {
	rows := make([]row, 0, len(totals))
	for name, n := range totals {
		rows = append(rows, row{name, n})
	}

	slices.SortFunc(rows, func(a, b row) int {
		return cmp.Or(cmp.Compare(b.n, a.n), cmp.Compare(a.name, b.name))
	})

	if top > 0 && top < len(rows) {
		rows = rows[:top]
	}

	return rows
}
