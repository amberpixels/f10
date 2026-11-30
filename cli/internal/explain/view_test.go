package explain

import (
	"strings"
	"testing"
)

func TestPromptRows(t *testing.T) {
	t.Parallel()

	for _, c := range []struct {
		input string
		cols  int
		want  int
	}{
		{"", 80, 1},
		{"why?", 80, 1},
		{strings.Repeat("a", 78), 80, 1}, // `> ` plus 78 fills the row exactly
		{strings.Repeat("a", 79), 80, 2},
		{"日本語", 6, 2}, // wide runes count two columns each
	} {
		if got := promptRows(c.input, c.cols); got != c.want {
			t.Errorf("promptRows(%d bytes, %d) = %d, want %d", len(c.input), c.cols, got, c.want)
		}
	}
}
