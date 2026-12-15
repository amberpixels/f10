package trace

import (
	"slices"
	"testing"
)

// AI attribution lines never reach a commit: a co-author trailer naming a
// tool, a session link and a "generated with" line are dropped, a paragraph
// left empty goes with them, and a person's co-author trailer stays.
func TestStripAttribution(t *testing.T) {
	t.Parallel()

	for name, c := range map[string]struct {
		in   []string
		want []string
		cut  int
	}{
		"plain": {
			[]string{"Fix the retry loop", "It ran one time too many."},
			[]string{"Fix the retry loop", "It ran one time too many."},
			0,
		},
		"a trailer paragraph of its own": {
			[]string{"Fix it", "Co-Authored-By: Claude <noreply@anthropic.com>"},
			[]string{"Fix it"},
			1,
		},
		"inside the body, with a session link": {
			[]string{
				"Fix it",
				"Why it broke.\n\nGenerated with [Claude Code](https://claude.com/claude-code)\n" +
					"Claude-Session: https://claude.ai/code/abc\nco-authored-by: GitHub Copilot <c@github.com>",
			},
			[]string{"Fix it", "Why it broke."},
			3,
		},
		"a person stays": {
			[]string{"Fix it", "Co-Authored-By: Aidan Painter <aidan@example.com>"},
			[]string{"Fix it", "Co-Authored-By: Aidan Painter <aidan@example.com>"},
			0,
		},
	} {
		got, cut := stripAttribution(c.in)
		if !slices.Equal(got, c.want) || cut != c.cut {
			t.Errorf("%s: %q, %d; want %q, %d", name, got, cut, c.want, c.cut)
		}
	}
}

// The git call takes the subject first and each paragraph as its own -m; a
// merge takes the base in place of commit's flags.
func TestGitArgs(t *testing.T) {
	t.Parallel()

	msg := []string{"Subject", "Body", "Task: FT-1"}

	for name, c := range map[string]struct {
		base string
		all  bool
		want []string
	}{
		"commit":     {"", false, []string{"commit", "-m", "Subject", "-m", "Body", "-m", "Task: FT-1"}},
		"commit all": {"", true, []string{"commit", "--all", "-m", "Subject", "-m", "Body", "-m", "Task: FT-1"}},
		"merge": {
			"origin/main", true,
			[]string{"merge", "--no-edit", "origin/main", "-m", "Subject", "-m", "Body", "-m", "Task: FT-1"},
		},
	} {
		if got := gitArgs(c.base, c.all, msg); !slices.Equal(got, c.want) {
			t.Errorf("%s: %q, want %q", name, got, c.want)
		}
	}
}
