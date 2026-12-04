package lab

import (
	"encoding/json"
	"path/filepath"
	"testing"
)

func TestSessionDir(t *testing.T) {
	t.Parallel()

	got := SessionDir("/home/dev/.claude", "/work/app.FT-1+FT-2-fix_it")
	if want := "/home/dev/.claude/projects/-work-app-FT-1-FT-2-fix-it"; got != want {
		t.Errorf("SessionDir = %q, want %q", got, want)
	}
}

// Sessions run in start order, with subagent logs and other files left out.
// Only user and assistant entries are kept, timed from the first one.
func TestReadSessions(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	writeFiles(t, dir, map[string]string{
		"b.jsonl": `{"type":"summary","summary":"x"}` + "\n" +
			`{"type":"user","timestamp":"2026-12-01T10:00:00Z","message":{"role":"user","content":"go"}}` + "\n" +
			"broken\n" +
			`{"type":"assistant","timestamp":"2026-12-01T10:00:02.5Z","message":{"role":"assistant","content":[]}}` + "\n",
		"a.jsonl":             `{"type":"user","timestamp":"2026-12-01T11:00:00Z","message":{"role":"user","content":"again"}}` + "\n",
		"b/subagents/s.jsonl": `{"type":"user","timestamp":"2026-12-01T10:00:01Z"}` + "\n",
		"notes.txt":           "n",
	})

	paths := Sessions(dir)
	if len(paths) != 2 || filepath.Base(paths[0]) != "b.jsonl" || filepath.Base(paths[1]) != "a.jsonl" {
		t.Fatalf("Sessions = %v, want b.jsonl then a.jsonl", paths)
	}

	events, err := ReadSessions(paths, "")
	if err != nil {
		t.Fatal(err)
	}

	want := []struct {
		at  int64
		typ string
	}{{0, "user"}, {2500, "assistant"}, {3600000, "user"}}

	if len(events) != len(want) {
		t.Fatalf("events = %d, want %d", len(events), len(want))
	}

	for i, w := range want {
		var e struct {
			Type    string          `json:"type"`
			Message json.RawMessage `json:"message"`
		}

		if err := json.Unmarshal(events[i].Event, &e); err != nil {
			t.Fatal(err)
		}

		if events[i].AtMS != w.at || e.Type != w.typ || len(e.Message) == 0 {
			t.Errorf("event %d = %d %s %s, want %d %s with its message",
				i, events[i].AtMS, e.Type, e.Message, w.at, w.typ)
		}
	}

	if got := Sessions(filepath.Join(dir, "missing")); len(got) != 0 {
		t.Errorf("Sessions(missing) = %v", got)
	}
}

// A branch keeps only the entries made on it, as the main checkout's folder
// holds every branch ever worked there.
func TestReadSessionsOfABranch(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	writeFiles(t, dir, map[string]string{
		"s.jsonl": `{"type":"user","gitBranch":"main","timestamp":"2026-12-01T09:00:00Z"}` + "\n" +
			`{"type":"user","gitBranch":"FT-1/x","timestamp":"2026-12-01T10:00:00Z"}` + "\n" +
			`{"type":"assistant","gitBranch":"FT-1/x","timestamp":"2026-12-01T10:00:01Z"}` + "\n",
	})

	events, err := ReadSessions(Sessions(dir), "FT-1/x")
	if err != nil || len(events) != 2 || events[0].AtMS != 0 || events[1].AtMS != 1000 {
		t.Errorf("events = %v, %v; want the branch's two, timed from its first", events, err)
	}
}
