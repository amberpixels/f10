package explainrun

import "testing"

var (
	Args   = args
	Hidden = hidden
)

// UseClaude makes the lookup find a claude that is never run.
func UseClaude(t *testing.T, found error) {
	was := lookClaude
	lookClaude = func([]string) (string, error) { return "/bin/claude", found }

	t.Cleanup(func() { lookClaude = was })
}
