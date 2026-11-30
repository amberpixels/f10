package layout

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// f10-load-conventions.sh walks a fixed list, not a glob, so a file added to
// conventions/ without a list entry would never load. This pins the two.
func TestConventionsListMatchesDir(t *testing.T) {
	bin := filepath.Dir(scriptPath(t))

	out, err := exec.Command(filepath.Join(bin, "f10-load-conventions.sh")).Output()
	if err != nil {
		t.Fatalf("f10-load-conventions.sh: %v", err)
	}

	var carried []string
	for line := range strings.SplitSeq(string(out), "\n") {
		if rest, ok := strings.CutPrefix(line, "carries: "); ok {
			carried = strings.Fields(rest)
		}
	}

	if strings.Contains(string(out), "MISSING - ") {
		t.Errorf("f10-load-conventions.sh names a file that does not exist:\n%s", out)
	}

	files, err := filepath.Glob(filepath.Join(bin, "..", "conventions", "*.md"))
	if err != nil {
		t.Fatalf("glob: %v", err)
	}

	var onDisk []string
	for _, f := range files {
		onDisk = append(onDisk, strings.TrimSuffix(filepath.Base(f), ".md"))
	}

	slices.Sort(onDisk)
	listed := slices.Sorted(slices.Values(carried))

	if !slices.Equal(listed, onDisk) {
		t.Errorf("f10-load-conventions.sh carries %v, conventions/ holds %v", listed, onDisk)
	}
}

// Claude Code cuts a Bash output past 30,000 characters, and every run loads
// the conventions, so they stay well under it.
func TestConventionsFitOneOutput(t *testing.T) {
	const budget = 25000

	out, err := exec.Command(filepath.Join(filepath.Dir(scriptPath(t)), "f10-load-conventions.sh")).Output()
	if err != nil {
		t.Fatalf("f10-load-conventions.sh: %v", err)
	}

	if n := len([]rune(string(out))); n > budget {
		t.Errorf("f10-load-conventions.sh prints %d characters, over the %d budget", n, budget)
	}
}

// f10-inject.sh reloads the conventions after a compaction: one synchronous
// SessionStart entry, since an async one would arrive a turn late. A skill's
// first load is its preamble's, so no skill event runs the script.
func TestInjectHooks(t *testing.T) {
	bin := filepath.Dir(scriptPath(t))

	raw, err := os.ReadFile(filepath.Join(bin, "..", "hooks", "hooks.json"))
	if err != nil {
		t.Fatalf("hooks.json: %v", err)
	}

	var cfg struct {
		Hooks map[string][]struct {
			Hooks []struct {
				Command string `json:"command"`
				Async   bool   `json:"async"`
			} `json:"hooks"`
		} `json:"hooks"`
	}
	if err := json.Unmarshal(raw, &cfg); err != nil {
		t.Fatalf("hooks.json: %v", err)
	}

	const want = `"${CLAUDE_PLUGIN_ROOT}"/bin/f10-inject.sh`

	for event, wantN := range map[string]int{"UserPromptExpansion": 0, "PreToolUse": 0, "SessionStart": 1} {
		n := 0
		for _, group := range cfg.Hooks[event] {
			for _, h := range group.Hooks {
				if h.Command != want {
					continue
				}

				n++
				if h.Async {
					t.Errorf("%s: f10-inject.sh is async; its context would arrive a turn late", event)
				}
			}
		}

		if n != wantN {
			t.Errorf("%s: %d f10-inject.sh entries, want %d", event, n, wantN)
		}
	}
}

// Every skill that runs a step loads its context through the preamble, so a
// skill added without the line fails here.
func TestSkillsCarryThePreamble(t *testing.T) {
	bin := filepath.Dir(scriptPath(t))

	dirs, err := filepath.Glob(filepath.Join(bin, "..", "skills", "*", "SKILL.md"))
	if err != nil {
		t.Fatalf("glob: %v", err)
	}

	// these run the f10 binary and no step; start --propose loads its own
	binaryOnly := []string{"board", "drive", "finish", "inbox", "read", "start", "status"}

	for _, d := range dirs {
		name := filepath.Base(filepath.Dir(d))
		if slices.Contains(binaryOnly, name) {
			continue
		}

		b, err := os.ReadFile(d)
		if err != nil {
			t.Fatal(err)
		}

		line := "!`\"${CLAUDE_PLUGIN_ROOT}/bin/f10\" preamble --root \"${CLAUDE_PLUGIN_ROOT}\" " + name + "`"
		if !strings.Contains(string(b), line) {
			t.Errorf("skills/%s/SKILL.md has no preamble line %s", name, line)
		}
	}
}
