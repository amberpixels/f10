// Package hook is f10's one entry point for Claude Code hook events: they
// seed the run's badge, become typed observations and record the run's waits
// on the user. Nothing here fails a run: a payload, state file or observer
// that errors is dropped and the hook exits 0.
package hook

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/amberpixels/f10/cli/internal/agentctl"
	"github.com/amberpixels/f10/cli/internal/edition"
	"github.com/amberpixels/f10/cli/internal/flow"
	"github.com/amberpixels/f10/cli/internal/observe"
	"github.com/amberpixels/f10/cli/internal/state"
	"github.com/amberpixels/f10/cli/internal/transcript"
)

// Payload is the part of a hook event's JSON the arms read, decoded once.
type Payload struct {
	Event        string          `json:"hook_event_name"`
	Session      string          `json:"session_id"`
	Cwd          string          `json:"cwd"`
	Source       string          `json:"source"`       // SessionStart: startup, resume, clear, compact
	CommandName  string          `json:"command_name"` // UserPromptExpansion
	CommandArgs  string          `json:"command_args"`
	ToolName     string          `json:"tool_name"` // PreToolUse, PostToolUse, PostToolUseFailure, PermissionRequest
	ToolUseID    string          `json:"tool_use_id"`
	ToolInput    json.RawMessage `json:"tool_input"`
	ToolResponse json.RawMessage `json:"tool_response"`
	Prompt       string          `json:"prompt"` // UserPromptSubmit
	Model        string          `json:"model"`  // SessionStart, when the source carries one
	Transcript   string          `json:"transcript_path"`
	Error        string          `json:"error"` // StopFailure: the API error's kind, such as rate_limit
	PromptID     string          `json:"prompt_id"`
	// Background is Stop's list of work still running, decoded apart
	// (leftRunning) so a shape f10 does not know never fails the payload
	Background json.RawMessage `json:"background_tasks"`
}

// StatuslineLinkEnv set to "off" sets Env.KeepStatusline.
// The eval runner sets it for every agent it starts.
const StatuslineLinkEnv = "F10_STATUSLINE_LINK"

// Env is everything a hook reaches outside its payload, so a test can point
// it at a temp directory and stub what needs a real project.
type Env struct {
	StateDir   string
	Home       string
	PluginRoot string // where the status-line renderer lives, bin/<edition>-state.sh
	// KeepStatusline leaves ~/.claude/<edition>/statusline alone in a sandboxed
	// session, because an eval agent's plugin root may be a temp copy
	KeepStatusline bool
	Debug          bool // F10_STATE_DEBUG: append every payload to hooks.log
	Now            func() time.Time

	// StorageRoot is the checkout's storage root for a cwd, in-repo or
	// out-of-tree; empty when it cannot tell.
	StorageRoot func(ctx context.Context, cwd string) string
	// TaskID is the tracker task id a created issue's url names, in the
	// project's id format; empty when it cannot tell.
	TaskID func(ctx context.Context, cwd, url string) string
	// TaskURL is the url f10 recorded for a task id when it created or read
	// the task. It is empty when f10 has none.
	TaskURL func(ctx context.Context, cwd, id string) string
	// PromptTyped is told of every prompt submitted, with the session's
	// cwd: one typed in an asking agent's pane answers its ask. Its text
	// reaches the model as context on that prompt. A non-nil release frees
	// the pane, called once the run is off its ask, because a drive reads
	// the run as soon as the pane frees.
	PromptTyped func(ctx context.Context, cwd, prompt string) (text string, release func())
	// PromptNote is the context line a plain prompt gets when no step runs
	// in the session: how to record work the prompt adds beyond the cwd's
	// task. It is empty when the cwd has no task with an intent.
	PromptNote func(ctx context.Context, cwd string) string
	// StatusText is what `f10 status [token]` prints for a session, and
	// whether the model must take the turn: a question to relay, or a token
	// that names no task.
	StatusText func(ctx context.Context, session, token string) (string, bool)

	// Git runs git for the readers that fall back to the repo when a
	// command cut its output. Nil runs the git on PATH.
	Git observe.Git

	// Profile is the agent profile f10 started the cwd's branch with; the
	// zero profile for a session f10 did not start.
	Profile func(ctx context.Context, cwd string) agentctl.Profile

	// RaiseAsk puts the ask the run at cwd holds in the inbox and, with tell,
	// notifies the user and shows the pane blocked. The Stop hook tells, so
	// nothing shows before the turn has printed the ask's banner. A prompt
	// raises quietly, so a reply typed before that Stop still finds its ask.
	RaiseAsk func(ctx context.Context, cwd string, r state.Run, tell bool)

	// StartedSkill is the skill f10 started in the checkout at cwd with no
	// task, "" for any other checkout.
	StartedSkill func(ctx context.Context, cwd string) string

	// Nudge tells the daemon that the run at cwd, under the storage root,
	// moved, asking for a watch pass when pass is set. It must return
	// quickly and never fail the hook: polling covers a lost nudge.
	Nudge func(ctx context.Context, root, cwd, event string, pass bool)

	// Observers receive every observation after the badge has applied it.
	Observers []observe.Observer
	// WrittenThisRun reports a file a command named as written since the
	// session's run started; nil counts nothing as written.
	WrittenThisRun func(ctx context.Context, session, path string) bool
}

func (e *Env) now() time.Time {
	if e.Now != nil {
		return e.Now()
	}

	return time.Now()
}

func (e *Env) git() observe.Git {
	if e.Git != nil {
		return e.Git
	}

	return runGit
}

// gitWait bounds one git read: the async hook has 5s in all, and a locked or
// huge repo must not spend them.
const gitWait = time.Second

func runGit(dir string, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), gitWait)
	defer cancel()

	c := exec.CommandContext(ctx, "git", args...)
	c.Dir = dir

	out, err := c.Output()

	return strings.TrimSpace(string(out)), err
}

// Dispatch handles one hook event and returns what the hook prints on
// stdout: a verdict for a typed `/f10:status [id]`, nothing otherwise.
func Dispatch(ctx context.Context, raw []byte, env *Env) []byte {
	if env.Debug {
		debugLog(env.StateDir, raw)
	}

	var p Payload
	if err := json.Unmarshal(raw, &p); err != nil {
		return nil
	}

	sid := cmp.Or(p.Session, state.Session())

	notify(ctx, env, sid, p.Cwd, waits(env, sid, p)...)
	background(env, sid, p)

	switch p.Event {
	case "UserPromptSubmit":
		// the mark proves to a drive that the agent took a prompt, even when
		// the turn ended between two of its looks
		if sid != "" && p.Cwd != "" {
			_ = state.MarkPrompt(env.StateDir, sid, state.RootOf(ctx, p.Cwd), p.PromptID, env.now())
		}

		answers := false

		if env.PromptTyped != nil && p.Cwd != "" {
			raiseQuietly(ctx, env, sid, p.Cwd)

			text, release := env.PromptTyped(ctx, p.Cwd, p.Prompt)
			if release != nil {
				answers = true

				answered(ctx, env, sid, p.Cwd)
				release()
			}

			if text != "" {
				return promptContext(p.Event, text)
			}
		}

		if !answers && noted(env, sid, p) {
			if text := env.PromptNote(ctx, p.Cwd); text != "" {
				return promptContext(p.Event, text)
			}
		}
	case "UserPromptExpansion":
		// the typed path, which the Skill tool never sees. A status for this
		// session or one task id is answered here, unless it holds a question
		// to relay or names no task, which the model takes (answerStatus checks)
		if token, ok := statusToken(p.CommandName, p.CommandArgs); ok {
			if out := answerStatus(ctx, env, sid, token); out != nil {
				return out
			}
		}

		handArgs(env, sid, p.CommandName, p.CommandArgs)
		seed(ctx, env, sid, skillOf(p.CommandName), p.CommandArgs, p.Cwd, p.Transcript)
		beginTurn(ctx, env, sid, p.CommandName)
		seedStarted(ctx, env, sid, p.CommandName, p.Cwd)
		notify(ctx, env, sid, p.Cwd, started(ctx, env, sid, p, p.CommandName, p.CommandArgs)...)
	case "PreToolUse":
		// the model calling the skill itself, which the expansion never sees
		if p.ToolName != "Skill" {
			return nil
		}

		var in struct {
			Skill string `json:"skill"`
			Args  string `json:"args"`
		}

		_ = json.Unmarshal(p.ToolInput, &in)
		handArgs(env, sid, in.Skill, in.Args)
		seed(ctx, env, sid, skillOf(in.Skill), in.Args, p.Cwd, p.Transcript)
		beginTurn(ctx, env, sid, in.Skill)
		notify(ctx, env, sid, p.Cwd, started(ctx, env, sid, p, in.Skill, in.Args)...)
	case "PostToolUse":
		obs := written(ctx, env, sid, observed(ctx, env, p))
		b := badge{env: env, session: sid, cwd: p.Cwd}

		for _, o := range obs {
			observe.Stamp(o, sid, p.Cwd, env.now())
			_ = b.Observe(ctx, o)
		}

		notify(ctx, env, sid, p.Cwd, obs...)
	case "Stop":
		if sid == "" {
			return nil
		}

		var (
			stop   *observe.SessionStopped
			usage  *transcript.Usage
			found  bool       // the session has a run, which a nudge may concern
			halted bool       // the turn left the run stopped or done, which a watch pass reports
			asking *state.Run // the run as saved, when the turn ended on an ask
		)

		_ = state.Update(
			ctx,
			env.StateDir,
			sid,
			hookLockWait,
			env.now(),
			func(r *state.Run, loaded bool) (bool, error) {
				if !loaded {
					return false, nil
				}

				found = true

				// read before the backstop: the ledger keeps where the run stopped,
				// never the done the backstop infers
				stop = stopped(r)

				// a catchup's turn ends with the ship it ran between untouched,
				// so a running ship there is that ship's pause, not its end
				backstop := r.Turn == "" && r.Backstop()
				ended := r.EndTurn()

				halted = backstop || stop != nil && (stop.Status == "done" || state.Stopped(stop.Status))

				if stop != nil {
					stop.Backstop = backstop
					// a done run counts this turn, its last; failed or partial
					// runs go on, since a drive follows them up
					usage = turnUsage(env.StateDir, sid, p.Transcript, stop.Status == "done" || backstop)
				}

				// the ask itself raises, because a model can drop the
				// `set blocked` beside it. asks.Raise knows an ask already answered.
				if r.Ask != "" {
					saved := *r
					asking = &saved
				}

				return backstop || ended, nil
			},
		)

		if stop != nil {
			model := ""
			if usage != nil {
				model = usage.Model
				notify(ctx, env, sid, p.Cwd, &observe.TurnUsed{Task: stop.Task, Usage: *usage})
			}

			stop.RunContext = runContext(ctx, env, sid, p.Cwd, p.Transcript, model)
			notify(ctx, env, sid, p.Cwd, stop)
		}

		// before the nudge, so a woken drive finds the ask in the inbox
		if asking != nil && env.RaiseAsk != nil && p.Cwd != "" {
			env.RaiseAsk(ctx, p.Cwd, *asking, true)
		}

		// after the save, so a woken drive reads this turn's state
		if found {
			nudge(ctx, env, p.Cwd, "stop", halted)
		}
	case "SessionStart":
		if !env.KeepStatusline {
			linkStatusline(env)
		}

		// `<session>.started` is when this session loaded the plugin; doctor
		// compares it with the install's update time. Compact and clear keep
		// the loaded plugin, so only startup and resume mark it.
		if sid != "" && (p.Source == "startup" || p.Source == "resume") {
			if err := os.MkdirAll(env.StateDir, 0o750); err == nil {
				_ = os.WriteFile(state.StartedPath(env.StateDir, sid), nil, 0o600)
			}
		}

		// a source without a model (compact) keeps the one recorded before,
		// touched so a session that outlives the prune age keeps it
		if sid != "" && p.Model != "" {
			if err := os.MkdirAll(env.StateDir, 0o750); err == nil {
				_ = os.WriteFile(state.ModelPath(env.StateDir, sid), []byte(p.Model+"\n"), 0o600)
			}
		} else if sid != "" {
			now := env.now()
			_ = os.Chtimes(state.ModelPath(env.StateDir, sid), now, now)
		}

		state.Prune(env.StateDir, env.now())
	}

	return nil
}

// noted reports a plain prompt that gets Env.PromptNote's line. Implement,
// a review entry and judge carry the rule in their own procedure, and a
// request made while planning is still the plan's, so those get none.
// It reads the run without the session lock.
func noted(env *Env, sid string, p Payload) bool {
	if env.PromptNote == nil || p.Cwd == "" || strings.HasPrefix(strings.TrimSpace(p.Prompt), "/") {
		return false
	}

	r, err := state.Load(state.Path(env.StateDir, sid))
	if sid == "" || err != nil {
		return true
	}

	if r.Capture == "running" || r.Plan == "running" {
		return false
	}

	return r.Ship != "running" || !slices.Contains([]string{"implement", "review", "judge"}, flow.Parse(r.Leaf).Step)
}

// nudge hands a run's move to Env.Nudge, with the cwd's storage root.
// raiseQuietly puts the session run's ask in the inbox before a prompt is
// read as its answer: the Stop hook is async, so the prompt may arrive
// before its raise. It tells no one, and the Stop hook's raise still does.
func raiseQuietly(ctx context.Context, env *Env, sid, cwd string) {
	if env.RaiseAsk == nil || sid == "" {
		return
	}

	r, err := state.Load(state.Path(env.StateDir, sid))
	if err != nil || r.Ask == "" {
		return
	}

	env.RaiseAsk(ctx, cwd, *r, false)
}

func nudge(ctx context.Context, env *Env, cwd, event string, pass bool) {
	if env.Nudge == nil || env.StorageRoot == nil || cwd == "" {
		return
	}

	if root := env.StorageRoot(ctx, cwd); root != "" {
		env.Nudge(ctx, root, cwd, event, pass)
	}
}

// skillOf is the phase skill a command or Skill-tool name refers to, "" for
// none. A bare name is accepted, a wrong match costing one badge for one
// turn, except debug: a bare one is as likely another plugin's, and seeding
// clears the run.
func skillOf(name string) string {
	prefix := edition.Process().Prefix()
	if name == prefix+"debug" {
		return "debug"
	}

	name = strings.TrimPrefix(name, prefix)
	if slices.Contains(state.Phases, name) {
		return name
	}

	return ""
}

// handArgs leaves a skill's arguments for its preamble, which runs before the
// model and cannot take them on its command line. A bare name is written too,
// as skillOf accepts one; only an f10 preamble of that name ever reads it.
func handArgs(env *Env, sid, name, args string) {
	if skill := strings.TrimPrefix(name, edition.Process().Prefix()); skill != "" {
		_ = state.WriteArgs(env.StateDir, sid, skill, args, env.now())
	}
}

// notify stamps observations and hands them to every observer, in order.
func notify(ctx context.Context, env *Env, sid, cwd string, obs ...observe.Observation) {
	for _, o := range obs {
		if observe.MetaOf(o).Session == "" {
			observe.Stamp(o, sid, cwd, env.now())
		}

		for _, ob := range env.Observers {
			_ = ob.Observe(ctx, o)
		}
	}
}

// skillStarted is an f10 skill starting, any of them, not only the badge's
// phases. A bare `/f10:status` is answered without a run and is none.
func skillStarted(name, args string) []observe.Observation {
	skill, ok := strings.CutPrefix(name, edition.Process().Prefix())
	if !ok && skillOf(name) == "" || skill == "" || skill == "status" && args == "" {
		return nil
	}

	return []observe.Observation{&observe.SkillStarted{Skill: skill, Args: args}}
}

// stopped is where a run stands as a turn ends: the latest phase the run
// reached, its status and leaf; nil when no phase has started.
func stopped(r *state.Run) *observe.SessionStopped {
	phase := ""

	for _, ph := range state.Phases {
		if r.Status(ph) != state.Upcoming {
			phase = ph
		}
	}

	if phase == "" {
		return nil
	}

	return &observe.SessionStopped{Task: r.Task, Phase: phase, Status: r.Status(phase), Leaf: r.Leaf}
}

// answered moves a run stopped on its ask to running at the same leaf, as the
// agent itself would on an answer. A drive then never raises the answered ask
// again. A catchup's turn writes no phase. A started skill has none to move,
// so its ask is dropped. Any other run with no stopped phase keeps its ask,
// which is how a drive follows a ci triage answered in the pane.
func answered(ctx context.Context, env *Env, sid, cwd string) {
	if sid == "" {
		return
	}

	// asked before the lock, since it runs git
	started := env.StartedSkill != nil && cwd != "" && env.StartedSkill(ctx, cwd) != ""

	_ = state.Update(ctx, env.StateDir, sid, hookLockWait, env.now(), func(r *state.Run, loaded bool) (bool, error) {
		phase, stopped := r.StoppedPhase()
		if !loaded || r.Ask == "" || r.Turn != "" {
			return false, nil
		}

		if !stopped {
			if started {
				r.LeaveAsk()
			}

			return started, nil
		}

		return true, r.Set(phase, "running", r.Leaf)
	})
}

// hookLockWait bounds a hook's wait on another writer of its session; the
// badge is best-effort, so a hook that waits it out drops its one update
// rather than saving over a newer one.
const hookLockWait = 2 * time.Second

func seed(ctx context.Context, env *Env, sid, skill, args, cwd, transcriptPath string) {
	if skill == "" || sid == "" {
		return
	}

	_ = state.Update(ctx, env.StateDir, sid, hookLockWait, env.now(), func(r *state.Run, _ bool) (bool, error) {
		startUsage(env.StateDir, sid, transcriptPath)

		seeded := r.Seed(ctx, skill, args, cwd)
		if seeded {
			state.ForgetRead(env.StateDir, sid)
		}

		return seeded, nil
	})
}

// seedStarted opens a run for the session of a skill f10 started with no
// task. waits and background record only a session that has a run, and an
// audit's own skill opens none.
func seedStarted(ctx context.Context, env *Env, sid, name, cwd string) {
	skill, ok := strings.CutPrefix(name, edition.Process().Prefix())
	if !ok || sid == "" || cwd == "" || env.StartedSkill == nil || env.StartedSkill(ctx, cwd) != skill {
		return
	}

	_ = state.Update(ctx, env.StateDir, sid, hookLockWait, env.now(), func(r *state.Run, loaded bool) (bool, error) {
		if loaded {
			return false, nil
		}

		r.Skill, r.Root = skill, state.RootOf(ctx, cwd)

		return true, nil
	})
}

// beginTurn records a phaseless skill's turn on the session's run, so f10
// state refuses its phase writes until the turn's Stop.
func beginTurn(ctx context.Context, env *Env, sid, name string) {
	skill, ok := strings.CutPrefix(name, edition.Process().Prefix())
	if !ok || sid == "" {
		return
	}

	_ = state.Update(ctx, env.StateDir, sid, hookLockWait, env.now(), func(r *state.Run, loaded bool) (bool, error) {
		return loaded && r.BeginTurn(skill), nil
	})
}

// started is a skill start carrying the run context.
func started(ctx context.Context, env *Env, sid string, p Payload, name, args string) []observe.Observation {
	obs := skillStarted(name, args)
	if len(obs) == 0 {
		return nil
	}

	return withContext(obs, runContext(ctx, env, sid, p.Cwd, p.Transcript, ""))
}

// written drops a file a command named but this run did not write, before
// the badge or any observer sees it: a read is not a save.
func written(ctx context.Context, env *Env, sid string, obs []observe.Observation) []observe.Observation {
	return slices.DeleteFunc(obs, func(o observe.Observation) bool {
		return observe.MetaOf(o).Named &&
			(env.WrittenThisRun == nil || !env.WrittenThisRun(ctx, sid, observe.PathOf(o)))
	})
}

// observed turns a PostToolUse payload into observations.
func observed(ctx context.Context, env *Env, p Payload) []observe.Observation {
	switch p.ToolName {
	case "Bash":
		var in struct {
			Command string `json:"command"`
		}

		var out struct {
			Stdout string `json:"stdout"`
			Stderr string `json:"stderr"`
		}

		_ = json.Unmarshal(p.ToolInput, &in)
		_ = json.Unmarshal(p.ToolResponse, &out)

		obs := observe.FromBashIn(in.Command, p.Cwd, out.Stdout, out.Stderr, env.git())

		// a plan archived is a move under plans/, and an artifact a command
		// wrote is named in it, so other commands skip the storage-root lookup
		moves := strings.Contains(in.Command, "mv") && strings.Contains(in.Command, "plans")
		named := slices.ContainsFunc(
			observe.ArtifactDirs,
			func(d string) bool { return strings.Contains(in.Command, d) },
		)

		if !moves && !named {
			return obs
		}

		root := ""
		if env.StorageRoot != nil && p.Cwd != "" {
			root = env.StorageRoot(ctx, p.Cwd)
		}

		if moves {
			obs = append(obs, observe.FromMoves(in.Command, p.Cwd, root)...)
		}

		if named {
			obs = append(obs, observe.FromCommand(in.Command, p.Cwd, root)...)
		}

		return obs
	case "Write", "Edit":
		var in struct {
			Path string `json:"file_path"`
		}

		_ = json.Unmarshal(p.ToolInput, &in)

		if !strings.HasSuffix(in.Path, ".md") {
			return nil // every observed file is markdown; spare the storage-root lookup
		}

		root := ""
		if env.StorageRoot != nil && p.Cwd != "" {
			root = env.StorageRoot(ctx, p.Cwd)
		}

		if o := observe.FromWrite(in.Path, root); o != nil {
			return []observe.Observation{o}
		}
	}

	return nil
}

// linkStatusline re-points ~/.claude/<edition>/statusline at this install's
// renderer, since the plugin root moves with every update and the user's
// statusLine command names the link. Swapped in by rename, so a refresh never
// finds it missing.
func linkStatusline(env *Env) {
	if env.PluginRoot == "" || env.Home == "" {
		return
	}

	target := filepath.Join(env.PluginRoot, "bin", edition.Script("state.sh"))
	if _, err := os.Stat(target); err != nil {
		return
	}

	link := filepath.Join(edition.Process().StateHome(env.Home), "statusline")
	if dest, err := os.Readlink(link); err == nil && dest == target {
		return
	}

	if err := os.MkdirAll(filepath.Dir(link), 0o750); err != nil {
		return
	}

	tmp := fmt.Sprintf("%s.%d", link, os.Getpid())
	_ = os.Remove(tmp)

	if err := os.Symlink(target, tmp); err != nil {
		return
	}

	if err := os.Rename(tmp, link); err != nil {
		_ = os.Remove(tmp)
	}
}

func debugLog(dir string, raw []byte) {
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return
	}

	f, err := os.OpenFile(filepath.Join(dir, "hooks.log"), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return
	}

	defer f.Close()

	_, _ = f.Write(append(slices.Clone(raw), '\n'))
}

// statusToken is the task a typed `/f10:status` names, "" for a bare one;
// ok is false for any other command, or arguments that are not one task id
// (a flag, free words), which the skill reads.
func statusToken(name, args string) (string, bool) {
	if name != edition.Process().Prefix()+"status" && name != "status" {
		return "", false
	}

	switch f := strings.Fields(args); {
	case len(f) == 0:
		return "", true
	case len(f) == 1 && !strings.HasPrefix(f[0], "-"):
		return f[0], true
	}

	return "", false
}

// answerStatus answers a typed `/f10:status [id]` with a blocking verdict
// that ends the turn before the model runs, so it costs no model turn.
func answerStatus(ctx context.Context, env *Env, sid, token string) []byte {
	// with no reader a task id has no answer here, and the bare default
	// below is wrong for it
	text, pass := "", token != ""
	if env.StatusText != nil {
		text, pass = env.StatusText(ctx, sid, token)
		text = strings.TrimRight(text, "\n")
	}

	if pass {
		return nil
	}

	if text == "" {
		text = "no " + edition.CLI() + " run in this session"
	}

	out, err := json.Marshal(map[string]any{
		"decision": "block",
		"reason":   titled(text),
		"hookSpecificOutput": map[string]any{
			"hookEventName":          "UserPromptExpansion",
			"suppressOriginalPrompt": true,
		},
	})
	if err != nil {
		return nil
	}

	return append(out, '\n')
}

// titled puts the block under its own title, so the eye lands there and not
// on Claude Code's `blocked by hook` line; the "no model turn" tag says
// nothing went wrong. The rule follows the widest row, clamped to 44-72.
func titled(text string) string {
	w := 0
	for line := range strings.SplitSeq(text, "\n") {
		w = max(w, utf8.RuneCountInString(line))
	}

	w = min(max(w, 44), 72)
	title := edition.CLI() + " · status"
	pad := max(w-utf8.RuneCountInString(title)-13, 2) // 13 columns of tag

	return title + strings.Repeat(" ", pad) + "no model turn\n" + strings.Repeat("─", w) + "\n" + text
}

// promptContext is the hook output that adds text to the model's context.
func promptContext(event, text string) []byte {
	out, err := json.Marshal(map[string]any{
		"hookSpecificOutput": map[string]any{"hookEventName": event, "additionalContext": text},
	})
	if err != nil {
		return nil
	}

	return append(out, '\n')
}
