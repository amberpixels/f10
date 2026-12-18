package asknotify

import (
	"cmp"
	"context"
	"fmt"
	"io"
	"os"
	"regexp"
	"runtime"
	"strings"
	"time"

	"github.com/amberpixels/f10/cli/internal/agenthost"
	"github.com/amberpixels/f10/cli/internal/asks"
	"github.com/amberpixels/f10/cli/internal/edition"
	"github.com/amberpixels/f10/cli/internal/layout"
	"github.com/amberpixels/f10/cli/internal/ref"
	"github.com/amberpixels/f10/cli/internal/render"
	"github.com/amberpixels/f10/cli/internal/scope"
	"github.com/amberpixels/f10/cli/internal/shell"
	"github.com/amberpixels/f10/cli/internal/state"
)

// inboxConfigFile is the user's inbox settings in ~/.f10; f10 only reads it.
const inboxConfigFile = "inbox.md"

// notifyTimeout bounds a notify command: a hung notifier never holds an
// agent's ask or a drive's tick for long.
const notifyTimeout = 10 * time.Second

// AskLink is askName with the task linked; the url the ask carries is the
// lead's, so a bundle links its members from the ledger instead.
func AskLink(links *render.TaskLinks, a asks.Ask) string {
	if !strings.Contains(a.Task, ref.Separator) {
		links.Known(a.Project, a.Task, a.URL)
	}

	name := links.ID(a.Project, a.Task)
	if a.Project == "" {
		return name
	}

	return a.Project + ":" + name
}

// RaiseAsk puts a in the inbox and runs the notify command once per ask.
// That is the first raise given one, which a hook's quiet raise may come
// before. It returns the ask as the inbox holds it, else a. Neither failing
// changes the run that asked, and a line says so.
func RaiseAsk(
	ctx context.Context,
	w io.Writer,
	dir string,
	a asks.Ask,
	now time.Time,
	notify func(context.Context, asks.Ask) error,
) asks.Ask {
	raised, _, err := asks.Raise(dir, a, now)
	if err != nil {
		fmt.Fprintf(w, "  keeping %s's ask in the inbox: %v\n", AskLink(render.LinksFor(w, false), a), err)

		a.ParseText()

		return a
	}

	if notify != nil && asks.Tell(dir, raised, now) {
		if err := notify(ctx, raised); err != nil {
			fmt.Fprintf(w, "  notifying %s's ask: %v\n", AskLink(render.LinksFor(w, false), a), err)
		}
	}

	return raised
}

// inboxConfig is ~/.f10/inbox.md's frontmatter.
type inboxConfig struct {
	// Notify runs per new ask through sh, {task}, {question} and {url}
	// standing for shell variables; "off" runs nothing, empty the desktop
	// default
	Notify string `yaml:"notify"`
}

// NotifySetting is the notify value ~/.f10/inbox.md holds, "" when unset.
func NotifySetting() (string, error) {
	var cfg inboxConfig
	if _, err := scope.ReadUserConfig(inboxConfigFile, &cfg); err != nil {
		return "", err
	}

	return cfg.Notify, nil
}

// Notify tells the user of a new ask by the command ~/.f10/inbox.md names, else
// the desktop's own notification.
func Notify(ctx context.Context, a asks.Ask) error {
	setting, err := NotifySetting()
	if err != nil {
		return err
	}

	argv, env := NotifyArgv(setting, a, runtime.GOOS, shell.LookPath)
	if len(argv) == 0 {
		return nil
	}

	ctx, cancel := context.WithTimeout(ctx, notifyTimeout)
	defer cancel()

	// env sets the variables for the command alone, never as shell text
	if len(env) > 0 {
		argv = append(append([]string{"env"}, env...), argv...)
	}

	res, err := shell.Capture(ctx, "", argv[0], argv[1:]...)

	switch {
	case err != nil:
		return fmt.Errorf("%s: %w", argv[0], err)
	case res.Code != 0:
		return fmt.Errorf("%s: exit %d: %s", argv[0], res.Code, strings.TrimSpace(res.Stderr+" "+res.Stdout))
	}

	return nil
}

// NotifyArgv is the command run for a, and its environment. A placeholder
// becomes a shell variable, never the agent's text, so a question holding
// `$(...)` or a backtick is printed, not run, however the template quotes it.
func NotifyArgv(notify string, a asks.Ask, goos string, look func(string) (string, error)) ([]string, []string) {
	question := a.Text
	if len(a.Questions) > 0 {
		question = a.Questions[0].Text
	}

	switch strings.TrimSpace(notify) {
	case "off":
		return nil, nil
	case "":
	default:
		cmd := strings.NewReplacer(
			"{task}", "${F10_ASK_TASK}",
			"{question}", "${F10_ASK_QUESTION}",
			"{url}", "${F10_ASK_URL}",
		).Replace(notify)

		return []string{"sh", "-c", cmd},
			[]string{"F10_ASK_TASK=" + a.Task, "F10_ASK_QUESTION=" + question, "F10_ASK_URL=" + a.URL}
	}

	title := edition.CLI() + " · " + a.Task + " asks"

	switch goos {
	case "darwin":
		return []string{
			"osascript",
			"-e",
			"display notification " + appleQuote(question) + " with title " + appleQuote(title),
		}, nil
	case "linux":
		if _, err := look("notify-send"); err == nil {
			return []string{"notify-send", title, question}, nil
		}
	}

	return nil, nil
}

func appleQuote(s string) string {
	return `"` + strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(s) + `"`
}

// AskFromRun is the ask a driven agent's run records, placed by its cwd.
func AskFromRun(ctx context.Context, r *state.Run, cwd string) (asks.Ask, bool) {
	if r.Ask == "" || r.Task == "" {
		return asks.Ask{}, false
	}

	lay := layout.Locate(ctx, cwd)
	if lay.StorageRoot == "" {
		return asks.Ask{}, false
	}

	task, _, _ := strings.Cut(r.Task, "+")

	return asks.Ask{
		Task:     strings.ToUpper(task),
		URL:      r.URL,
		Root:     lay.StorageRoot.Path(),
		Main:     cmp.Or(lay.MainRoot, lay.CheckoutRoot),
		Project:  lay.Project,
		Worktree: lay.CheckoutRoot,
		Pane:     agenthost.Here().Slot,
		Skill:    r.Leaf,
		Text:     r.Ask,
		Context:  r.AskContext,
		AskedAt:  r.AskAt,
	}, true
}

// PaneAnswered claims the open ask of the checkout at cwd for a prompt
// typed in its pane, a reply that picks options stored as the options it names.
// It starts the resume of its drive apart from this hook, which has
// seconds to live. It returns the asks it closed.
func PaneAnswered(ctx context.Context, cwd, prompt string) []asks.Ask {
	if Injected(prompt) {
		return nil
	}

	root := layout.Locate(ctx, cwd).CheckoutRoot
	if root == "" {
		return nil
	}

	dir := asks.Dir(ctx)

	open, err := asks.Open(dir)
	if err != nil {
		return nil
	}

	var closed []asks.Ask

	for _, a := range open {
		// finish's question is the drive's, not the agent's
		if a.Worktree != root || a.Skill == "finish" {
			continue
		}

		answer := strings.TrimSpace(prompt)
		if resolved, ok := asks.ResolveReply(asks.ShownQuestions(a), answer); ok {
			answer = resolved
		}

		claimed, err := asks.Claim(dir, a.Key(), asks.ByPane, answer, true, time.Now())
		if err != nil {
			continue
		}

		closed = append(closed, claimed)

		if claimed.Drive == 0 {
			continue
		}

		if exe, err := os.Executable(); err == nil {
			_ = shell.Detached(exe, "inbox", "resume", claimed.Key())
		}
	}

	return closed
}

// Injected reports a prompt the harness or the daemon put in the pane, such
// as a subagent's hand-back or a batch report. A harness prompt opens with a
// tag frame like `<agent-message from=...>`, a daemon report with the Marker
// line, and no typed answer does. The hook payload has no field that tells
// them apart.
func Injected(prompt string) bool {
	prompt = strings.TrimSpace(prompt)
	first, _, _ := strings.Cut(prompt, "\n")

	return marker.MatchString(strings.TrimSpace(first)) || tagged(prompt)
}

// marker is the daemon's first line: an edition's name, the dot, the batch
// and what happened. The dot is never typed in a reply to an ask.
var marker = regexp.MustCompile(`^[a-z][a-z0-9-]{0,31} · batch [0-9]+ (ended( \(exit [0-9]+\))?|(halted|asks)( \S+)?)$`)

// Marker is the first line of a daemon report to a pane, which Injected
// reads: `f10 · batch 3 ended`. what is `ended`, `ended (exit <code>)`,
// `halted <task>` or `asks <task>`, the task left out when none is known.
func Marker(cli string, batch int, what string) string {
	return fmt.Sprintf("%s · batch %d %s", cli, batch, strings.TrimSpace(what))
}

func tagged(prompt string) bool {
	tag, ok := strings.CutPrefix(prompt, "<")
	if !ok {
		return false
	}

	end := strings.IndexAny(tag, "> \n")
	if end <= 0 {
		return false
	}

	// a digit may follow the first letter, as in a queued <f10-event> from
	// before the marker
	for i, c := range tag[:end] {
		if (c < 'a' || c > 'z') && c != '-' && (i == 0 || c < '0' || c > '9') {
			return false
		}
	}

	return true
}
