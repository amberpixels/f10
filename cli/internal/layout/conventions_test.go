package layout

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// A skill that runs a step reads the core convention from its own include
// fence. The command reference stays out of every skill, because a command's
// --help gives its flags when a run needs them.
func TestSkillsIncludeTheCoreConvention(t *testing.T) {
	bin := binDir(t)

	skills, err := filepath.Glob(filepath.Join(bin, "..", "skills", "*", "SKILL.md"))
	if err != nil {
		t.Fatalf("glob: %v", err)
	}

	for _, sk := range skills {
		name := filepath.Base(filepath.Dir(sk))

		b, err := os.ReadFile(sk)
		if err != nil {
			t.Fatal(err)
		}

		if includes(string(b), "commands") {
			t.Errorf("skills/%s/SKILL.md includes the command reference", name)
		}

		if slices.Contains(binaryOnly, name) && name != "start" {
			continue
		}

		if !includes(string(b), "conventions/core.md") {
			t.Errorf("skills/%s/SKILL.md includes no conventions/core.md", name)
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
	bin := binDir(t)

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
	bin := binDir(t)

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

// A permission wait ends when its tool finishes or fails, so the three
// events share one tool list. A dialog for a tool the PostToolUse hooks do
// not see would open a wait nothing ends. The prompt hook is synchronous,
// because the line naming the answer must arrive with the prompt.
func TestWaitHooksShareOneToolList(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join(binDir(t), "..", "hooks", "hooks.json"))
	if err != nil {
		t.Fatalf("hooks.json: %v", err)
	}

	var cfg struct {
		Hooks map[string][]struct {
			Matcher string `json:"matcher"`
			Hooks   []struct {
				Async bool `json:"async"`
			} `json:"hooks"`
		} `json:"hooks"`
	}
	if err := json.Unmarshal(raw, &cfg); err != nil {
		t.Fatalf("hooks.json: %v", err)
	}

	matcher := func(event string) string {
		groups := cfg.Hooks[event]
		if len(groups) != 1 {
			t.Fatalf("%s: %d groups, want one", event, len(groups))
		}

		return groups[0].Matcher
	}

	want := matcher("PostToolUse")
	if want == "" {
		t.Fatal("PostToolUse has no matcher")
	}

	for _, event := range []string{"PostToolUseFailure", "PermissionRequest"} {
		if got := matcher(event); got != want {
			t.Errorf("%s matches %q, PostToolUse %q", event, got, want)
		}
	}

	for _, group := range cfg.Hooks["UserPromptSubmit"] {
		for _, h := range group.Hooks {
			if h.Async {
				t.Error("UserPromptSubmit is async; the answer line would arrive a turn late")
			}
		}
	}
}
