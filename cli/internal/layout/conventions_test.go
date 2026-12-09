package layout

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// A skill that runs a step reads the conventions from its own include
// fences, so a file added to conventions/ must join every such fence.
func TestSkillsIncludeEveryConvention(t *testing.T) {
	bin := filepath.Dir(scriptPath(t))

	files, err := filepath.Glob(filepath.Join(bin, "..", "conventions", "*.md"))
	if err != nil {
		t.Fatalf("glob: %v", err)
	}

	skills, err := filepath.Glob(filepath.Join(bin, "..", "skills", "*", "SKILL.md"))
	if err != nil {
		t.Fatalf("glob: %v", err)
	}

	for _, sk := range skills {
		name := filepath.Base(filepath.Dir(sk))
		if slices.Contains(binaryOnly, name) && name != "start" {
			continue
		}

		b, err := os.ReadFile(sk)
		if err != nil {
			t.Fatal(err)
		}

		for _, f := range files {
			if inc := "conventions/" + filepath.Base(f); !includes(string(b), inc) {
				t.Errorf("skills/%s/SKILL.md includes no %s", name, inc)
			}
		}

		if !includes(string(b), "commands") {
			t.Errorf("skills/%s/SKILL.md includes no command reference", name)
		}
	}
}

// binaryOnly skills run the f10 binary and no step. start's propose path is
// the exception, so start includes the conventions but has no facts line.
var binaryOnly = []string{"board", "finish", "inbox", "read", "resume", "start", "status"}

// includes reports whether an include fence of text names name.
func includes(text, name string) bool {
	for line := range strings.SplitSeq(text, "\n") {
		if rest, ok := strings.CutPrefix(line, "<!-- edition: include "); ok &&
			slices.Contains(strings.Fields(strings.TrimSuffix(rest, "-->")), name) {
			return true
		}
	}

	return false
}

// f10-inject.sh names the running skill's file after a compaction: one
// synchronous SessionStart entry, since an async one would arrive a turn late.
// A skill carries its own text, so no skill event runs the script.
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

// Every skill that runs a step prints its project load through the facts
// line, and says what to do when the host shows the line unrun.
func TestSkillsCarryTheFactsLine(t *testing.T) {
	bin := filepath.Dir(scriptPath(t))

	dirs, err := filepath.Glob(filepath.Join(bin, "..", "skills", "*", "SKILL.md"))
	if err != nil {
		t.Fatalf("glob: %v", err)
	}

	const fallback = "If the line above shows a command instead of its output, run that command as your first call."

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
			t.Errorf("skills/%s/SKILL.md has no facts line %s", name, line)
		}

		if !strings.Contains(string(b), fallback) {
			t.Errorf("skills/%s/SKILL.md does not say to run the facts line when it shows unrun", name)
		}
	}
}
