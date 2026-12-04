package lab

import (
	"slices"
	"strconv"
	"strings"
	"testing"
)

func TestMatchLines(t *testing.T) {
	t.Parallel()

	for _, c := range []struct {
		name, a, b string
		want       []int
	}{
		{"same", "a b c", "a b c", []int{0, 1, 2}},
		{"insert", "a c", "a b c", []int{0, 2}},
		{"delete", "a b c", "a c", []int{0, -1, 1}},
		{"replace", "a b c", "a x c", []int{0, -1, 2}},
		{"to empty", "a b", "", []int{-1, -1}},
		{"from empty", "", "a b", []int{}},
		{"repeats", "x a x a x", "a x a x a", []int{-1, 0, 1, 2, 3}},
	} {
		got := matchLines(strings.Fields(c.a), strings.Fields(c.b))
		if !slices.Equal(got, c.want) {
			t.Errorf("%s: matchLines = %v, want %v", c.name, got, c.want)
		}
	}
}

// TestMatchLinesIsAnEditScript checks on larger inputs that every pair is
// equal, both sides rise, and the match is as long as an LCS.
func TestMatchLinesIsAnEditScript(t *testing.T) {
	t.Parallel()

	a := strings.Split("p q r s t u v w x y z p q r", "")
	b := strings.Split("q r x s t v w p y z q r s", "")

	m := matchLines(a, b)

	last, n := -1, 0

	for i, j := range m {
		if j < 0 {
			continue
		}

		if a[i] != b[j] || j <= last {
			t.Fatalf("pair %d->%d breaks the script: %v", i, j, m)
		}

		last = j
		n++
	}

	if want := lcs(a, b); n != want {
		t.Errorf("matched %d lines, the longest common run is %d", n, want)
	}
}

func lcs(a, b []string) int {
	dp := make([][]int, len(a)+1)
	for i := range dp {
		dp[i] = make([]int, len(b)+1)
	}

	for i, v := range slices.Backward(a) {
		for j := len(b) - 1; j >= 0; j-- {
			if v == b[j] {
				dp[i][j] = dp[i+1][j+1] + 1
			} else {
				dp[i][j] = max(dp[i+1][j], dp[i][j+1])
			}
		}
	}

	return dp[0][0]
}

// TestMatchLinesCapsTheSearch rewrites a large file line by line: past
// maxEdits the middle is taken as replaced, quickly and in bounded memory.
func TestMatchLinesCapsTheSearch(t *testing.T) {
	t.Parallel()

	const n = 5000

	a, b := make([]string, n), make([]string, n)
	for i := range n {
		a[i], b[i] = "a"+strconv.Itoa(i), "b"+strconv.Itoa(i)
	}

	a[n/2], b[n/2] = "shared", "shared"
	a[150], b[150] = "near", "near"

	m := matchLines(a, b)
	if m[n/2] != -1 {
		t.Errorf("matched across a rewrite past the cap: %d", m[n/2])
	}

	// within the cap the same shape still matches
	if got := matchLines(a[:300], b[:300]); got[150] != 150 {
		t.Errorf("small rewrite lost its shared line: %d", got[150])
	}
}
