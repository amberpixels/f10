package main

import "testing"

func TestAdd(t *testing.T) {
	totals := map[string]int{}
	add(totals, "tea 2")
	add(totals, "tea 3")
	add(totals, "not a count")

	if len(totals) != 1 || totals["tea"] != 5 {
		t.Errorf("totals = %v", totals)
	}
}
