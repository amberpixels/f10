package finish

import "testing"

func TestWontDoArgs(t *testing.T) {
	for _, c := range []struct {
		args                []string
		task, reason, other string
		fails               bool
	}{
		{args: nil, reason: "wont-do"},
		{args: []string{"FT-1"}, task: "FT-1", reason: "wont-do"},
		{args: []string{"duplicate", "FT-12"}, reason: "duplicate", other: "FT-12"},
		{args: []string{"Superseded", "FT-1", "FT-12"}, task: "FT-1", reason: "superseded", other: "FT-12"},
		{args: []string{"wont-do", "FT-1"}, task: "FT-1", reason: "wont-do"},
		{args: []string{"duplicate"}, fails: true},
		{args: []string{"FT-1", "FT-2"}, fails: true},
		{args: []string{"duplicate", "FT-1", "FT-2", "FT-3"}, fails: true},
	} {
		task, reason, other, err := wontDoArgs(c.args)
		if c.fails {
			if err == nil {
				t.Errorf("%v: parsed as %q %q %q", c.args, task, reason, other)
			}

			continue
		}

		if err != nil || task != c.task || reason != c.reason || other != c.other {
			t.Errorf("%v = %q %q %q, %v", c.args, task, reason, other, err)
		}
	}
}
