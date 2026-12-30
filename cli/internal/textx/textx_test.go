package textx

import (
	"slices"
	"testing"
	"time"
)

func TestCut(t *testing.T) {
	t.Parallel()

	for _, c := range []struct {
		in   string
		n    int
		want string
	}{
		{"short", 10, "short"},
		{"exactly10!", 10, "exactly10!"},
		{"a longer title", 8, "a longe…"},
		{"表示幅の広い", 7, "表示幅…"},
	} {
		if got := Cut(c.in, c.n); got != c.want {
			t.Errorf("Cut(%q, %d) = %q, want %q", c.in, c.n, got, c.want)
		}
	}
}

func TestOrDash(t *testing.T) {
	t.Parallel()

	if OrDash("") != "-" || OrDash("x") != "x" {
		t.Errorf("OrDash: %q %q", OrDash(""), OrDash("x"))
	}
}

func TestAge(t *testing.T) {
	t.Parallel()

	now := time.Date(2026, 11, 9, 12, 0, 0, 0, time.UTC)

	for _, c := range []struct {
		d    time.Duration
		want string
	}{
		{-time.Minute, "0s"},
		{45 * time.Second, "45s"},
		{12 * time.Minute, "12m"},
		{5 * time.Hour, "5h"},
		{75 * time.Hour, "3d"},
	} {
		if got := Age(now, now.Add(-c.d)); got != c.want {
			t.Errorf("Age(%v) = %q, want %q", c.d, got, c.want)
		}
	}
}

func TestJoin(t *testing.T) {
	t.Parallel()

	for _, c := range []struct {
		in      []string
		and, or string
	}{
		{nil, "", ""},
		{[]string{"a"}, "a", "a"},
		{[]string{"a", "b"}, "a and b", "a or b"},
		{[]string{"a", "b", "c"}, "a, b and c", "a, b or c"},
	} {
		if got := JoinAnd(c.in); got != c.and {
			t.Errorf("JoinAnd(%q) = %q, want %q", c.in, got, c.and)
		}

		if got := JoinOr(c.in); got != c.or {
			t.Errorf("JoinOr(%q) = %q, want %q", c.in, got, c.or)
		}
	}
}

func TestFirstLineTrimmed(t *testing.T) {
	t.Parallel()

	for in, want := range map[string]string{"": "", "\n\n  a b  \nc": "a b", "one": "one", " x \r\n": "x"} {
		if got := FirstLineTrimmed(in); got != want {
			t.Errorf("FirstLineTrimmed(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestUnion(t *testing.T) {
	t.Parallel()

	if got := Union([]string{"b", "a"}, []string{"c", "a"}); !slices.Equal(got, []string{"a", "b", "c"}) {
		t.Errorf("Union = %q", got)
	}

	if got := Union(nil, []string{}); got != nil {
		t.Errorf("Union of nothing = %#v, want nil", got)
	}
}

func TestHasWords(t *testing.T) {
	for _, c := range []struct {
		text, query string
		want        bool
	}{
		{"Open the side panel", "panel side", true},
		{"Open the side panel", "  PANEL   op ", true},
		{"Open the side panel", "side pane window", false},
		{"Anything", "", true},
	} {
		if got := HasWords(c.text, c.query); got != c.want {
			t.Errorf("HasWords(%q, %q) = %v", c.text, c.query, got)
		}
	}
}
