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

func TestLargest(t *testing.T) {
	totals := map[string]int{"tea": 5, "jam": 9, "oats": 5}

	got := largest(totals, 2)
	if len(got) != 2 || got[0].name != "jam" || got[1].name != "oats" {
		t.Errorf("largest = %v", got)
	}
}
