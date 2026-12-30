package web

import "testing"

// The link opens the project's Candidates page by its main checkout, which a worktree
// of it shares, and carries the code in its fragment, never in the query.
func TestLink(t *testing.T) {
	t.Parallel()

	for _, c := range []struct {
		name, main string
		now        bool
		want       string
	}{
		{"a checkout", "/code/widgets", false, "http://127.0.0.1:7411/project?p=%2Fcode%2Fwidgets#code=abc"},
		{
			"a path with a space", "/my code/widgets", false,
			"http://127.0.0.1:7411/project?p=%2Fmy+code%2Fwidgets#code=abc",
		},
		{"no project", "", false, "http://127.0.0.1:7411/#code=abc"},
		{"Now", "/code/widgets", true, "http://127.0.0.1:7411/now?p=%2Fcode%2Fwidgets#code=abc"},
		{"Now, no project", "", true, "http://127.0.0.1:7411/#code=abc"},
	} {
		if got := Link("127.0.0.1:7411", c.main, "abc", c.now); got != c.want {
			t.Errorf("%s: link = %s, want %s", c.name, got, c.want)
		}
	}
}
