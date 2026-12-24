package state

import (
	"testing"
	"time"
)

// Only the read a read skill made is the user's: a later read in the chat,
// or one under another skill, leaves the record as it was.
func TestSkillRead(t *testing.T) {
	t.Parallel()

	dir, now := t.TempDir(), time.Unix(1_800_000_000, 0)
	step := func(skill, task string) {
		t.Helper()

		now = now.Add(time.Hour) // far past the hand-over's own freshness

		if skill != "" {
			if err := WriteArgs(dir, "s1", skill, task, now); err != nil {
				t.Fatal(err)
			}
		}

		now = now.Add(time.Second)

		if err := SkillRead(dir, "s1", task, now); err != nil {
			t.Fatal(err)
		}
	}

	for _, tc := range []struct{ name, skill, task, want string }{
		{"no skill yet", "", "FT-9", ""},
		{"a read skill", "read", "FT-1", "FT-1"},
		{"a related read in the chat", "", "FT-2", "FT-1"},
		{"a read under a judge", "judge", "FT-3", "FT-1"},
		{"the next read skill", "f10:read", "FT-4", "FT-4"},
	} {
		step(tc.skill, tc.task)

		if got := LastRead(dir, "s1"); got != tc.want {
			t.Errorf("%s: last read %q, want %q", tc.name, got, tc.want)
		}
	}

	ForgetRead(dir, "s1")

	if got := LastRead(dir, "s1"); got != "" {
		t.Errorf("a forgotten read answered %q", got)
	}
}
