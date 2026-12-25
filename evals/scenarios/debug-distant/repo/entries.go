package main

import (
	"bufio"
	"fmt"
	"io"
	"strconv"
	"strings"
)

// An entry is one thing bought, its amount in cents.
type entry struct {
	what  string
	cents int
}

func readEntries(r io.Reader) ([]entry, error) {
	var entries []entry

	in := bufio.NewScanner(r)
	for in.Scan() {
		what, amount, ok := strings.Cut(strings.TrimSpace(in.Text()), " ")
		if !ok {
			continue
		}

		cents, err := parseAmount(amount)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", what, err)
		}

		entries = append(entries, entry{what, cents})
	}

	return entries, in.Err()
}

// parseAmount reads an amount such as 12 or 3.25 as cents.
func parseAmount(s string) (int, error) {
	whole, part, _ := strings.Cut(s, ".")

	units, err := strconv.Atoi(whole)
	if err != nil {
		return 0, fmt.Errorf("bad amount %q", s)
	}

	if part == "" {
		return units * 100, nil
	}

	cents, err := strconv.Atoi(part)
	if err != nil || len(part) > 2 {
		return 0, fmt.Errorf("bad amount %q", s)
	}

	return units*100 + cents, nil
}
