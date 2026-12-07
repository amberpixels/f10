package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// show prints the canned run's turns, skills and tool calls in order, an
// errored call marked, from the run folder beside the report.
func TestShow(t *testing.T) {
	t.Parallel()

	dir := writeShowRun(t, `{"prompts":["/f10:plan EV-1 --driven","/f10:ship EV-1"]}`,
		Report{Scenario: "feature-small", Pass: true, CostUSD: 0.75, DurationMS: 90_000, RunDir: "feature-small"})

	var buf bytes.Buffer
	if err := showMain(&buf, "/", []string{filepath.Join(dir, "feature-small.json")}); err != nil {
		t.Fatal(err)
	}

	out := buf.String()
	order := []string{
		"✓ feature-small  $0.75  1m30s",
		"turn 1",
		"  /f10:plan",
		"0:01  ~$0.05  Skill  f10:plan",
		"Bash  f10-state.sh set plan running; f10 task read EV-1",
		"Read  main.go  ✗",
		`sub Grep  flag\.Bool`,
		"  end  $0.50  1m0s  Plan saved.",
		"turn 2",
		"  /f10:ship",
		"Edit  main.go",
		"  end  $0.25  30s  Shipped.",
	}

	// the prompt names /f10:plan and so does the Skill call: one heading
	if n := strings.Count(out, "/f10:plan\n"); n != 1 {
		t.Errorf("%d /f10:plan headings, want 1:\n%s", n, out)
	}

	at := 0
	for _, want := range order {
		i := strings.Index(out[at:], want)
		if i < 0 {
			t.Fatalf("output misses %q after byte %d:\n%s", want, at, out)
		}

		at += i + len(want)
	}
}

// writeShowRun writes the canned run's folder and its report into a temp dir.
func writeShowRun(t *testing.T, scenario string, rep Report) string {
	t.Helper()

	dir := t.TempDir()
	folder := filepath.Join(dir, "feature-small")

	body := cannedStream(t)
	n := strings.Count(string(body), "\n")

	var times strings.Builder
	for i := range n {
		times.WriteString(strconv.Itoa(i*1000) + "\n")
	}

	for name, content := range map[string]string{
		transcriptFile:         string(body),
		timesFile:              times.String(),
		"inputs/scenario.json": scenario,
	} {
		if err := os.MkdirAll(filepath.Dir(filepath.Join(folder, name)), 0o750); err != nil {
			t.Fatal(err)
		}

		if err := os.WriteFile(filepath.Join(folder, name), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	out, _ := json.Marshal(rep)
	if err := os.WriteFile(filepath.Join(dir, "feature-small.json"), out, 0o600); err != nil {
		t.Fatal(err)
	}

	return dir
}

// A plain arm's timeline takes its turns from that arm's prompts, so each
// turn opens on the skill the arm's prompt named, not the f10 one.
func TestShowNativeArm(t *testing.T) {
	t.Parallel()

	dir := writeShowRun(t,
		`{"prompts":["/f10:plan EV-1 --driven","/f10:ship EV-1"],`+
			`"arms":{"raw":{"prompt":"Fix EV-1."},"native":{"prompts":["/planner EV-1","/builder"]}}}`,
		Report{Scenario: "feature-small", Arm: armNative, Pass: true, RunDir: "feature-small"})

	var buf bytes.Buffer
	if err := showMain(&buf, "/", []string{filepath.Join(dir, "feature-small.json")}); err != nil {
		t.Fatal(err)
	}

	if out := buf.String(); !strings.Contains(out, "  /planner\n") || !strings.Contains(out, "  /builder\n") {
		t.Errorf("a native run shows no heading for its own prompts:\n%s", out)
	}
}

func TestShowWithoutRunDir(t *testing.T) {
	t.Parallel()

	path := filepath.Join(t.TempDir(), "old.json")
	if err := os.WriteFile(path, []byte(`{"scenario":"old"}`), 0o600); err != nil {
		t.Fatal(err)
	}

	err := showMain(&bytes.Buffer{}, "/", []string{path})
	if err == nil || !strings.Contains(err.Error(), "predates run folders") {
		t.Errorf("err %v", err)
	}
}

// A turn resumed after a background agent belongs to the same prompt. Its end
// line sits under that prompt's turn with the cost it added. No second turn
// opens on a prompt that never ran.
func TestShowBackgroundAgentTurn(t *testing.T) {
	t.Parallel()

	body, err := os.ReadFile(filepath.Join("testdata", "stream", "background-agent.jsonl"))
	if err != nil {
		t.Fatal(err)
	}

	var (
		events []event
		at     []int64
	)

	for i, l := range strings.Split(strings.TrimSpace(string(body)), "\n") {
		var e event
		if err := json.Unmarshal([]byte(l), &e); err != nil {
			t.Fatal(err)
		}

		events, at = append(events, e), append(at, int64(i)*1000)
	}

	var buf bytes.Buffer
	writeTimeline(&buf, &styles{}, Report{Scenario: "bg", CostUSD: 0.4, DurationMS: 25_000},
		[]string{"/f10:review EV-1", "/f10:resolve EV-1"}, events, at)

	out := buf.String()
	if strings.Contains(out, "turn 2") || strings.Contains(out, "/f10:resolve") {
		t.Errorf("the resumed turn opened a turn of its own:\n%s", out)
	}

	for _, want := range []string{"  end  $0.40  2s  STARTED", "  end  $0.00  1s  The background agent finished."} {
		if !strings.Contains(out, want) {
			t.Errorf("output misses %q:\n%s", want, out)
		}
	}
}
