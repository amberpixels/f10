package config

import (
	"strings"
	"testing"
)

func TestAgree(t *testing.T) {
	t.Parallel()

	for in, want := range map[string]bool{"y\n": true, "YES\n": true, "yes": true, "\n": false, "": false, "n\n": false, "sure\n": false} {
		var out strings.Builder

		got, err := agree(strings.NewReader(in), &out, []string{"It will merge."})
		if err != nil || got != want {
			t.Errorf("%q = %t, %v", in, got, err)
		}

		if !strings.HasPrefix(out.String(), "It will merge.\nGo on?") {
			t.Errorf("asked %q", out.String())
		}
	}
}
