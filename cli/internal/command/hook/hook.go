// Package hook is the f10 hook command, which handles one Claude Code hook
// event read from stdin.
package hook

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/urfave/cli/v3"

	"github.com/amberpixels/f10/cli/internal/agentctl"
	"github.com/amberpixels/f10/cli/internal/agents"
	"github.com/amberpixels/f10/cli/internal/archive"
	"github.com/amberpixels/f10/cli/internal/asknotify"
	"github.com/amberpixels/f10/cli/internal/asks"
	"github.com/amberpixels/f10/cli/internal/daemon"
	"github.com/amberpixels/f10/cli/internal/edition"
	"github.com/amberpixels/f10/cli/internal/gitx"
	"github.com/amberpixels/f10/cli/internal/hook"
	"github.com/amberpixels/f10/cli/internal/layout"
	"github.com/amberpixels/f10/cli/internal/ledger"
	"github.com/amberpixels/f10/cli/internal/lore"
	"github.com/amberpixels/f10/cli/internal/observe"
	"github.com/amberpixels/f10/cli/internal/runplan"
	"github.com/amberpixels/f10/cli/internal/skillrun"
	"github.com/amberpixels/f10/cli/internal/stack"
	"github.com/amberpixels/f10/cli/internal/state"
	"github.com/amberpixels/f10/cli/internal/statusview"
	"github.com/amberpixels/f10/cli/internal/target"
	"github.com/amberpixels/f10/cli/internal/ui"
)

// AnswerLine is the context line a prompt gets when it answers an ask by
// picking options. The driven mode's prose matches it by the edition's name.
func AnswerLine(answer string) string { return ui.Prefixed("this reply answers your ask: " + answer) }

// AdditionNote is the context line a plain prompt gets in the worktree of a
// task whose change has an intent. It says how to record work the prompt
// adds beyond the task. It reads files and git alone, and is "" when
// anything is missing, because a hook never fails a prompt.
func AdditionNote(ctx context.Context, cwd string) string {
	t, err := target.At(ctx, cwd, true, "hook")
	if err != nil {
		return ""
	}

	r, err := t.BranchReference(ctx, "")
	if err != nil {
		return ""
	}

	id := r.Head().ID
	change := archive.ChangeOf(t.Layout.StorageRoot.Reviews(id))

	entries, err := (&lore.Store{Root: t.LoreRoot()}).Effective(change)
	if err != nil || !slices.ContainsFunc(entries, func(e lore.Entry) bool { return e.Kind == lore.KindIntent }) {
		return ""
	}

	return ui.Prefixed(
		id + ` has a recorded intent. If this prompt asks for work beyond the task, record it once the work is verified: ` +
			edition.CLI() + ` lore add addition --change ` + change + ` --origin user -m "<what was added, and why>". ` +
			`With the PR already open, also supersede the intent, so it describes what ships. ` +
			`A rename, a typo or a fix inside the planned work is not an addition.`,
	)
}

// Command is the hook noun: what hooks/hooks.json runs; hidden, since nobody types it.
func Command() *cli.Command {
	return &cli.Command{
		Name:   "hook",
		Usage:  "handle one Claude Code hook event; the payload on stdin",
		Hidden: true,
		Action: runHook,
	}
}

func runHook(ctx context.Context, cmd *cli.Command) error {
	// nothing a hook does may fail a run, a bug included
	defer func() { _ = recover() }()

	raw, err := io.ReadAll(os.Stdin)
	if err != nil || len(bytes.TrimSpace(raw)) == 0 {
		return nil
	}

	home, _ := os.UserHomeDir()

	// a synchronous event holds the prompt while it runs: a busy ledger
	// spools quickly, and the spool's replay waits for an async writer
	var event struct {
		Name string `json:"hook_event_name"`
	}

	_ = json.Unmarshal(raw, &event)

	recorder := &ledger.Observer{StateDir: state.Dir(ctx), Busy: ledger.BusyAsync, TaskID: hookTaskID}
	switch event.Name {
	case "UserPromptSubmit", "UserPromptExpansion", "PreToolUse", "PermissionRequest":
		recorder.Busy, recorder.NoReplay = ledger.BusySync, true
	}

	defer recorder.Close()

	env := &hook.Env{
		StateDir: state.Dir(ctx),
		Home:     home,
		// the shim exports its own root; Claude Code sets the other for hooks
		PluginRoot: edition.PluginRoot(""),
		// the eval runner's sandbox: its plugin root is not the user's install
		KeepStatusline: os.Getenv(hook.StatuslineLinkEnv) == "off",
		Debug:          os.Getenv("F10_STATE_DEBUG") != "",
		StorageRoot:    func(ctx context.Context, cwd string) string { return layout.Locate(ctx, cwd).StorageRoot.Path() },
		TaskID:         hookTaskID,
		TaskURL:        hookTaskURL,
		StatusText:     HookStatusText,
		PromptTyped: func(ctx context.Context, cwd, prompt string) (string, func()) {
			closed := asknotify.PaneAnswered(ctx, cwd, prompt)
			if len(closed) == 0 {
				return "", nil
			}

			var told []string

			for _, a := range closed {
				// the reply picked options: name them, so the agent need not map them
				if a.Answer != strings.TrimSpace(prompt) {
					told = append(told, AnswerLine(a.Answer))
				}
			}

			return strings.Join(told, "\n"), func() {
				for _, a := range closed {
					agents.ReleasePane(ctx, io.Discard, a)
				}
			}
		},
		PromptNote: AdditionNote,
		Profile:    hookProfile,
		RaiseAsk:   raiseRunAsk,
		StartedSkill: func(ctx context.Context, cwd string) string {
			lay := layout.Locate(ctx, cwd)
			if lay.StorageRoot == "" {
				return ""
			}

			r, _ := skillrun.In(lay.StorageRoot).At(lay.CheckoutRoot)

			return r.Skill
		},
		Nudge: func(ctx context.Context, root, cwd, event string, pass bool) {
			_ = daemon.Nudge(ctx, daemon.RunDir(), root, cwd, event, pass)
		},
		Observers:      []observe.Observer{recorder},
		WrittenThisRun: recorder.WrittenThisRun,
	}

	_, err = cmd.Writer.Write(hook.Dispatch(ctx, raw, env))

	// the replay points: both run async, so a backlog delays no prompt
	if event.Name == "SessionStart" || event.Name == "Stop" {
		_ = ledger.Sync(ctx)
	}

	return err
}

// raiseRunAsk puts the run's ask in the inbox and, with tell, notifies the
// user of a new one and shows its pane blocked. Their messages are dropped,
// because a hook's stdout reaches Claude Code.
func raiseRunAsk(ctx context.Context, cwd string, r state.Run, tell bool) {
	a, ok := asknotify.AskFromRun(ctx, &r, cwd)
	if !ok {
		return
	}

	var notify func(context.Context, asks.Ask) error
	if tell {
		notify = asknotify.Notify
	}

	raised := asknotify.RaiseAsk(ctx, io.Discard, asks.Dir(ctx), a, time.Now(), notify)
	if tell {
		agents.ReportBlocked(ctx, io.Discard, raised)
	}
}

// hookProfile is the profile the cwd's branch records, zero when it
// records none or git cannot tell.
func hookProfile(ctx context.Context, cwd string) agentctl.Profile {
	branch := gitx.CurrentBranch(ctx, cwd)
	if branch == "" {
		return agentctl.Profile{}
	}

	p, _ := runplan.RecordedProfile(ctx, cwd, branch)

	return p
}

func hookTaskID(ctx context.Context, cwd, url string) string {
	t, err := target.At(ctx, cwd, true, "hook")
	if err != nil {
		return ""
	}

	r, err := t.Reference(ctx, url)
	if err != nil {
		return ""
	}

	return r.ID
}

// hookTaskURL is the url f10 remembered for id when it created or read the
// task, so the badge names it without a tracker call.
func hookTaskURL(ctx context.Context, cwd, id string) string {
	return stack.KnownURL(ctx, cwd, id, "hook")
}

// HookStatusText is what `f10 status [token]` prints for the session in the
// hook's directory, and whether the model must take the turn.
func HookStatusText(ctx context.Context, session, token string) (string, bool) {
	dir, err := os.Getwd()
	if err != nil {
		return ui.Prefixed(err.Error()), false
	}

	text, pass := statusview.StatusText(ctx, dir, session, token)
	if !pass {
		statusview.UserRead(ctx, dir)
	}

	return text, pass
}
