package explain_test

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/amberpixels/f10/cli/internal/explain"
)

const sample = "# FT-1: Retry uploads\n\ntask: FT-1\n\n## 1\n\nUploads retried never.\n\n" +
	"## 2\n\nThree retries now:\n\n```md\n## 9\nnot a beat\n```\n\n## 3\n\nThe backoff is fixed.\n"

func TestParseRender(t *testing.T) {
	t.Parallel()

	d := explain.Parse(sample)

	if d.Title != "FT-1: Retry uploads" || d.Header != "task: FT-1" {
		t.Fatalf("title %q header %q", d.Title, d.Header)
	}

	want := []explain.Beat{
		{Text: "Uploads retried never."},
		{Text: "Three retries now:\n\n```md\n## 9\nnot a beat\n```"},
		{Text: "The backoff is fixed."},
	}
	if !reflect.DeepEqual(d.Beats, want) {
		t.Fatalf("beats %+v", d.Beats)
	}

	if got := explain.Parse(d.Render()); !reflect.DeepEqual(got, d) {
		t.Fatalf("round trip %#v", got)
	}

	bare := explain.Parse("## 1\n\nonly\n")
	if bare.Title != "" || bare.Header != "" || len(bare.Beats) != 1 {
		t.Fatalf("bare draft %#v", bare)
	}
}

// A saved explain reads back as it was written, whatever its values hold: a
// newline forges no key, and a mark or a heading in a fence stays text.
func TestSavedRoundTrip(t *testing.T) {
	t.Parallel()

	d := explain.Draft{
		Meta: explain.Meta{
			Subject: "retry", Asked: "is it\ncommit: forged", Task: "FT-1", Paths: []string{"a/b.go", "c, d"},
			Branch: "main", BranchRef: explain.RefNone, Commit: "abc", Uncommitted: true,
			Written: time.Date(2026, 12, 30, 1, 2, 3, 0, time.UTC), Session: "s1", Agent: "p1",
			Mode: explain.ModePaced, Read: 1, Total: 2,
		},
		Title:  "Retry",
		Header: "task: FT-1",
		Beats: []explain.Beat{
			{Text: "one\n\n```md\n> Q: not one\n## 2\n## Settled\n```", QAs: []explain.QA{
				{Question: "why?", Answer: "because\n\nof limits"}, {Question: "really?", Answer: "yes"},
			}},
			{Text: "two"},
		},
		Settled: "- retries stay",
	}

	got := explain.Parse(d.Render())

	d.Meta.Asked = "is it commit: forged"
	if !reflect.DeepEqual(got, d) {
		t.Fatalf("read back\n%+v\nwant\n%+v", got, d)
	}

	if text := d.Text(); strings.Contains(text, "## 1") || strings.Contains(text, "subject:") ||
		!strings.Contains(text, "> Q: why?") {
		t.Errorf("text:\n%s", text)
	}
}

// A fence a beat leaves open takes in no beat after it.
func TestRenderClosesAnOpenFence(t *testing.T) {
	t.Parallel()

	d := explain.Draft{Beats: []explain.Beat{{Text: "```go\nx := 1"}, {Text: "two"}}}
	if got := explain.Parse(d.Render()); len(got.Beats) != 2 || got.Beats[1].Text != "two" {
		t.Fatalf("beats %+v", got.Beats)
	}
}

func dated(subject string) explain.Draft {
	return explain.Draft{
		Meta: explain.Meta{
			Subject: subject,
			Written: time.Date(2026, 12, 30, 1, 2, 3, 0, time.UTC),
			Mode:    explain.ModePlain,
		},
		Beats: []explain.Beat{{Text: "one"}},
	}
}

// Saves of one subject in one second each keep a file of their own.
func TestConcurrentSavesKeepEveryExplain(t *testing.T) {
	t.Parallel()

	dir := filepath.Join(t.TempDir(), "explains")
	paths := make(chan string, 10)

	for range cap(paths) {
		go func() {
			path, err := explain.Save(dir, dated("Grace period"))
			if err != nil {
				t.Error(err)
			}

			paths <- path
		}()
	}

	seen := map[string]bool{}
	for range cap(paths) {
		seen[<-paths] = true
	}

	if len(seen) != 10 || !seen[filepath.Join(dir, "grace-period.20261230-010203.md")] {
		t.Errorf("saved as %v", seen)
	}

	if entries, _ := os.ReadDir(dir); len(entries) != 10 {
		t.Errorf("%d files, want the 10 records alone", len(entries))
	}
}

// A draft holds its record's name, so Wait names this read's record though
// another session saved the same subject in the same second.
func TestADraftReservesItsRecordsName(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()

	draft, err := explain.Reserve(dir, dated("Grace period"))
	if err != nil {
		t.Fatal(err)
	}

	other, err := explain.Save(dir, dated("Grace period"))
	if err != nil {
		t.Fatal(err)
	}

	if err := explain.Read(t.Context(), strings.NewReader("\n"), &bytes.Buffer{}, draft, nil, nil); err != nil {
		t.Fatal(err)
	}

	closed := func(context.Context) (bool, error) { return false, nil }

	record, err := explain.Wait(t.Context(), draft, closed, time.Millisecond)
	if err != nil || record == other || !strings.Contains(read(t, record), "read: 1 of 1") {
		t.Errorf("record %q (other %q), %v", record, other, err)
	}
}

// A task id names the file as it is, and anything unsafe in it becomes a hyphen.
func TestKey(t *testing.T) {
	t.Parallel()

	for want, m := range map[string]explain.Meta{
		"FT-1":     {Task: "FT-1", Subject: "x"},
		"etc-pass": {Task: "../etc/pass"},
		"a-b":      {Subject: "../a/b"},
		"explain":  {Subject: "Ім'я"},
	} {
		if got := m.Key(); got != want {
			t.Errorf("Key(%+v) = %q, want %q", m, got, want)
		}
	}
}

// An abandoned read is still a saved explain. A fresh draft may be open in a
// reader, so it is left alone.
func TestSweepSavesAbandonedDrafts(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	write(t, filepath.Join(dir, "old.draft.md"), sample)
	write(t, filepath.Join(dir, "empty.draft.md"), "# T\n")
	write(t, filepath.Join(dir, "fresh.draft.md"), sample)

	now := time.Now()
	for _, name := range []string{"old.draft.md", "empty.draft.md"} {
		if err := os.Chtimes(filepath.Join(dir, name), now, now.Add(-2*explain.StaleDraft)); err != nil {
			t.Fatal(err)
		}
	}

	if err := explain.Sweep(dir, now); err != nil {
		t.Fatal(err)
	}

	entries, _ := os.ReadDir(dir)

	var names []string
	for _, e := range entries {
		names = append(names, e.Name())
	}

	if strings.Join(names, " ") != "fresh.draft.md old.md" {
		t.Fatalf("left %v", names)
	}

	if d := explain.Parse(read(t, filepath.Join(dir, "old.md"))); len(d.Beats) != 3 ||
		d.Meta.Subject != "FT-1: Retry uploads" || d.Meta.Total != 0 {
		t.Errorf("saved %+v", d)
	}
}

func TestReplayWritesNothing(t *testing.T) {
	t.Parallel()

	d := explain.Parse(sample)
	d.Beats[0].QAs = []explain.QA{{Question: "why?", Answer: "limits"}}

	var out bytes.Buffer
	if err := explain.Replay(t.Context(), strings.NewReader("what?\n\n\n\n"), &out, d, nil); err != nil {
		t.Fatal(err)
	}

	for _, s := range []string{"── 3/3 ─", "limits", explain.ErrSaved.Error()} {
		if !strings.Contains(out.String(), s) {
			t.Errorf("screen lacks %q:\n%s", s, out.String())
		}
	}

	if strings.Contains(out.String(), "record:") || strings.Contains(out.String(), "type a question") {
		t.Errorf("a saved explain offers what it cannot do:\n%s", out.String())
	}
}

type fakeAsker struct {
	reply explain.Reply
	err   error
	got   []explain.Question
}

func (f *fakeAsker) Ask(_ context.Context, q explain.Question) (explain.Reply, error) {
	f.got = append(f.got, q)

	return f.reply, f.err
}

func TestReadQuestionRewritesUnread(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	draft := filepath.Join(dir, "FT-1.draft.md")
	write(t, draft, sample)

	asker := &fakeAsker{reply: explain.Reply{Answer: "Because of rate limits.", Beats: []string{"New second beat."}}}

	var out bytes.Buffer
	if err := explain.Read(t.Context(), strings.NewReader("why?\n\n\n"), &out, draft, asker, nil); err != nil {
		t.Fatal(err)
	}

	if len(asker.got) != 1 || asker.got[0].Text != "why?" || len(asker.got[0].Unread) != 2 {
		t.Fatalf("question %#v", asker.got)
	}

	record := read(t, filepath.Join(dir, "FT-1.md"))
	_, record, _ = explain.ParseMeta(record)
	want := "# FT-1: Retry uploads\n\ntask: FT-1\n\n## 1\n\nUploads retried never.\n\n" +
		"> Q: why?\n\nBecause of rate limits.\n\n## 2\n\nNew second beat.\n"
	if record != want {
		t.Fatalf("record %q", record)
	}

	for _, s := range []string{"── 1/3 ─", "── 2/2 ─", "── Q ─", "why?", "── A ─", "Because of rate limits."} {
		if !strings.Contains(out.String(), s) {
			t.Errorf("screen lacks %q:\n%s", s, out.String())
		}
	}
}

func TestReadQuitEarlyAndFailedAsk(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	draft := filepath.Join(dir, "x.draft.md")
	write(t, draft, sample)

	asker := &fakeAsker{err: errors.New("claude exited 1")}

	var out bytes.Buffer
	if err := explain.Read(t.Context(), strings.NewReader("what?\nq\n"), &out, draft, asker, nil); err != nil {
		t.Fatal(err)
	}

	// the unread beats were paid for, so the record keeps them
	m, got, ok := explain.ParseMeta(read(t, filepath.Join(dir, "x.md")))
	if !ok || m.Read != 1 || m.Total != 3 || m.Subject != "FT-1: Retry uploads" || got != sample {
		t.Fatalf("record %+v %q", m, got)
	}

	for _, s := range []string{"claude exited 1", "2 beats left unread"} {
		if !strings.Contains(out.String(), s) {
			t.Errorf("screen lacks %q:\n%s", s, out.String())
		}
	}
}

func TestReadWithoutSession(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	draft := filepath.Join(dir, "x.draft.md")
	write(t, draft, sample)

	var out bytes.Buffer
	// EOF ends the read like q does
	if err := explain.Read(t.Context(), strings.NewReader("why?\n"), &out, draft, nil, nil); err != nil {
		t.Fatal(err)
	}

	if !strings.Contains(out.String(), explain.ErrNoSession.Error()) || !strings.Contains(out.String(), "── Q ─") ||
		!strings.Contains(out.String(), "why?") {
		t.Fatalf("screen:\n%s", out.String())
	}
}

func TestParseResult(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name, stdout string
		want         explain.Reply
		err          bool
	}{
		{
			"structured", `{"result":"","structured_output":{"answer":" a ","beats":["b"]}}`,
			explain.Reply{Answer: "a", Beats: []string{"b"}},
			false,
		},
		{
			"nothing left", `{"structured_output":{"answer":"a","beats":[]}}`,
			explain.Reply{Answer: "a", Beats: []string{}},
			false,
		},
		{
			"json in result", "{\"result\":\"```json\\n{\\\"answer\\\":\\\"a\\\",\\\"beats\\\":[\\\"b\\\"]}\\n```\"}",
			explain.Reply{Answer: "a", Beats: []string{"b"}},
			false,
		},
		{"prose", `{"result":"just prose"}`, explain.Reply{Answer: "just prose", Keep: true}, false},
		{"error", `{"result":"boom","is_error":true}`, explain.Reply{}, true},
		{"not json", `oops`, explain.Reply{}, true},
	}

	for _, c := range cases {
		got, err := explain.ParseResult(c.stdout)
		if (err != nil) != c.err || !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: got %#v, %v", c.name, got, err)
		}
	}
}

func TestPrompt(t *testing.T) {
	t.Parallel()

	p := explain.Prompt(explain.Question{
		Text: "why?", Title: "T",
		Shown:  []explain.Beat{{Text: "one"}},
		Unread: []string{"two"},
	})

	for _, s := range []string{"## 1\n\none", "## 2\n\ntwo", "The reader's question: why?", "Do not edit any file."} {
		if !strings.Contains(p, s) {
			t.Errorf("prompt lacks %q", s)
		}
	}
}

func write(t *testing.T, path, text string) {
	t.Helper()

	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
}

func read(t *testing.T, path string) string {
	t.Helper()

	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}

	return string(b)
}

// The fork must not get Edit, Write or Bash: --tools removes them, where
// --allowedTools alone would only pre-approve the read-only three.
func TestForkArgsAreReadOnly(t *testing.T) {
	t.Parallel()

	args := explain.ForkArgs("sid")

	var tools string

	for i, a := range args {
		if a == "--tools" && i+1 < len(args) {
			tools = args[i+1]
		}
	}

	if tools != "Read,Grep,Glob" {
		t.Fatalf("--tools %q in %q", tools, args)
	}
}

type blockingAsker struct{ started chan struct{} }

func (b blockingAsker) Ask(ctx context.Context, _ explain.Question) (explain.Reply, error) {
	close(b.started)
	<-ctx.Done()

	return explain.Reply{}, ctx.Err()
}

// An interrupt while a question waits drops the question and keeps the beats.
func TestInterruptCancelsOnlyTheQuestion(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	draft := filepath.Join(dir, "x.draft.md")
	write(t, draft, sample)

	asker := blockingAsker{started: make(chan struct{})}
	interrupts := make(chan os.Signal, 1)

	go func() {
		<-asker.started
		interrupts <- os.Interrupt
	}()

	var out bytes.Buffer
	if err := explain.Read(t.Context(), strings.NewReader("why?\n\n\n\n"), &out, draft, asker, interrupts); err != nil {
		t.Fatal(err)
	}

	if !strings.Contains(out.String(), "question cancelled") {
		t.Fatalf("screen:\n%s", out.String())
	}

	record := read(t, filepath.Join(dir, "x.md"))
	if !strings.Contains(record, "The backoff is fixed.") || strings.Contains(record, "> Q:") {
		t.Fatalf("record %q", record)
	}
}

func TestReadRendersMarkdown(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	draft := filepath.Join(dir, "x.draft.md")
	long := strings.Repeat("word ", 30)
	write(t, draft, "# FT-1: Retry uploads\n\n```yaml\ntask: FT-1\n```\n\n## 1\n\nUse `retry` now. "+long+"\n")

	var out bytes.Buffer
	if err := explain.Read(t.Context(), strings.NewReader(""), &out, draft, nil, nil); err != nil {
		t.Fatal(err)
	}

	screen := out.String()
	if strings.Contains(screen, "```") || strings.Contains(screen, "`retry`") || !strings.Contains(screen, "retry") {
		t.Errorf("markdown left raw:\n%s", screen)
	}

	for line := range strings.SplitSeq(screen, "\n") {
		if strings.HasPrefix(line, "record: ") {
			continue // a path stays whole, so Ctrl+click opens it
		}

		if w := len([]rune(line)); w > 80 {
			t.Errorf("line of %d runes is wider than the 80-column wrap: %q", w, line)
		}
	}
}

func TestWaitEndsWhenTheDraftGoes(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	draft := filepath.Join(dir, "FT-1.draft.md")
	write(t, draft, sample)

	checks := 0
	paneOpen := func(context.Context) (bool, error) {
		checks++
		if checks == 2 {
			// the reader finishing: Finish removes the draft
			if err := os.Remove(draft); err != nil {
				t.Error(err)
			}
		}

		return true, nil
	}

	record, err := explain.Wait(t.Context(), draft, paneOpen, time.Millisecond)
	if err != nil || record != filepath.Join(dir, "FT-1.md") {
		t.Fatalf("record %q, err %v", record, err)
	}
}

func TestWaitReportsAReaderThatDied(t *testing.T) {
	t.Parallel()

	draft := filepath.Join(t.TempDir(), "FT-1.draft.md")
	write(t, draft, sample)

	_, err := explain.Wait(
		t.Context(),
		draft,
		func(context.Context) (bool, error) { return false, nil },
		time.Millisecond,
	)
	if !errors.Is(err, explain.ErrReaderGone) || !strings.Contains(err.Error(), draft) {
		t.Fatalf("err %v", err)
	}
}

func TestWaitRidesOutAFailedPaneCheck(t *testing.T) {
	t.Parallel()

	draft := filepath.Join(t.TempDir(), "FT-1.draft.md")
	write(t, draft, sample)

	checks := 0
	flaky := func(context.Context) (bool, error) {
		checks++
		if checks == explain.PaneMisses {
			// one good answer between failures resets the count
			return true, nil
		}

		if checks == 2*explain.PaneMisses-1 {
			if err := os.Remove(draft); err != nil {
				t.Error(err)
			}
		}

		return false, errors.New("herdr pane get: timeout")
	}

	if _, err := explain.Wait(t.Context(), draft, flaky, time.Millisecond); err != nil {
		t.Fatalf("a read still going ended on failed checks: %v", err)
	}

	write(t, draft, sample)

	down := func(context.Context) (bool, error) { return false, errors.New("socket gone") }
	if _, err := explain.Wait(t.Context(), draft, down, time.Millisecond); err == nil ||
		!strings.Contains(err.Error(), "socket gone") {
		t.Fatalf("err %v, want the pane check's error after %d misses", err, explain.PaneMisses)
	}
}

func TestWaitStopsOnCancel(t *testing.T) {
	t.Parallel()

	draft := filepath.Join(t.TempDir(), "FT-1.draft.md")
	write(t, draft, sample)

	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	_, err := explain.Wait(ctx, draft, func(context.Context) (bool, error) { return true, nil }, time.Hour)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("err %v", err)
	}

	if _, err := os.Stat(draft); err != nil {
		t.Fatal("a cancelled wait touched the draft")
	}
}
