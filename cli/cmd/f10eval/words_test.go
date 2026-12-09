package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/amberpixels/f10/cli/internal/preamble"
)

// A run's loaded words are its prompt skill's SKILL.md, every preamble the
// state log recorded, the plumbing results and each mid-run skill's body.
// A body's preamble block is left out, because the log counted it.
func TestWordsLoaded(t *testing.T) {
	t.Parallel()

	const plugin = "/Users/x/f10"

	root := t.TempDir()
	state := filepath.Join(root, "state")

	for path, body := range map[string]string{
		"skills/plan/SKILL.md": "one two three four",
		"state/s1" + preamble.RecordExt: `{"skill":"plan","words":100,"files":["conventions/voice.md","steps/plan.md"]}` + "\n" +
			`{"skill":"ship","words":20,"files":["steps/implement.md"]}` + "\n",
	} {
		if err := os.MkdirAll(filepath.Dir(filepath.Join(root, path)), 0o750); err != nil {
			t.Fatal(err)
		}

		if err := os.WriteFile(filepath.Join(root, path), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	start := startLoad(root, state, []string{"/f10:plan EV-1 && /f10:ship EV-1 --driven", "a later reply"})
	if start.Words != 124 {
		t.Errorf("start words %d, want 4 + 100 + 20", start.Words)
	}

	use := func(id, name string, in map[string]string) event {
		raw, _ := json.Marshal(in)

		return event{Type: "assistant", Message: &eventMessage{ID: id, Content: []eventBlock{
			{Type: "tool_use", ID: id, Name: name, Input: raw},
		}}}
	}
	result := func(id, text string) event {
		raw, _ := json.Marshal(text)

		return event{Type: "user", Message: &eventMessage{Content: []eventBlock{
			{Type: "tool_result", ToolUseID: id, Content: raw},
		}}}
	}
	text := func(s string) event {
		return event{Type: "user", Message: &eventMessage{Content: []eventBlock{{Type: "text", Text: s}}}}
	}

	events := []event{
		use("a", "Bash", map[string]string{"command": "f10-load-conventions.sh"}),
		result("a", "=== f10 conventions ===\ncarries: context report\nfive words"),
		use("b", "Bash", map[string]string{"command": "go test ./..."}),
		result("b", "work output is never counted"),
		use("c", "Read", map[string]string{"file_path": plugin + "/modes/driven.md"}),
		result("c", "     1\tmode\n     2\ttext"),
		use("d", "Skill", map[string]string{"skill": "f10:ship"}),
		result("d", "Launching skill: f10:ship"),
		text("ship body\n=== f10 preamble: /f10:ship EV-1 ===\nnot counted twice\n=== end f10 preamble ===\nmore"),
		use(
			"e",
			"Bash",
			map[string]string{
				"command": "f10-state.sh set ship running implement; f10-load-project.sh implement >/dev/null",
			},
		),
		result("e", "seven words of the implement step here"),
	}

	p, ids := plumbingOf(events, make([]int64, len(events)))
	if p.Calls != 4 {
		t.Fatalf("plumbing calls %d, want the load, the Read, the Skill and the badge-and-load", p.Calls)
	}

	l := transcriptLoad(events, ids)
	if want := 9 + 2 + 3 + 7; l.Words != want {
		t.Errorf("transcript words %d, want %d", l.Words, want)
	}

	l.add(start.Words, start.fileList()...)

	want := []string{
		"conventions/context.md", "conventions/report.md", "conventions/voice.md", "modes/driven.md",
		"skills/plan/SKILL.md", "skills/ship/SKILL.md", "steps/implement.md", "steps/plan.md",
	}
	if got := l.fileList(); !slices.Equal(got, want) {
		t.Errorf("files\n%v\nwant\n%v", got, want)
	}

	if strings.Contains(strings.Join(l.fileList(), " "), "null") {
		t.Error("a redirect read as a step")
	}
}

// The project load prints overlays and facts, never a step, because the
// built skill carries its steps, so a load names no plugin file.
func TestProjectLoadNamesNoStep(t *testing.T) {
	t.Parallel()

	for _, cmd := range []string{"f10-load-project.sh implement", "f10-load-project.sh --overlays plan judge"} {
		call := eventBlock{Name: "Bash", Input: json.RawMessage(`{"command":"` + cmd + `"}`)}
		if files := proseFiles(call, "=== f10 project ==="); len(files) != 0 {
			t.Errorf("%s named %q, want no file", cmd, files)
		}
	}
}
