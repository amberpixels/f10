package main

import (
	"bytes"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

func cannedStream(t *testing.T) []byte {
	t.Helper()

	body, err := os.ReadFile(filepath.Join("testdata", "stream", "feature-small.jsonl"))
	if err != nil {
		t.Fatal(err)
	}

	return body
}

// The reader keeps every line, an unknown event and a non-JSON one
// included, and takes the turn's result from the result event.
func TestReadStream(t *testing.T) {
	t.Parallel()

	body := cannedStream(t)
	dir := t.TempDir()

	tr, err := openTranscript(dir)
	if err != nil {
		t.Fatal(err)
	}

	var (
		prog  progress
		skill []string
		steps []string
		tools []string
	)

	res, got, err := readStream(strings.NewReader(string(body)), tr, func(e event) {
		prog.apply(e)
		skill, steps, tools = append(skill, prog.Skill), append(steps, prog.Step), append(tools, prog.Tool)
	}, time.Now)
	if err != nil || !got {
		t.Fatalf("read: got %v, err %v", got, err)
	}

	if err := tr.close(); err != nil {
		t.Fatal(err)
	}

	// two prompts in one file, their results apart: the last result is the
	// one returned, and the live cost adds the two prompts
	if res.SessionID != "s1" || res.CostUSD != 0.25 || res.Result != "Shipped." {
		t.Errorf("result %+v", res)
	}

	if !slices.Contains(skill, "/f10:plan") || skill[len(skill)-1] != "/f10:ship" {
		t.Errorf("skills %q", skill)
	}

	if !slices.Contains(steps, "plan") {
		t.Errorf("steps %q, want the badge's phase", steps)
	}

	if !slices.Contains(tools, "Read  main.go") || !slices.Contains(tools, `Grep  flag\.Bool`) {
		t.Errorf("tools %q", tools)
	}

	if prog.Tools != 6 {
		t.Errorf("%d tool calls, want 6", prog.Tools)
	}

	if cost, est := prog.CostUSD(); cost != 0.75 || est {
		t.Errorf("cost %v estimated %v, want the two results' exact sum", cost, est)
	}

	kept, _ := os.ReadFile(filepath.Join(dir, transcriptFile))
	if !bytes.Equal(kept, body) {
		t.Error("the transcript is not the stream line for line")
	}

	times, _ := os.ReadFile(filepath.Join(dir, timesFile))
	if n, want := strings.Count(string(times), "\n"), strings.Count(string(body), "\n"); n != want {
		t.Errorf("%d times for %d lines", n, want)
	}
}

func TestReadStreamWithoutResult(t *testing.T) {
	t.Parallel()

	_, got, err := readStream(strings.NewReader(`{"type":"system"}`+"\n"), nil, nil, time.Now)
	if got || err != nil {
		t.Errorf("got %v err %v, want no result and no read error", got, err)
	}
}

// The running estimate counts each message once, though claude prints a
// message once per content block, and a result replaces it with the exact
// figure.
func TestProgressEstimate(t *testing.T) {
	t.Parallel()

	u := &eventUsage{Input: 1_000_000}
	msg := event{Type: "assistant", Message: &eventMessage{ID: "m", Model: "claude-opus-5-5", Usage: u}}

	var p progress

	p.apply(msg)
	p.apply(msg)

	if cost, est := p.CostUSD(); cost != 4 || !est {
		t.Errorf("estimate %v %v, want $4 for a million opus input tokens, once", cost, est)
	}

	p.apply(event{Type: "result", CostUSD: 3.5})

	if cost, est := p.CostUSD(); cost != 3.5 || est {
		t.Errorf("after the result %v %v, want the exact figure", cost, est)
	}
}

func TestStepOf(t *testing.T) {
	t.Parallel()

	for cmd, want := range map[string]string{
		"f10-state.sh set ship running implement; f10 project load implement": "implement",
		"f10-state.sh set plan running":                                       "plan",
		"f10-state.sh set ship running 'pr[pr-polish]'":                       "pr[pr-polish]",
		"f10 state set ship running judge; f10 project load judge":            "judge",
		"f10 state set plan running":                                          "plan",
		"f10 project load fetch investigate plan":                             "fetch investigate plan",
		"go test ./...": "",
	} {
		if got := stepOf(cmd); got != want {
			t.Errorf("stepOf(%q) = %q, want %q", cmd, got, want)
		}
	}
}

// A turn that ends on a spent budget prints a subtype and no result text,
// and its error must still say something, or the run reads as a pass.
func TestErroredTurnHasErrorText(t *testing.T) {
	t.Parallel()

	body, err := os.ReadFile(filepath.Join("testdata", "stream", "error-budget.jsonl"))
	if err != nil {
		t.Fatal(err)
	}

	res, got, err := readStream(bytes.NewReader(body), nil, nil, time.Now)
	if err != nil || !got || !res.IsError {
		t.Fatalf("read: got %v, err %v, result %+v", got, err, res)
	}

	if msg := res.errorText(); msg != "error_max_budget_usd" {
		t.Errorf("error %q, want the subtype", msg)
	}

	for _, tc := range []struct {
		res  turnResult
		want string
	}{
		{turnResult{Result: "first\nAPI Error: 529"}, "API Error: 529"},
		{turnResult{Subtype: "error_during_execution", Errors: []string{"tool failed"}}, "tool failed"},
		{turnResult{}, "claude reported an error"},
	} {
		if got := tc.res.errorText(); got != tc.want {
			t.Errorf("%+v: %q, want %q", tc.res, got, tc.want)
		}
	}
}

// A turn that ends while a background agent runs gets a second result in the
// same process once the agent finishes. claude prints both together at the
// end. Each has its own turn's duration and the process's total cost.
func TestReadStreamBackgroundAgent(t *testing.T) {
	t.Parallel()

	body, err := os.ReadFile(filepath.Join("testdata", "stream", "background-agent.jsonl"))
	if err != nil {
		t.Fatal(err)
	}

	// a clock that moves 10s a reading: the first line at 0, the results at 10s and 20s
	var ticks int64

	clock := func() time.Time {
		ticks++

		return time.Unix(ticks*10, 0)
	}

	var prog progress

	res, got, err := readStream(bytes.NewReader(body), nil, prog.apply, clock)
	if err != nil || !got {
		t.Fatalf("read: got %v, err %v", got, err)
	}

	if res.Result != "The background agent finished." || res.SessionID != "s3" {
		t.Errorf("result %+v, want the last turn's reply", res)
	}

	if res.CostUSD != 0.4 || res.NumTurns != 3 {
		t.Errorf("cost %v turns %d, want the process's 0.4 once and 3 turns", res.CostUSD, res.NumTurns)
	}

	if res.DurationMS != 20000 {
		t.Errorf("duration %dms, want the clock's 20s from the first line to the last result", res.DurationMS)
	}

	if cost, est := prog.CostUSD(); cost != 0.4 || est {
		t.Errorf("live cost %v estimated %v, want the process's total once", cost, est)
	}
}
