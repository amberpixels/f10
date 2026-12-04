package lab

import (
	"context"
	"encoding/json"
	"maps"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
)

const cwd = "/tmp/run/repo"

// transcript builds a transcript and its times from events, one per line,
// each a millisecond count apart.
type transcript struct {
	lines []string
}

func (tr *transcript) add(v any) {
	b, err := json.Marshal(v)
	if err != nil {
		panic(err)
	}

	tr.lines = append(tr.lines, string(b))
}

func (tr *transcript) use(id, tool string, input map[string]any) {
	tr.add(map[string]any{"type": "assistant", "message": map[string]any{"content": []any{
		map[string]any{"type": "tool_use", "id": id, "name": tool, "input": input},
	}}})
}

func (tr *transcript) result(id string, isError bool, useResult map[string]any) {
	ev := map[string]any{"type": "user", "message": map[string]any{"content": []any{
		map[string]any{"type": "tool_result", "tool_use_id": id, "content": "ok " + id, "is_error": isError},
	}}}
	if useResult != nil {
		ev["tool_use_result"] = useResult
	}

	tr.add(ev)
}

func (tr *transcript) files() map[string]string {
	times := make([]string, len(tr.lines))
	for i := range times {
		times[i] = strconv.Itoa(i * 100)
	}

	return map[string]string{
		TranscriptFile: strings.Join(tr.lines, "\n") + "\n",
		TimesFile:      strings.Join(times, "\n") + "\n",
	}
}

func abs(p string) string { return cwd + "/" + p }

// stepsRun is a run whose agent wrote, edited and shelled its way to the
// after tree, so each attribution rule has a file of its own.
func stepsRun(t *testing.T) Timeline {
	t.Helper()

	var tr transcript

	tr.add(map[string]any{"type": "system", "subtype": "init", "cwd": cwd})
	tr.add(map[string]any{"type": "assistant", "message": map[string]any{"content": []any{
		map[string]any{"type": "text", "text": "Writing the greeter."},
	}}})
	// 2: Write creates greet.go
	tr.use(
		"w1",
		"Write",
		map[string]any{
			"file_path": abs("greet.go"),
			"content":   "package main\n\nfunc hi() string {\n\treturn \"hi\"\n}\n",
		},
	)
	tr.result("w1", false, map[string]any{"type": "create"})
	// 3: Edit rewrites the line Write wrote
	tr.use(
		"e1",
		"Edit",
		map[string]any{
			"file_path":  abs("greet.go"),
			"old_string": "\treturn \"hi\"",
			"new_string": "\treturn \"hello\"",
		},
	)
	tr.result("e1", false, nil)
	// 4: Edit appends a function
	tr.use(
		"e2",
		"Edit",
		map[string]any{
			"file_path":  abs("greet.go"),
			"old_string": "}\n",
			"new_string": "}\n\nfunc bye() string { return \"bye\" }\n",
		},
	)
	tr.result("e2", false, nil)
	// 5: MultiEdit on a before file, both pairs apply
	tr.use("m1", "MultiEdit", map[string]any{"file_path": abs("lib/util.go"), "edits": []any{
		map[string]any{"old_string": "one", "new_string": "ONE"},
		map[string]any{"old_string": "three", "new_string": "THREE"},
	}})
	tr.result("m1", false, nil)
	// 6: MultiEdit whose second pair misses: nothing applies
	tr.use("m2", "MultiEdit", map[string]any{"file_path": abs("lib/util.go"), "edits": []any{
		map[string]any{"old_string": "two", "new_string": "TWO"},
		map[string]any{"old_string": "missing", "new_string": "x"},
	}})
	tr.result("m2", true, nil)
	// 7: Edit with an empty old string fills a new file
	tr.use("e3", "Edit", map[string]any{"file_path": abs("notes.md"), "old_string": "", "new_string": "# Notes\n"})
	tr.result("e3", false, nil)
	// 8: a heredoc write, as raw-arm eval runs write main.go. The build
	// after it fails, which leaves the write standing.
	tr.use(
		"b1",
		"Bash",
		map[string]any{
			"command": "git checkout -b x && cat > main.go <<'EOF'\npackage main\n\nfunc main() {}\nEOF\ngo build ./...",
		},
	)
	tr.result("b1", true, nil)
	// 9: sed changes cfg.txt, which the replay cannot follow
	tr.use("b2", "Bash", map[string]any{"command": "sed -i '' s/a/b/ cfg.txt"})
	tr.result("b2", false, nil)
	// 10: Edit on drifted.go whose old string the replay lacks. The result's
	// originalFile resyncs it.
	tr.use("e4", "Edit", map[string]any{"file_path": abs("drifted.go"), "old_string": "y := 2", "new_string": "y := 3"})
	tr.result("e4", false, map[string]any{"originalFile": "x := 1\ny := 2\n"})
	// 11: a file outside the repo
	tr.use("w2", "Write", map[string]any{"file_path": "/Users/me/.claude/plans/p.md", "content": "plan"})
	tr.result("w2", false, nil)
	// 12: a subagent's read
	tr.add(
		map[string]any{"type": "assistant", "parent_tool_use_id": "task1", "message": map[string]any{"content": []any{
			map[string]any{
				"type":  "tool_use",
				"id":    "r1",
				"name":  "Read",
				"input": map[string]any{"file_path": abs("greet.go")},
			},
		}}},
	)
	tr.result("r1", false, nil)
	// 13: a Write later overwritten by a heredoc in full
	tr.use("w3", "Write", map[string]any{"file_path": abs("gone.txt"), "content": "first\n"})
	tr.result("w3", false, nil)
	tr.use("b3", "Bash", map[string]any{"command": "cat <<EOF > gone.txt\nsecond\nEOF"})
	tr.result("b3", false, nil)
	tr.add(map[string]any{"type": "result", "total_cost_usd": 0.5, "duration_ms": 9000, "result": "done"})

	dir := filepath.Join(t.TempDir(), "run")
	files := map[string]string{
		"before/lib/util.go": "one\ntwo\nthree\n",
		"before/cfg.txt":     "a\n",
		"before/drifted.go":  "x := 0\ny := 2\n",
		"after/greet.go":     "package main\n\nfunc hi() string {\n\treturn \"hello\"\n}\n\nfunc bye() string { return \"bye\" }\n",
		"after/lib/util.go":  "ONE\ntwo\nTHREE\n",
		"after/notes.md":     "# Notes\n",
		"after/main.go":      "package main\n\nfunc main() {}\n",
		"after/cfg.txt":      "b\n",
		"after/drifted.go":   "x := 1\ny := 3\n",
		"after/gone.txt":     "second\n",
		"inputs/task.md":     "# T\n",
		DiffFile:             "",
	}
	maps.Copy(files, tr.files())

	writeFiles(t, dir, files)

	tl, err := Steps(context.Background(), openRun(t, dir))
	if err != nil {
		t.Fatal(err)
	}

	return tl
}

func TestStepsTimeline(t *testing.T) {
	t.Parallel()

	tl := stepsRun(t)

	kinds := make([]string, len(tl.Steps))
	for i, s := range tl.Steps {
		kinds[i] = s.Kind + ":" + s.Tool
	}

	want := []string{
		"text:", "call:Write", "call:Edit", "call:Edit", "call:MultiEdit", "call:MultiEdit", "call:Edit",
		"call:Bash", "call:Bash", "call:Edit", "call:Write", "call:Read", "call:Write", "call:Bash", "turn:",
	}
	if !slices.Equal(kinds, want) {
		t.Fatalf("steps = %v\nwant    %v", kinds, want)
	}

	w := tl.Steps[1]
	if w.Path != "greet.go" || w.Subject != "greet.go" || w.AtMS != 200 || w.DurMS != 100 || w.Output != "ok w1" {
		t.Errorf("write step = %+v", w)
	}

	if s := tl.Steps[7]; s.Subject != "git checkout -b x && cat > main.go <<'EOF'" {
		t.Errorf("bash subject = %q", s.Subject)
	}

	if s := tl.Steps[10]; !s.Outside || s.Path != "" {
		t.Errorf("outside write = %+v", s)
	}

	if s := tl.Steps[11]; !s.Sub {
		t.Errorf("subagent read not marked: %+v", s)
	}

	if s := tl.Steps[5]; !s.Error || len(s.Lines) != 0 || s.Overwritten {
		t.Errorf("failed multiedit = %+v", s)
	}

	if s := tl.Steps[14]; s.CostUSD != 0.5 || s.DurMS != 9000 || s.Text != "done" {
		t.Errorf("turn = %+v", s)
	}
}

func TestStepsAttribution(t *testing.T) {
	t.Parallel()

	tl := stepsRun(t)

	span := func(start, end int, steps ...int) Span {
		return Span{LineRange: LineRange{start, end}, Steps: steps}
	}

	for _, c := range []struct {
		path  string
		spans []Span
		note  string
	}{
		// the rewritten return names the Write and then the Edit
		{"greet.go", []Span{span(1, 3, 1), span(4, 4, 1, 2), span(5, 5, 1), span(6, 7, 3)}, ""},
		{"lib/util.go", []Span{span(1, 1, 4), span(3, 3, 4)}, ""},
		{"notes.md", []Span{span(1, 1, 6)}, ""},
		{"main.go", []Span{span(1, 3, 7)}, ""},
		{"cfg.txt", []Span{}, outsideNote},
		// x := 1 came from a command the transcript does not show
		{"drifted.go", []Span{span(2, 2, 9)}, outsideNote},
		{"gone.txt", []Span{span(1, 1, 12, 13)}, ""},
	} {
		got, ok := tl.Files[c.path]
		if !ok {
			t.Errorf("%s: no entry", c.path)

			continue
		}

		if !slices.EqualFunc(got.Spans, c.spans, func(a, b Span) bool {
			return a.LineRange == b.LineRange && slices.Equal(a.Steps, b.Steps)
		}) || got.Note != c.note {
			t.Errorf("%s = %+v, want %+v %q", c.path, got, c.spans, c.note)
		}
	}

	fr := func(p string, start, end int) FileRange { return FileRange{Path: p, LineRange: LineRange{start, end}} }

	if lines := tl.Steps[2].Lines; !slices.Equal(lines, []FileRange{fr("greet.go", 4, 4)}) {
		t.Errorf("edit lines = %v", lines)
	}

	if lines := tl.Steps[1].Lines; !slices.Equal(lines, []FileRange{fr("greet.go", 1, 5)}) {
		t.Errorf("write lines = %v", lines)
	}

	if lines := tl.Steps[7].Lines; !slices.Equal(lines, []FileRange{fr("main.go", 1, 3)}) {
		t.Errorf("heredoc lines = %v", lines)
	}
}

func TestHeredocs(t *testing.T) {
	t.Parallel()

	for _, c := range []struct {
		command string
		want    []heredoc
	}{
		{"cat > a.go <<'EOF'\nx\nEOF", []heredoc{{path: "a.go", body: "x\n"}}},
		{"cat >> log.txt << \"END\"\none\ntwo\nEND\n", []heredoc{{path: "log.txt", body: "one\ntwo\n", append: true}}},
		{"cat <<EOF > ./dir/b.md\nb\nEOF", []heredoc{{path: "dir/b.md", body: "b\n"}}},
		{"cat > " + abs("c.go") + " <<'EOF'\nc\nEOF", []heredoc{{path: "c.go", body: "c\n"}}},
		{"cat > /etc/x <<'EOF'\nc\nEOF", nil},
		{"cd sub && cat > d.go <<'EOF'\nd\nEOF", nil},
		{"git commit -F - <<'EOF'\nmsg\nEOF", nil},
		{"cat > open.go <<'EOF'\nno end", nil},
	} {
		if got := heredocs(c.command, cwd); !slices.Equal(got, c.want) {
			t.Errorf("heredocs(%q) = %+v, want %+v", c.command, got, c.want)
		}
	}
}
