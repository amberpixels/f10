package asks

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestParse(t *testing.T) {
	t.Parallel()

	cases := []struct {
		text string
		want []Question
	}{
		{
			text: "1. Reuse the saved plan? [reuse | re-plan] 2. Base GH-7 has no code yet: [wait | proceed on its plan]",
			want: []Question{
				{N: 1, Text: "Reuse the saved plan?", Options: []string{"reuse", "re-plan"}},
				{N: 2, Text: "Base GH-7 has no code yet:", Options: []string{"wait", "proceed on its plan"}},
			},
		},
		{
			text: "1. Which port should it listen on? 2. Merge now? [yes | no]",
			want: []Question{
				{N: 1, Text: "Which port should it listen on?"},
				{N: 2, Text: "Merge now?", Options: []string{"yes", "no"}},
			},
		},
		{
			// a number inside a question is not the next question
			text: "1. Keep v1. 2 clients use it? [keep | drop]",
			want: []Question{{N: 1, Text: "Keep v1. 2 clients use it?", Options: []string{"keep", "drop"}}},
		},
		{
			text: "Should the drive merge #204 now?",
			want: []Question{{N: 1, Text: "Should the drive merge #204 now?"}},
		},
	}

	for _, c := range cases {
		got := Parse(c.text)
		if !slices.EqualFunc(got, c.want, func(a, b Question) bool {
			return a.N == b.N && a.Text == b.Text && slices.Equal(a.Options, b.Options)
		}) {
			t.Errorf("Parse(%q) = %+v, want %+v", c.text, got, c.want)
		}
	}
}

func TestResolveAndFormat(t *testing.T) {
	t.Parallel()

	q := Question{N: 1, Text: "Reuse?", Options: []string{"reuse", "re-plan"}}

	for _, v := range []string{"b", "2", "Re-Plan"} {
		if got, err := Resolve(q, v); err != nil || got != "re-plan" {
			t.Errorf("Resolve(%q) = %q, %v; want re-plan", v, got, err)
		}
	}

	if _, err := Resolve(q, "maybe"); err == nil {
		t.Error("free text answered a question with options")
	}

	free := Question{N: 2, Text: "Which port?"}
	if got, _ := Resolve(free, "8080"); got != "8080" {
		t.Errorf("free text = %q", got)
	}

	if got := Format([]Question{q, free}, map[int]string{2: "8080"}); got != "1. reuse 2. 8080" {
		t.Errorf("Format = %q", got)
	}
}

func sample(root string) Ask {
	return Ask{Task: "FT-1", Root: root, Worktree: "/w", Skill: "review", Text: "1. Merge? [yes | no]"}
}

func TestRaiseOnce(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	t0 := time.Date(2026, 10, 28, 10, 0, 0, 0, time.UTC)

	a, fresh, err := Raise(dir, sample("/r"), t0)
	if err != nil || !fresh || !a.AskedAt.Equal(t0) {
		t.Fatalf("first raise = %v, %v, %v", a.AskedAt, fresh, err)
	}

	// the drive re-raising the same ask names itself and tells nobody
	again := sample("/r")
	again.Drive = 3

	a, fresh, err = Raise(dir, again, t0.Add(time.Minute))
	if err != nil || fresh || !a.AskedAt.Equal(t0) || a.Drive != 3 {
		t.Fatalf("second raise = %+v, fresh %v, %v", a, fresh, err)
	}

	changed := sample("/r")
	changed.Text = "1. Merge now? [yes | wait]"

	if _, fresh, _ := Raise(dir, changed, t0.Add(2*time.Minute)); !fresh {
		t.Error("a new question was not a new ask")
	}
}

func TestClaimFirstWins(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	now := time.Now()

	a, _, err := Raise(dir, sample("/r"), now)
	if err != nil {
		t.Fatal(err)
	}

	var (
		wg   sync.WaitGroup
		mu   sync.Mutex
		won  int
		lost []error
	)

	for _, by := range []string{ByPane, ByAsks, BySkill, ByDrive} {
		wg.Go(func() {
			// undelivered, so whoever wins leaves the ask untaken for the re-raise check
			_, err := Claim(dir, a.Key(), by, "1. yes", false, now)

			mu.Lock()
			defer mu.Unlock()

			if err == nil {
				won++
			} else {
				lost = append(lost, err)
			}
		})
	}

	wg.Wait()

	if won != 1 || len(lost) != 3 {
		t.Fatalf("won %d, lost %v", won, lost)
	}

	for _, err := range lost {
		var c ClosedError
		if !errors.As(err, &c) || c.By == "" {
			t.Errorf("loser told %v, want who won", err)
		}
	}

	if open, _ := Open(dir); len(open) != 0 {
		t.Errorf("open after claim: %+v", open)
	}

	got, isOpen, err := Get(dir, a.Key())
	if err != nil || isOpen || got.Answer != "1. yes" {
		t.Errorf("Get = %+v, open %v, %v", got, isOpen, err)
	}

	// re-raising an answered, untaken ask does not reopen it
	if _, fresh, _ := Raise(dir, sample("/r"), now); fresh {
		t.Error("an answered ask was raised again")
	}

	if open, _ := Open(dir); len(open) != 0 {
		t.Errorf("answered ask reopened: %+v", open)
	}
}

func TestUntakenAndPrune(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	old := time.Now().Add(-8 * 24 * time.Hour)

	for i, root := range []string{"/a", "/b"} {
		a := sample(root)
		if _, _, err := Raise(dir, a, old); err != nil {
			t.Fatal(err)
		}

		at := old
		if i == 1 {
			at = time.Now()
		}

		if _, err := Claim(dir, a.Key(), ByAsks, "1. yes", false, at); err != nil {
			t.Fatal(err)
		}
	}

	if got, _ := Untaken(dir, "/a"); len(got) != 1 || got[0].Root != "/a" {
		t.Errorf("Untaken(/a) = %+v", got)
	}

	gone := sample("/c")
	gone.Worktree = filepath.Join(dir, "removed")

	here := sample("/e")
	here.Worktree = dir

	for _, a := range []Ask{gone, here} {
		if _, _, err := Raise(dir, a, time.Now()); err != nil {
			t.Fatal(err)
		}
	}

	Prune(dir, time.Now())

	left, _ := os.ReadDir(filepath.Join(dir, answeredDir))
	if len(left) != 1 {
		t.Errorf("after prune %d answered, want 1", len(left))
	}

	// an ask whose worktree is gone has nobody left to answer it
	if open, _ := Open(dir); len(open) != 1 || open[0].Root != "/e" {
		t.Errorf("open after prune = %+v", open)
	}
}

// A drive-less ask answered where the agent heard it is done: the same
// question asked again is a new ask, told again. One a drive will take
// stays the same ask until the drive takes it.
func TestRaiseAfterAnswer(t *testing.T) {
	t.Parallel()

	dir, now := t.TempDir(), time.Now()

	a, _, _ := Raise(dir, sample("/r"), now)
	if _, err := Claim(dir, a.Key(), ByPane, "1. yes", true, now); err != nil {
		t.Fatal(err)
	}

	if _, fresh, _ := Raise(dir, sample("/r"), now.Add(time.Minute)); !fresh {
		t.Error("a re-ask after a heard answer was swallowed")
	}

	if open, _ := Open(dir); len(open) != 1 {
		t.Fatalf("open = %+v", open)
	}

	driven := sample("/d")
	driven.Drive = 2

	b, _, _ := Raise(dir, driven, now)
	if _, err := Claim(dir, b.Key(), ByPane, "1. yes", true, now); err != nil {
		t.Fatal(err)
	}

	if _, fresh, _ := Raise(dir, driven, now.Add(time.Minute)); fresh {
		t.Error("a drive's answered ask was raised again before the drive took it")
	}
}

// A raise of a question the run asked before a pane answer is an echo of it.
// A drive's echo takes the answer up for its resume. Only a question the run
// asked after the answer is new (FT-685).
func TestRaiseEchoOfAnsweredAsk(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	asked := time.Date(2026, 12, 4, 16, 13, 16, 0, time.UTC)

	first := sample("/r")
	first.AskedAt = asked

	a, _, _ := Raise(dir, first, asked)
	if _, err := Claim(dir, a.Key(), ByPane, "1. yes", true, asked.Add(3*time.Minute)); err != nil {
		t.Fatal(err)
	}

	echo := sample("/r")
	echo.AskedAt, echo.Drive = asked, 97

	got, fresh, err := Raise(dir, echo, asked.Add(3*time.Minute+time.Second))
	if err != nil || fresh {
		t.Fatalf("an echo of the answered ask opened a new one: %+v, %v", got, err)
	}

	if open, _ := Open(dir); len(open) != 0 {
		t.Errorf("open = %+v", open)
	}

	if untaken, _ := Untaken(dir, "/r"); len(untaken) != 1 || untaken[0].Drive != 97 || untaken[0].Answer != "1. yes" {
		t.Errorf("the drive cannot take the answer up: %+v", untaken)
	}

	// once the drive acted on the answer, a run still on the same ask asks
	// the user again, and the answer the drive took stays taken
	if err := Update(dir, a.Key(), func(x *Ask) { x.TakenAt = asked.Add(4 * time.Minute) }); err != nil {
		t.Fatal(err)
	}

	if _, fresh, _ := Raise(dir, echo, asked.Add(4*time.Minute+time.Second)); !fresh {
		t.Error("a run still asking after the drive acted on the answer was swallowed")
	}

	if untaken, _ := Untaken(dir, "/r"); len(untaken) != 0 {
		t.Errorf("a repeat echo un-took the answer a drive acted on: %+v", untaken)
	}

	if _, err := Claim(dir, a.Key(), ByPane, "1. no", true, asked.Add(5*time.Minute)); err != nil {
		t.Fatal(err)
	}

	again := sample("/r")
	again.AskedAt = asked.Add(6 * time.Minute)

	if _, fresh, _ := Raise(dir, again, asked.Add(6*time.Minute)); !fresh {
		t.Error("the run asking again after the answer was swallowed")
	}
}

// A drive can take the answer before the agent sets its phase running. The
// run's own Stop then still holds the ask, and it is the same ask (FT-825).
// A later ask of the same text is new.
func TestRaiseAfterADriveTookTheAnswer(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	asked := time.Date(2026, 12, 16, 13, 26, 40, 0, time.UTC)

	first := sample("/r")
	first.AskedAt, first.Drive = asked, 4

	a, _, _ := Raise(dir, first, asked)
	if _, err := Claim(dir, a.Key(), ByAsks, "1. yes", false, asked.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}

	if err := Update(dir, a.Key(), func(x *Ask) { x.TakenAt = asked.Add(2 * time.Minute) }); err != nil {
		t.Fatal(err)
	}

	stop := sample("/r")
	stop.AskedAt = asked

	if got, fresh, err := Raise(dir, stop, asked.Add(3*time.Minute)); err != nil || fresh {
		t.Fatalf("the hook re-raised an ask a drive took: %+v, %v", got, err)
	}

	if open, _ := Open(dir); len(open) != 0 {
		t.Errorf("open = %+v", open)
	}

	if untaken, _ := Untaken(dir, "/r"); len(untaken) != 0 {
		t.Errorf("the hook's raise un-took the drive's answer: %+v", untaken)
	}

	again := sample("/r")
	again.AskedAt = asked.Add(5 * time.Minute)

	if _, fresh, _ := Raise(dir, again, asked.Add(5*time.Minute)); !fresh {
		t.Error("the run asking again after the drive's answer was swallowed")
	}
}

// A cancelled batch's ask never reached the agent: the next batch raising
// the same stopped run's ask opens it again (FT-685).
func TestRaiseAfterCancelledAsk(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	asked := time.Date(2026, 12, 4, 16, 13, 16, 0, time.UTC)

	first := sample("/r")
	first.AskedAt, first.Drive = asked, 2

	a, _, _ := Raise(dir, first, asked)
	if _, err := Claim(dir, a.Key(), ByCancelled, "", false, asked.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}

	if err := Update(dir, a.Key(), func(x *Ask) { x.TakenAt = asked.Add(time.Minute) }); err != nil {
		t.Fatal(err)
	}

	next := sample("/r")
	next.AskedAt, next.Drive = asked, 3

	if _, fresh, _ := Raise(dir, next, asked.Add(2*time.Minute)); !fresh {
		t.Error("the next batch's raise of a cancelled ask was swallowed")
	}
}

// A raise merging into an open ask while claims race never reopens an
// answered one.
func TestRaiseMergeNeverReopens(t *testing.T) {
	t.Parallel()

	for range 20 {
		dir, now := t.TempDir(), time.Now()

		a, _, _ := Raise(dir, sample("/r"), now)
		withDrive := sample("/r")
		withDrive.Drive = 5

		var wg sync.WaitGroup

		wg.Go(func() { _, _, _ = Raise(dir, withDrive, now) })
		wg.Go(func() { _, _ = Claim(dir, a.Key(), ByAsks, "1. no", false, now) })
		wg.Wait()

		_, isOpen, err := Get(dir, a.Key())
		if err != nil || isOpen {
			t.Fatalf("after a claim the ask reads open %v, %v", isOpen, err)
		}
	}
}

func TestOpenInScopesByProject(t *testing.T) {
	t.Parallel()

	dir, now := t.TempDir(), time.Now()

	mustRaise := func(a Ask) Ask {
		t.Helper()

		got, _, err := Raise(dir, a, now)
		if err != nil {
			t.Fatal(err)
		}

		return got
	}

	mustRaise(sample("/a"))
	b := mustRaise(sample("/b"))

	if got, _ := OpenIn(dir, "/a"); len(got) != 1 || got[0].Root != "/a" {
		t.Errorf("OpenIn /a = %+v, want project a's ask alone", got)
	}

	if got, _ := OpenIn(dir, ""); len(got) != 2 {
		t.Errorf("OpenIn with no project = %d asks, want 2", len(got))
	}

	if _, err := Claim(dir, b.Key(), ByAsks, "1. yes", false, now); err != nil {
		t.Fatal(err)
	}

	if got, _ := AnsweredIn(dir, "/a", time.Time{}); len(got) != 0 {
		t.Errorf("AnsweredIn /a = %+v, want none", got)
	}

	if got, _ := AnsweredIn(dir, "/b", time.Time{}); len(got) != 1 {
		t.Errorf("AnsweredIn /b = %d asks, want 1", len(got))
	}

	if !strings.HasPrefix(b.Key(), ProjectHash("/b")+"-") {
		t.Errorf("key %s does not start with its project's hash", b.Key())
	}
}

func TestRaiseKeepsPane(t *testing.T) {
	t.Parallel()

	dir, now := t.TempDir(), time.Now()

	agent := sample("/r")
	agent.Pane = "w1-2"

	if _, _, err := Raise(dir, agent, now); err != nil {
		t.Fatal(err)
	}

	// the drive's raise of the same ask has no pane and must not drop it
	drive := sample("/r")
	drive.Drive = 4

	got, _, err := Raise(dir, drive, now)
	if err != nil || got.Pane != "w1-2" || got.Drive != 4 {
		t.Fatalf("merged raise = %+v, %v", got, err)
	}

	// the agent recovered in a new pane asks again: the ask follows it
	moved := sample("/r")
	moved.Pane = "w3-1"

	if got, _, _ := Raise(dir, moved, now); got.Pane != "w3-1" {
		t.Errorf("re-raised from a new pane, pane = %q, want w3-1", got.Pane)
	}
}

// Prose ending a sentence before question 1 is the ask's background, so the
// questions keep their options; prose that runs into "1." stays a question.
func TestSplit(t *testing.T) {
	t.Parallel()

	cases := []struct {
		text, context string
		want          []Question
	}{
		{
			text:    "CI is red on lint. 1. Fix it here? [fix | leave]",
			context: "CI is red on lint.",
			want:    []Question{{N: 1, Text: "Fix it here?", Options: []string{"fix", "leave"}}},
		},
		{
			text: "1. Merge? [yes | no]",
			want: []Question{{N: 1, Text: "Merge?", Options: []string{"yes", "no"}}},
		},
		{
			text: "Should we merge after 1. lint passes?",
			want: []Question{{N: 1, Text: "Should we merge after 1. lint passes?"}},
		},
		{
			text: "Should the drive merge #204 now?",
			want: []Question{{N: 1, Text: "Should the drive merge #204 now?"}},
		},
		{
			// a dotted list of choices is not a list of questions
			text: "CI is red. Options: 1. leave it red 2. fix it 3. rerun",
			want: []Question{{N: 1, Text: "CI is red. Options: 1. leave it red 2. fix it 3. rerun"}},
		},
		{
			text: "Which do you prefer? 1. the client 2. the server",
			want: []Question{{N: 1, Text: "Which do you prefer? 1. the client 2. the server"}},
		},
	}

	for _, c := range cases {
		context, got := Split(c.text)
		if context != c.context || !slices.EqualFunc(got, c.want, func(a, b Question) bool {
			return a.N == b.N && a.Text == b.Text && slices.Equal(a.Options, b.Options)
		}) {
			t.Errorf("Split(%q) = %q, %+v; want %q, %+v", c.text, context, got, c.context, c.want)
		}
	}
}

// Choices written in a question's prose are named; bracketed options and a
// plain free-text question are not.
func TestLint(t *testing.T) {
	t.Parallel()

	for text, warns := range map[string]bool{
		"CI is red on the lint job. Options: 1) leave it red, 2) fix it in this PR, 3) rerun once more": true,
		"1. What next? a) leave it b) fix it":                    true,
		"CI is red. Options: 1. leave it red 2. fix it 3. rerun": true,
		"Which do you prefer? 1. the client 2. the server":       true,
		"1. Fix it here? [fix | leave | rerun]":                  false,
		"1. Which port should it listen on?":                     false,
		"1. Keep v1. 2 clients use it? [keep | drop]":            false,
		"Fix it (1) here or (2) in a follow-up? [here | follow]": false,
	} {
		if got := len(Lint(Parse(text))) > 0; got != warns {
			t.Errorf("Lint(%q) warns = %v, want %v", text, got, warns)
		}
	}
}

// A raise moves the prose before question 1 into the context, after any
// context given, and a re-raise of the same text fills a missing context.
func TestRaiseKeepsContext(t *testing.T) {
	t.Parallel()

	dir, now := t.TempDir(), time.Now()

	a := sample("/r")
	a.Text = "Lint is red. 1. Fix it? [fix | leave]"
	a.Context = "Run 42 failed."

	got, _, err := Raise(dir, a, now)
	if err != nil || got.Context != "Run 42 failed. Lint is red." || len(got.Questions) != 1 ||
		len(got.Questions[0].Options) != 2 {
		t.Fatalf("raised = %+v, %v", got, err)
	}

	b := sample("/r")
	b.Text = "1. Merge? [yes | no]"

	if _, _, err := Raise(dir, b, now); err != nil {
		t.Fatal(err)
	}

	b.Context = "Checks are green."

	if got, _, _ := Raise(dir, b, now); got.Context != "Checks are green." {
		t.Errorf("re-raised with a context, context = %q", got.Context)
	}
}

// The user is told of an ask once, on the first raise that may tell them.
// A quiet raise before it does not use the telling up. An ask answered
// meanwhile tells no one.
func TestTellOncePerOpenAsk(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	now := time.Date(2026, 12, 4, 16, 13, 16, 0, time.UTC)

	// the quiet raise: in the inbox, nobody told
	a, fresh, err := Raise(dir, sample("/r"), now)
	if err != nil || !fresh {
		t.Fatalf("raise = %+v, %v, %v", a, fresh, err)
	}

	if again, fresh, _ := Raise(dir, sample("/r"), now.Add(time.Second)); fresh || !again.ToldAt.IsZero() {
		t.Fatalf("the second raise: fresh %v, told at %v", fresh, again.ToldAt)
	}

	if !Tell(dir, a, now.Add(time.Second)) {
		t.Error("the first raise that may tell did not")
	}

	if Tell(dir, a, now.Add(2*time.Second)) {
		t.Error("told twice")
	}

	if open, _ := Open(dir); len(open) != 1 || open[0].ToldAt.IsZero() {
		t.Errorf("open = %+v, want the ask still open and marked told", open)
	}

	other := sample("/other")
	b, _, _ := Raise(dir, other, now)

	if _, err := Claim(dir, b.Key(), ByPane, "1. yes", true, now.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}

	if Tell(dir, b, now.Add(2*time.Minute)) {
		t.Error("an answered ask told the user")
	}
}

// An answer that never reached the agent leaves an ask anyone can answer
// again, with nothing of the first answer on it.
func TestReopenPutsAnUndeliveredAnswerBack(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	now := time.Now()

	a, _, err := Raise(dir, sample("/r"), now)
	if err != nil {
		t.Fatal(err)
	}

	if _, err := Claim(dir, a.Key(), BySkill, "1. yes", false, now); err != nil {
		t.Fatal(err)
	}

	back, err := Reopen(dir, a.Key())
	if err != nil || back.Answer != "" || back.By != "" || !back.AnsweredAt.IsZero() {
		t.Fatalf("Reopen = %+v, %v; want the ask with no answer", back, err)
	}

	if open, _ := Open(dir); len(open) != 1 || open[0].Text != a.Text {
		t.Fatalf("open after Reopen = %+v", open)
	}

	if _, isOpen, _ := Get(dir, a.Key()); !isOpen {
		t.Error("the reopened ask still reads as answered")
	}

	if _, err := Claim(dir, a.Key(), ByAsks, "1. no", false, now); err != nil {
		t.Errorf("the second answer = %v", err)
	}
}

func TestReopenLeavesAnAnswerOnItsWay(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	now := time.Now()

	driven := sample("/r")
	driven.Drive = 3

	for name, tc := range map[string]struct {
		ask       Ask
		delivered bool
	}{
		"a drive takes it":    {ask: driven},
		"the agent has heard": {ask: sample("/q"), delivered: true},
	} {
		a, _, err := Raise(dir, tc.ask, now)
		if err != nil {
			t.Fatal(err)
		}

		if _, err := Claim(dir, a.Key(), BySkill, "1. yes", tc.delivered, now); err != nil {
			t.Fatal(err)
		}

		if _, err := Reopen(dir, a.Key()); !errors.Is(err, ErrAnswerMoving) {
			t.Errorf("%s: Reopen = %v, want ErrAnswerMoving", name, err)
		}

		if _, isOpen, _ := Get(dir, a.Key()); isOpen {
			t.Errorf("%s: the ask went back open", name)
		}
	}
}
