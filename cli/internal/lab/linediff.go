package lab

// matchLines pairs the lines a and b share, by a Myers shortest edit script:
// m[i] is the index in b of a[i], or -1 when a[i] was removed. The pairs
// rise in both a and b, as a diff's equal lines do.
func matchLines(a, b []string) []int {
	m := make([]int, len(a))
	for i := range m {
		m[i] = -1
	}

	// the shared head and tail are matched outright, so the search below
	// runs only over the changed middle, which is small for an edit
	lo := 0
	for lo < len(a) && lo < len(b) && a[lo] == b[lo] {
		m[lo] = lo
		lo++
	}

	ha, hb := len(a), len(b)
	for ha > lo && hb > lo && a[ha-1] == b[hb-1] {
		ha--
		hb--
		m[ha] = hb
	}

	for _, p := range myers(a[lo:ha], b[lo:hb]) {
		m[lo+p[0]] = lo + p[1]
	}

	return m
}

// maxEdits caps the edit distance myers searches. Its saved frontiers
// grow with the square of the distance, so past the cap a file is taken as
// rewritten outright: about 8 MB at most, rather than gigabytes for a large
// file replaced line by line.
const maxEdits = 1000

// myers is the equal pairs of a shortest edit script from a to b, or none
// when the script is longer than maxEdits.
func myers(a, b []string) [][2]int {
	n, k := len(a), len(b)
	if n == 0 || k == 0 {
		return nil
	}

	limit := min(n+k, maxEdits)
	off := limit + 1
	v := make([]int, 2*off+1)

	// trace[d] is the frontier before round d, which reaches diagonals -d..d
	var trace [][]int

	for d := 0; d <= limit; d++ {
		trace = append(trace, append([]int(nil), v[off-d:off+d+1]...))

		for diag := -d; diag <= d; diag += 2 {
			var x int
			if diag == -d || (diag != d && v[off+diag-1] < v[off+diag+1]) {
				x = v[off+diag+1]
			} else {
				x = v[off+diag-1] + 1
			}

			y := x - diag
			for x < n && y < k && a[x] == b[y] {
				x++
				y++
			}

			v[off+diag] = x

			if x >= n && y >= k {
				return backtrack(trace, a, b, d)
			}
		}
	}

	return nil
}

// backtrack walks the saved frontiers from the end to recover the equal
// pairs, in rising order.
func backtrack(trace [][]int, a, b []string, d int) [][2]int {
	x, y := len(a), len(b)

	var pairs [][2]int

	for ; d > 0; d-- {
		t := trace[d]
		at := func(diag int) int { return t[diag+d] }
		diag := x - y

		var prev int
		if diag == -d || (diag != d && at(diag-1) < at(diag+1)) {
			prev = diag + 1
		} else {
			prev = diag - 1
		}

		px := at(prev)
		py := px - prev

		for x > px && y > py {
			x--
			y--
			pairs = append(pairs, [2]int{x, y})
		}

		x, y = px, py
	}

	for x > 0 && y > 0 {
		x--
		y--
		pairs = append(pairs, [2]int{x, y})
	}

	for i, j := 0, len(pairs)-1; i < j; i, j = i+1, j-1 {
		pairs[i], pairs[j] = pairs[j], pairs[i]
	}

	return pairs
}
