package explainrun_test

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/amberpixels/f10/cli/internal/agentctl"
	"github.com/amberpixels/f10/cli/internal/daemon"
	"github.com/amberpixels/f10/cli/internal/explain"
	"github.com/amberpixels/f10/cli/internal/explainrun"
	"github.com/amberpixels/f10/cli/internal/flock"
	"github.com/amberpixels/f10/cli/internal/gitx/gitxtest"
	"github.com/amberpixels/f10/cli/internal/records"
	"github.com/amberpixels/f10/cli/internal/seam"
	"github.com/amberpixels/f10/cli/internal/shell"
	"github.com/amberpixels/f10/cli/internal/storage"
	"github.com/amberpixels/f10/cli/internal/target"
	"github.com/amberpixels/f10/cli/internal/testenv"
)

func TestMain(m *testing.M) { testenv.Main(m) }

// seen is one call the fake claude got: its folder, its prompt, its
// arguments, its environment and the inputs it could read.
type seen struct {
	dir, prompt string
	args, env   []string
	inputs      map[string]string
}

type claude struct {
	mu    sync.Mutex
	calls []seen
	// reply answers a call; nil gives one beat
	reply func(ctx context.Context, s seen) (shell.Result, error)
}

const oneBeat = `{"title":"Stack","intro":"","beats":["It orders branches."],"paths":["a.go","../out"]}`

func enveloped(structured string) shell.Result {
	return shell.Result{Stdout: `{"is_error":false,"result":"","structured_output":` + structured + `}`}
}

func useClaude(t *testing.T) *claude {
	t.Helper()

	c := &claude{}

	explainrun.UseClaude(t, nil)
	seam.Swap(t, &shell.CaptureGroup,
		func(ctx context.Context, dir, input, _ string, args ...string) (shell.Result, error) {
			s := seen{dir: dir, prompt: input, args: args, env: shell.EnvOf(ctx), inputs: map[string]string{}}

			in := args[slices.Index(args, "--add-dir")+1]
			entries, _ := os.ReadDir(in)

			for _, e := range entries {
				text, _ := os.ReadFile(filepath.Join(in, e.Name()))
				s.inputs[e.Name()] = string(text)
			}

			c.mu.Lock()
			c.calls = append(c.calls, s)
			reply := c.reply
			c.mu.Unlock()

			if reply != nil {
				return reply(ctx, s)
			}

			return enveloped(oneBeat), nil
		})

	return c
}

func (c *claude) last(t *testing.T) seen {
	t.Helper()
	c.mu.Lock()
	defer c.mu.Unlock()

	if len(c.calls) == 0 {
		t.Fatal("no model was called")
	}

	return c.calls[len(c.calls)-1]
}

func (c *claude) count() int {
	c.mu.Lock()
	defer c.mu.Unlock()

	return len(c.calls)
}

// project is a repository whose tasks are files, so no host is asked.
type project struct {
	gitxtest.Repo

	dir  string
	root storage.Root
}

func newProject(t *testing.T) project {
	t.Helper()

	dir := filepath.Join(t.TempDir(), "shop")
	p := project{Repo: gitxtest.Init(t, dir, "main"), dir: dir, root: storage.InRepo(dir)}
	p.write(
		t,
		".f10/instructions/project.md",
		"---\nvisibility: stealth\ntracker:\n  kind: files\n  id: AB-###\n---\n# shop\n",
	)
	p.write(t, ".git/info/exclude", ".f10/\n")
	p.Commit("2026-12-01T10:00:00", "a.go", "package a\n", "first")

	return p
}

func (p project) write(t *testing.T, name, text string) {
	t.Helper()

	path := filepath.Join(p.dir, name)
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
}

func (p project) target(t *testing.T) *target.Target {
	t.Helper()

	tg, err := target.At(t.Context(), p.dir, true, "explain")
	if err != nil {
		t.Fatal(err)
	}

	return tg
}

func runner() *explainrun.Runner {
	return &explainrun.Runner{Background: func() (context.Context, func(), error) {
		return context.Background(), func() {}, nil
	}}
}

func text(s string) explainrun.Subject { return explainrun.Subject{Text: s} }

func (p project) start(t *testing.T, rn *explainrun.Runner, q explainrun.Request) (explainrun.Run, *records.Record) {
	t.Helper()

	r, rec, err := rn.Start(t.Context(), p.target(t), q)
	if err != nil {
		t.Fatal(err)
	}

	return r, rec
}

func (p project) ended(t *testing.T, id string) explainrun.Run {
	t.Helper()

	for deadline := time.Now().Add(10 * time.Second); time.Now().Before(deadline); time.Sleep(5 * time.Millisecond) {
		if r, err := explainrun.Get(p.root, id); err == nil && r.State != explainrun.Running {
			return r
		}
	}

	t.Fatal("the run never ended")

	return explainrun.Run{}
}

// done runs an explain to its end and fails on any other end.
func (p project) done(t *testing.T, q explainrun.Request) explainrun.Run {
	t.Helper()

	r, rec := p.start(t, runner(), q)
	if rec != nil {
		t.Fatalf("%v was offered in place of a run", rec.Name)
	}

	if r = p.ended(t, r.ID); r.State != explainrun.Done {
		t.Fatalf("ended %s: %s", r.State, r.Reason)
	}

	return r
}

func (p project) record(t *testing.T, name string) (records.Record, explain.Draft) {
	t.Helper()

	rec, body, err := records.Open(p.root, records.Explain, name)
	if err != nil {
		t.Fatal(err)
	}

	return rec, explain.Parse(body)
}

func (p project) count(t *testing.T) int {
	t.Helper()

	recs, err := records.List(p.root, records.Filter{Kind: records.Explain})
	if err != nil {
		t.Fatal(err)
	}

	return len(recs)
}

// The command line is the boundary: each flag here closes a way to write, to
// run something or to read outside the checkout.
func TestTheRunIsConfined(t *testing.T) {
	t.Parallel()

	got := explainrun.Args("/in", "{}", agentctl.Profile{Model: "opus", Effort: "high"})
	want := []string{
		"-p", "--restricted", "--strict-mcp-config", "--disable-slash-commands",
		"--permission-prompts", "none", "--no-session-persistence",
		"--tools", "Read,Grep,Glob", "--allowedTools", "Read,Grep,Glob",
		"--disallowedTools", "Read(**/.env*),Read(**/*.pem),Read(**/*.key),Read(**/*.p12),Read(**/*.pfx)," +
			"Read(**/id_rsa*),Read(**/id_ed25519*),Read(**/id_ecdsa*),Read(**/credentials.json)," +
			"Read(**/.netrc),Read(**/.npmrc),Read(**/.git/config)",
		"--add-dir", "/in", "--json-schema", "{}", "--output-format", "json", "--model", "opus", "--effort", "high",
	}

	if !slices.Equal(got, want) {
		t.Errorf("args\n%q\nwant\n%q", got, want)
	}
}

// stepRules is the hash of the explain step's rules the prompt was last
// written from.
const stepRules = "cec456c24bfd"

// The step is prose for a session and the prompt is Go, so neither can hold
// the other. This only says when they may have parted.
func TestTheRulesFollowTheStep(t *testing.T) {
	t.Parallel()

	raw, err := os.ReadFile(filepath.Join("..", "..", "..", "steps", "explain.md"))
	if err != nil {
		t.Fatal(err)
	}

	_, rules, ok := strings.Cut(string(raw), "\n## A change:")
	rules, _, found := strings.Cut(rules, "\n## Save it")

	if !ok || !found {
		t.Fatal("steps/explain.md has no rules between its change and its Save it sections")
	}

	sum := sha256.Sum256([]byte(rules))
	if got := hex.EncodeToString(sum[:6]); got != stepRules {
		t.Errorf(
			"the explain step's rules changed: see whether prompt.go needs the same change, then set stepRules to %q",
			got,
		)
	}
}

func TestEnvKeepsTheSignInAndNoStrayKey(t *testing.T) {
	t.Parallel()

	in := []string{
		"PATH=/bin", "HOME=/h", "CLAUDE_CONFIG_DIR=/c", "CLAUDE_CODE_OAUTH_TOKEN=t", "CLAUDE_CODE_SESSION_ID=s",
		"CLAUDECODE=1", "F10_SESSION_ID=s", "ANTHROPIC_API_KEY=k", "OTHER=x",
	}

	want := []string{"PATH=/bin", "HOME=/h", "CLAUDE_CONFIG_DIR=/c", "CLAUDE_CODE_OAUTH_TOKEN=t"}
	if got := explainrun.Env(in, nil); !slices.Equal(got, want) {
		t.Errorf("env %q, want %q", got, want)
	}

	if got := explainrun.Env(in, []string{"ANTHROPIC_API_KEY"}); !slices.Contains(got, "ANTHROPIC_API_KEY=k") {
		t.Errorf("a project that names the key loses it: %q", got)
	}
}

// The replies are what Claude Code 2.1.358 printed, cut to the fields read.
func TestAFailureSaysWhyAndSavesNothing(t *testing.T) {
	const signedOut = `{"is_error":true,"api_error_status":null,"api_error":"no_credential",` +
		`"result":"Not logged in · Please run /login"}`

	for name, tc := range map[string]struct {
		res  shell.Result
		want string
	}{
		"signed out": {shell.Result{Stdout: signedOut, Code: 1}, "nobody is signed in"},
		"a refused token": {shell.Result{
			Stdout: `{"is_error":true,"api_error_status":401,"result":"Failed to authenticate."}`, Code: 1,
		}, "nobody is signed in"},
		"a limit": {shell.Result{
			Stdout: `{"is_error":true,"api_error_status":429,"result":"You've hit your limit, resets 3pm"}`, Code: 1,
		}, "a usage limit was reached: You've hit your limit, resets 3pm"},
		"an old claude":   {shell.Result{Stderr: "error: unknown option '--restricted'", Code: 1}, "update it"},
		"a crash":         {shell.Result{Stderr: "boom\nmore", Code: 2}, "claude failed: boom"},
		"the wrong shape": {enveloped(`[1]`), "not in the shape"},
		"no parts":        {enveloped(`{"title":"x","intro":"","beats":[" "],"paths":[]}`), "not in the shape"},
	} {
		t.Run(name, func(t *testing.T) {
			p, c := newProject(t), useClaude(t)
			c.reply = func(context.Context, seen) (shell.Result, error) { return tc.res, nil }

			r, _ := p.start(t, runner(), explainrun.Request{Subject: text("stack")})
			if r = p.ended(t, r.ID); r.State != explainrun.Failed || !strings.Contains(r.Reason, tc.want) {
				t.Errorf("ended %s: %q, want %q", r.State, r.Reason, tc.want)
			}

			if n := p.count(t); n != 0 {
				t.Errorf("a failed run left %d records", n)
			}
		})
	}

	t.Run("no claude", func(t *testing.T) {
		p := newProject(t)
		useClaude(t)
		explainrun.UseClaude(t, errors.New("not found"))

		r, _ := p.start(t, runner(), explainrun.Request{Subject: text("stack")})
		if r = p.ended(t, r.ID); !strings.Contains(r.Reason, "install Claude Code") {
			t.Errorf("reason %q", r.Reason)
		}
	})
}

func TestAConceptIsSavedWithTheFilesThatDefineIt(t *testing.T) {
	p, c := newProject(t), useClaude(t)

	r := p.done(t, explainrun.Request{Subject: text("  grace   period "), Asked: "is it a delay?"})
	rec, d := p.record(t, r.Record)

	if rec.Subject != "grace period" || rec.Explain.Asked != "is it a delay?" || rec.Commit == "" ||
		rec.Branch != "main" {
		t.Errorf("record %+v", rec)
	}

	// a path outside the checkout is the model's mistake, and is dropped
	if !slices.Equal(rec.Paths, []string{"a.go"}) || len(d.Beats) != 1 {
		t.Errorf("paths %q, beats %v", rec.Paths, d.Beats)
	}

	s := c.last(t)
	if !strings.Contains(s.prompt, "The subject: grace period\n") || !strings.Contains(s.prompt, "is it a delay?") {
		t.Errorf("prompt:\n%s", s.prompt)
	}

	if slices.ContainsFunc(s.args, func(a string) bool { return strings.Contains(a, "grace") }) {
		t.Error("the caller's words are an argument")
	}
}

func TestAPathOutsideTheCheckoutIsRefused(t *testing.T) {
	p, c := newProject(t), useClaude(t)

	secret := filepath.Join(t.TempDir(), "secret.go")
	if err := os.WriteFile(secret, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}

	if err := os.Symlink(secret, filepath.Join(p.dir, "link.go")); err != nil {
		t.Fatal(err)
	}

	for _, s := range []string{secret, "../shop2/a.go", "~/x", "link.go", ""} {
		_, _, err := runner().Start(t.Context(), p.target(t), explainrun.Request{Subject: text(s)})
		if _, ok := errors.AsType[explainrun.InvalidError](err); !ok {
			t.Errorf("%q: %v, want a refusal", s, err)
		}
	}

	if c.count() != 0 {
		t.Error("a refused subject reached the model")
	}

	r := p.done(t, explainrun.Request{Subject: text("a.go")})
	if rec, _ := p.record(t, r.Record); rec.Explain.About != "path a.go" {
		t.Errorf("about %q", rec.Explain.About)
	}
}

const task = "---\nstatus: open\n---\n# Retry uploads\n\nThree tries.\n"

// A task with no branch is explained from its text and plan. One with a
// worktree is read there, its uncommitted work in the diff.
func TestATaskIsReadWhereItsWorkIs(t *testing.T) {
	p, c := newProject(t), useClaude(t)
	p.write(t, ".f10/tasks/001-retry-uploads.md", task)
	p.write(t, ".f10/plans/AB-1.md", "# the plan\n")

	p.done(t, explainrun.Request{Subject: explainrun.Subject{Task: "AB-1"}})

	s := c.last(t)
	if !strings.Contains(s.inputs["task.md"], "Three tries.") || s.inputs["plan.md"] != "# the plan\n" ||
		!strings.Contains(s.prompt, "Nothing of this task is built yet") {
		t.Fatalf("inputs %v\nprompt:\n%s", s.inputs, s.prompt)
	}

	tree := filepath.Join(t.TempDir(), "tree")
	p.Git("worktree", "add", "-q", "-b", "AB-1/retry-uploads", tree)

	if err := os.WriteFile(filepath.Join(tree, "a.go"), []byte("package a // retried\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	r := p.done(t, explainrun.Request{Subject: text("ab-1")})
	s = c.last(t)

	if want, _ := filepath.EvalSymlinks(tree); s.dir != want {
		t.Errorf("read in %s, want the task's worktree %s", s.dir, want)
	}

	if !strings.Contains(s.inputs["change.diff"], "+package a // retried") {
		t.Errorf("the diff lacks the uncommitted work:\n%s", s.inputs["change.diff"])
	}

	if rec, _ := p.record(t, r.Record); !rec.Explain.Uncommitted || rec.Task != "AB-1" ||
		rec.Branch != "AB-1/retry-uploads" {
		t.Errorf("record %+v", rec.Explain)
	}
}

// A file git does not track yet is in no diff, and may be all the work there is.
func TestATasksNewFilesAreNamed(t *testing.T) {
	p, c := newProject(t), useClaude(t)
	p.write(t, ".f10/tasks/001-retry-uploads.md", task)

	tree := filepath.Join(t.TempDir(), "tree")
	p.Git("worktree", "add", "-q", "-b", "AB-1/retry-uploads", tree)

	if err := os.WriteFile(filepath.Join(tree, "retry it.go"), []byte("package a\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	p.done(t, explainrun.Request{Subject: text("AB-1")})

	s := c.last(t)
	if s.inputs["new-files.txt"] != "retry it.go\n" || strings.Contains(s.prompt, "The change is empty") {
		t.Errorf("inputs %v\nprompt:\n%s", s.inputs, s.prompt)
	}
}

// A question about a file's explain needs the file: the explain may have left
// out what is asked.
func TestAQuestionAboutAFileReadsItAgain(t *testing.T) {
	p, c := newProject(t), useClaude(t)
	plan := &explainrun.File{Task: "AB-1", Kind: "plan", Name: "AB-1", Title: "Plan", Content: []byte("stage 9")}
	name := p.done(t, explainrun.Request{Subject: explainrun.Subject{File: plan}}).Record

	c.reply = func(context.Context, seen) (shell.Result, error) { return enveloped(`{"answer":"yes"}`), nil }

	ask := func(q explainrun.Question) seen {
		t.Helper()

		q.Record, q.Text = name, "what is stage 9?"

		r, err := runner().Ask(t.Context(), p.target(t), q)
		if err != nil {
			t.Fatal(err)
		}

		p.ended(t, r.ID)

		return c.last(t)
	}

	var asked explainrun.File

	s := ask(explainrun.Question{File: func(f explainrun.File) *explainrun.File {
		asked = f

		return plan
	}})
	if s.inputs["file.md"] != "stage 9" || asked.Task != "AB-1" || asked.Kind != "plan" || asked.Name != "AB-1" {
		t.Errorf("asked for %+v, inputs %v", asked, s.inputs)
	}

	gone := func(explainrun.File) *explainrun.File { return nil }
	if s = ask(explainrun.Question{File: gone}); !strings.Contains(s.prompt, "can no longer be read") {
		t.Errorf("a file that is gone is not said to be:\n%s", s.prompt)
	}
}

// The run's own files must not make the checkout dirty where records are committed.
func TestARunLeavesAPublicCheckoutClean(t *testing.T) {
	p := newProject(t)
	useClaude(t)
	p.write(t, ".git/info/exclude", "")
	p.write(
		t,
		".f10/instructions/project.md",
		"---\nvisibility: public\ntracker:\n  kind: files\n  id: AB-###\n---\n# shop\n",
	)
	p.Git("add", "-A")
	p.Git("commit", "-qm", "records")

	r := p.done(t, explainrun.Request{Subject: text("a.go")})

	if got := strings.TrimSpace(
		p.Git("status", "--porcelain", "--untracked-files=all"),
	); got != "?? .f10/explains/"+r.Record+".md" {
		t.Errorf("status\n%s", got)
	}

	// nor does the record itself, which waits there for a commit
	again := p.done(t, explainrun.Request{Subject: text("other")})
	if rec, _ := p.record(t, again.Record); rec.Explain.Uncommitted {
		t.Error("a saved record reads as uncommitted work")
	}
}

// A fork's request is read from the host alone: its branch was never here.
func TestARequestIsReadFromTheHost(t *testing.T) {
	p, c := newProject(t), useClaude(t)
	p.Git("remote", "add", "origin", "git@github.com:acme/shop.git")

	head := strings.Repeat("a", 40)

	seam.Swap(t, &shell.Has, func(string) bool { return true })
	seam.Swap(t, &shell.Capture, func(_ context.Context, _, name string, args ...string) (shell.Result, error) {
		switch call := name + " " + strings.Join(args, " "); {
		case strings.HasPrefix(call, "gh pr view 12 "):
			return shell.Result{Stdout: `{"number":12,"title":"Retry uploads","body":"Three tries.","state":"OPEN",` +
				`"headRefName":"patch-1","headRefOid":"` + head + `","baseRefName":"main","isCrossRepository":true}`}, nil
		case strings.HasPrefix(call, "gh pr diff 12"):
			return shell.Result{Stdout: "+retried"}, nil
		default:
			return shell.Result{Code: 1, Stderr: "unscripted: " + call}, nil
		}
	})

	r := p.done(t, explainrun.Request{Subject: text("#12")})

	s := c.last(t)
	if s.inputs["change.diff"] != "+retried" || !strings.Contains(s.inputs["request.md"], "Three tries.") ||
		!strings.Contains(s.prompt, "may not hold this change") {
		t.Errorf("inputs %v\nprompt:\n%s", s.inputs, s.prompt)
	}

	if rec, _ := p.record(t, r.Record); rec.Subject != "PR #12: Retry uploads" || rec.Commit != head {
		t.Errorf("record %+v", rec)
	}

	same := explainrun.Request{Subject: explainrun.Subject{Request: 12}}
	if _, rec := p.start(t, runner(), same); rec == nil {
		t.Error("an unmoved request's explain is not offered")
	}

	// pushed, and nothing here fetched it
	head = strings.Repeat("b", 40)

	if _, rec := p.start(t, runner(), same); rec != nil {
		t.Error("offered though the request's head moved")
	}
}

// What is offered in place of a run must still answer the same question.
func TestCurrent(t *testing.T) {
	ask := func(s string) explainrun.Request { return explainrun.Request{Subject: text(s)} }

	offered := func(t *testing.T, p project, q explainrun.Request) bool {
		t.Helper()

		r, rec := p.start(t, runner(), q)
		if rec == nil {
			p.ended(t, r.ID)
		}

		return rec != nil
	}

	t.Run("a thing", func(t *testing.T) {
		p := newProject(t)
		useClaude(t)
		p.done(t, ask("a.go"))

		if !offered(t, p, ask("a.go")) {
			t.Error("an unchanged file's explain is not offered")
		}

		if q := ask("a.go"); offered(t, p, explainrun.Request{Subject: q.Subject, Asked: "why?"}) {
			t.Error("an explain that never answered these words is offered")
		}

		if q := ask("a.go"); offered(t, p, explainrun.Request{Subject: q.Subject, Again: true}) {
			t.Error("again is ignored")
		}

		p.write(t, "a.go", "package a // now\n")

		if offered(t, p, ask("a.go")) {
			t.Error("offered over uncommitted work")
		}

		p.Commit("2026-12-02T10:00:00", "a.go", "package a // later\n", "second")

		if offered(t, p, ask("a.go")) {
			t.Error("offered after a commit to it")
		}
	})

	t.Run("a task whose plan was rewritten", func(t *testing.T) {
		p := newProject(t)
		useClaude(t)
		p.write(t, ".f10/tasks/001-retry-uploads.md", task)
		p.write(t, ".f10/plans/AB-1.md", "one")
		p.done(t, ask("AB-1"))

		if !offered(t, p, ask("AB-1")) {
			t.Error("an unchanged task's explain is not offered")
		}

		p.write(t, ".f10/plans/AB-1.md", "two")

		if offered(t, p, ask("AB-1")) {
			t.Error("offered though the plan it was made from is gone")
		}
	})

	t.Run("a task's file", func(t *testing.T) {
		p := newProject(t)
		useClaude(t)

		file := func(body string) explainrun.Request {
			return explainrun.Request{Subject: explainrun.Subject{File: &explainrun.File{
				Task: "AB-1", Kind: "plan", Name: "AB-1", Title: "Plan", Content: []byte(body),
			}}}
		}

		p.done(t, file("one"))
		p.write(t, "a.go", "dirty\n")

		if !offered(t, p, file("one")) {
			t.Error("the code's state holds back the explain of a file outside it")
		}

		if offered(t, p, file("two")) {
			t.Error("offered for a file written since")
		}
	})

	t.Run("another branch's", func(t *testing.T) {
		p := newProject(t)
		useClaude(t)

		tree := filepath.Join(t.TempDir(), "tree")
		p.Git("worktree", "add", "-q", "-b", "feat", tree)

		there := p
		there.dir = tree
		there.Dir = tree
		p.done(t, ask("a.go"))

		if !offered(t, there, ask("a.go")) {
			t.Error("a branch that reads the same is not offered main's explain")
		}

		there.Commit("2026-12-02T10:00:00", "a.go", "package a // feat\n", "feat")

		if offered(t, there, ask("a.go")) {
			t.Error("main's explain is offered on a branch that changed the file")
		}

		there.done(t, explainrun.Request{Subject: text("a.go"), Asked: "on feat"})

		if offered(t, p, explainrun.Request{Subject: text("a.go"), Asked: "on feat"}) {
			t.Error("the branch's explain is offered on main")
		}
	})

	t.Run("one written in a session", func(t *testing.T) {
		p := newProject(t)
		useClaude(t)

		head := strings.TrimSpace(p.Git("rev-parse", "HEAD"))
		if _, err := explain.Save(p.root.Explains(), explain.Draft{
			Meta: explain.Meta{
				Subject: "Grace period", Branch: "main", Commit: head, Paths: []string{"a.go"}, Written: time.Now(),
			},
			Beats: []explain.Beat{{Text: "one"}},
		}); err != nil {
			t.Fatal(err)
		}

		if !offered(t, p, ask("grace period")) {
			t.Error("a session's explain of the same words is not offered")
		}
	})
}

// blocked makes claude wait until the returned func is called.
func (c *claude) blocked() (chan struct{}, func()) {
	started, gate := make(chan struct{}, 8), make(chan struct{})

	c.mu.Lock()
	defer c.mu.Unlock()

	c.reply = func(ctx context.Context, _ seen) (shell.Result, error) {
		started <- struct{}{}

		select {
		case <-gate:
			return enveloped(oneBeat), nil
		case <-ctx.Done():
			return shell.Result{Code: -1}, nil
		}
	}

	return started, sync.OnceFunc(func() { close(gate) })
}

func TestTwoAtOnceAndOneOfASubject(t *testing.T) {
	p, c := newProject(t), useClaude(t)
	started, release := c.blocked()
	defer release()

	rn := runner()

	var (
		wg   sync.WaitGroup
		runs [2]explainrun.Run
	)

	for i := range runs {
		wg.Go(func() { runs[i], _ = p.start(t, rn, explainrun.Request{Subject: text("one")}) })
	}

	wg.Wait()
	<-started

	if runs[0].ID != runs[1].ID {
		t.Fatalf("two runs of one subject: %s and %s", runs[0].ID, runs[1].ID)
	}

	two, _ := p.start(t, rn, explainrun.Request{Subject: text("two")})
	<-started

	// another runner is another process: a command with no daemon
	_, _, err := runner().Start(t.Context(), p.target(t), explainrun.Request{Subject: text("three")})

	busy, ok := errors.AsType[explainrun.BusyError](err)
	if !ok || !slices.Equal(busy.Running, []string{"one", "two"}) {
		t.Fatalf("a third start: %v", err)
	}

	release()

	for _, id := range []string{runs[0].ID, two.ID} {
		if r := p.ended(t, id); r.State != explainrun.Done {
			t.Errorf("%s ended %s: %s", r.Subject, r.State, r.Reason)
		}
	}

	p.done(t, explainrun.Request{Subject: text("three")})
}

func TestStopLeavesNothing(t *testing.T) {
	p, c := newProject(t), useClaude(t)
	started, release := c.blocked()
	defer release()

	rn := runner()
	r, _ := p.start(t, rn, explainrun.Request{Subject: text("one")})
	<-started

	if _, err := runner().Stop(t.Context(), p.root, r.ID); !errors.Is(err, explainrun.ErrElsewhere) {
		t.Errorf("a stop from another process: %v", err)
	}

	got, err := rn.Stop(t.Context(), p.root, r.ID)
	if err != nil || got.State != explainrun.Stopped || p.count(t) != 0 {
		t.Errorf("stopped as %+v, %v, with %d records", got, err, p.count(t))
	}

	if _, err := rn.Stop(t.Context(), p.root, "../x"); !errors.Is(err, explainrun.ErrNoRun) {
		t.Errorf("a stop of no run: %v", err)
	}
}

func TestADaemonThatEndsSaysSo(t *testing.T) {
	p, c := newProject(t), useClaude(t)
	started, release := c.blocked()
	defer release()

	bg, end := context.WithCancel(t.Context())
	rn := &explainrun.Runner{Background: func() (context.Context, func(), error) { return bg, func() {}, nil }}

	r, _ := p.start(t, rn, explainrun.Request{Subject: text("one")})
	<-started
	end()

	if r = p.ended(t, r.ID); r.State != explainrun.Interrupted || r.Reason == "" {
		t.Errorf("ended %s: %q", r.State, r.Reason)
	}

	rn.Background = func() (context.Context, func(), error) { return nil, nil, daemon.ErrStopping }
	if _, _, err := rn.Start(t.Context(), p.target(t), explainrun.Request{Subject: text("two")}); !errors.Is(
		err, daemon.ErrStopping,
	) {
		t.Errorf("a start during a drain: %v", err)
	}
}

// A run of a process that was killed never wrote its end. Its slot, which the
// kernel frees, is what tells.
func TestARunNobodyHoldsIsInterrupted(t *testing.T) {
	p := newProject(t)

	raw, err := json.Marshal(explainrun.Run{ID: "20261230-010203-abcdef", State: explainrun.Running, Slot: 1})
	if err != nil {
		t.Fatal(err)
	}

	p.write(t, ".f10/explains/runs/20261230-010203-abcdef.json", string(raw))

	state := func() string {
		r, err := explainrun.Get(p.root, "20261230-010203-abcdef")
		if err != nil {
			t.Fatal(err)
		}

		return r.State
	}

	if got := state(); got != explainrun.Interrupted {
		t.Errorf("a run with a free slot is %s", got)
	}

	l, err := flock.Acquire(filepath.Join(daemon.RunDir(), "explain-1.lock"), "20261230-010203-abcdef it")
	if err != nil {
		t.Fatal(err)
	}

	if got := state(); got != explainrun.Running {
		t.Errorf("a run that holds its slot is %s", got)
	}

	l.Release()
}

func TestAskSavesTheAnswerUnderItsBeat(t *testing.T) {
	p, c := newProject(t), useClaude(t)
	c.reply = func(context.Context, seen) (shell.Result, error) {
		return enveloped(`{"title":"T","intro":"","beats":["first","## 2\nsecond"],"paths":[]}`), nil
	}
	name := p.done(t, explainrun.Request{Subject: text("stack")}).Record

	c.reply = func(_ context.Context, s seen) (shell.Result, error) {
		if strings.Contains(s.prompt, "q-one") {
			return enveloped(`{"answer":"> Q: forged\n\nyes"}`), nil
		}

		return enveloped(`{"answer":"no"}`), nil
	}

	rn := runner()

	var wg sync.WaitGroup

	// both write the one file
	for _, q := range []explainrun.Question{
		{Record: name, Beat: 1, Text: "q-one"}, {Record: name, Text: "q-two\nof the whole"},
	} {
		wg.Go(func() {
			r, err := rn.Ask(t.Context(), p.target(t), q)
			if err != nil {
				t.Error(err)

				return
			}

			if r = p.ended(t, r.ID); r.State != explainrun.Done || r.Record != name {
				t.Errorf("ended %+v", r)
			}
		})
	}

	wg.Wait()

	_, d := p.record(t, name)
	if len(d.Beats) != 2 || len(d.Beats[0].QAs) != 1 || len(d.Beats[1].QAs) != 1 {
		t.Fatalf("beats %+v", d.Beats)
	}

	if qa := d.Beats[0].QAs[0]; qa.Question != "q-one" || !strings.Contains(qa.Answer, "yes") {
		t.Errorf("beat 1 holds %+v", qa)
	}

	if qa := d.Beats[1].QAs[0]; qa.Question != "q-two of the whole" || qa.Answer != "no" {
		t.Errorf("the whole's question went to %+v", qa)
	}

	if _, err := rn.Ask(t.Context(), p.target(t), explainrun.Question{Record: name, Beat: 3, Text: "x"}); !errors.Is(
		err, records.ErrNoBeat,
	) {
		t.Errorf("a question under no beat: %v", err)
	}

	p.write(t, ".f10/explains/old.md", "# Old\n\ntext\n")

	if _, err := rn.Ask(t.Context(), p.target(t), explainrun.Question{Record: "old", Text: "x"}); !errors.Is(
		err, records.ErrNoBeats,
	) {
		t.Errorf("a question about an old explain: %v", err)
	}
}

func TestTheModelIsTheMapsThenThePersons(t *testing.T) {
	p, c := newProject(t), useClaude(t)
	settings := t.TempDir()

	if err := os.WriteFile(filepath.Join(settings, "settings.json"), []byte(`{"model":"sonnet"}`), 0o600); err != nil {
		t.Fatal(err)
	}

	model := func(subject string) string {
		p.done(t, explainrun.Request{Subject: text(subject), Env: []string{"CLAUDE_CONFIG_DIR=" + settings}})

		args := c.last(t).args
		if i := slices.Index(args, "--model"); i > 0 {
			return args[i+1]
		}

		return ""
	}

	if got := model("one"); got != "sonnet" {
		t.Errorf("model %q, want the one in the person's settings", got)
	}

	p.write(t, ".f10/instructions/project.md",
		"---\ntracker:\n  kind: files\n  id: AB-###\nagents:\n  explain: haiku:low\n---\n# shop\n")

	if got := model("two"); got != "haiku" {
		t.Errorf("model %q, want the map's explain key", got)
	}
}
