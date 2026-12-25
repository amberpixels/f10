package main

import (
	"strings"
	"testing"
)

func TestReport(t *testing.T) {
	entries, err := readEntries(strings.NewReader("lunch 12\ncoffee 3.25\nlunch 9.40\n"))
	if err != nil {
		t.Fatal(err)
	}

	if got, want := report(entries), "coffee 3.25\nlunch 21.40\ntotal 24.65\n"; got != want {
		t.Errorf("report = %q, want %q", got, want)
	}
}
