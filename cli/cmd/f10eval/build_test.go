package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// checkDist asks the binary it is given to check dist/f10, and passes its
// refusal on with the fix.
func TestCheckDist(t *testing.T) {
	t.Parallel()

	root := t.TempDir()
	writeFile(t, filepath.Join(root, "skills", "plan", "SKILL.md"), "plan")

	// the fake f10 refuses once the source changes, as edition build --check would
	bin := filepath.Join(t.TempDir(), "f10")
	script := `#!/bin/sh
[ "$1 $2 $3 $4" = "edition build --check --source" ] || exit 2
grep -q edited "$5/skills/plan/SKILL.md" || exit 0
echo "f10: $7 is stale against the source (skills/plan/SKILL.md differs)" >&2
exit 1
`

	if err := os.WriteFile(bin, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}

	if err := checkDist(t.Context(), root, bin); err != nil {
		t.Errorf("a fresh dist/f10: %v", err)
	}

	writeFile(t, filepath.Join(root, "skills", "plan", "SKILL.md"), "edited")

	err := checkDist(t.Context(), root, bin)
	if err == nil || !strings.Contains(err.Error(), "dist/f10 is stale") ||
		!strings.Contains(err.Error(), "skills/plan/SKILL.md differs") || !strings.Contains(err.Error(), "just build") {
		t.Errorf("a stale dist/f10: %v", err)
	}
}
