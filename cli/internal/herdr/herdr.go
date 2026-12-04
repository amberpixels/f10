// Package herdr is the binary's door to Herdr, the terminal multiplexer f10
// opens task worktrees in. Every call goes through the herdr CLI as JSON, and
// the ids the next call needs are read from the answer rather than predicted.
package herdr

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/amberpixels/f10/cli/internal/agentctl"
	"github.com/amberpixels/f10/cli/internal/shell"
)

// The error codes this package acts on. Herdr answers agent_pane_busy while
// the pane runs anything but an idle shell, and agent_not_ready while an
// agent it started is still inside its start window.
const (
	CodePaneBusy         = "agent_pane_busy"
	CodeStartInputFailed = "agent_start_input_failed"
	CodeAgentNotFound    = "agent_not_found"
	CodeAgentNotReady    = "agent_not_ready"
	CodePaneNotFound     = "pane_not_found"
)

// How long StartAgent waits for a pane whose shell is still starting, how
// often it asks, and the longest gap between two progress reports.
// Variables so tests need not wait.
var (
	StartDeadline = 5 * time.Second
	StartPoll     = 200 * time.Millisecond
	StartReport   = time.Second
	// ReadyDeadline is how long Prompt waits for an agent still starting:
	// herdr's own default start timeout
	ReadyDeadline = 30 * time.Second
)

// An Error is herdr's own refusal: the error envelope it printed on stderr.
type Error struct {
	Op      string // the command, as `herdr <verb> <sub>`
	Code    string
	Message string
}

func (e *Error) Error() string {
	if e.Code == "" {
		return e.Op + ": " + e.Message
	}

	return e.Op + ": " + e.Code + ": " + e.Message
}

// Is lets errors.Is match an agent_not_found refusal against
// agentctl.ErrAgentNotFound, whatever the message reads.
func (e *Error) Is(target error) bool {
	return target == agentctl.ErrAgentNotFound && e.Code == CodeAgentNotFound
}

// IsCode reports whether err is herdr's refusal with code.
func IsCode(err error, code string) bool {
	var he *Error

	return errors.As(err, &he) && he.Code == code
}

// ErrNotInside is the one refusal: this process is not in a Herdr session,
// or cannot run the herdr CLI. Callers word it for their own users.
var ErrNotInside = errors.New("not inside a Herdr session")

// Available reports whether this process can reach Herdr: the session
// marks itself in the environment, and the CLI has to be on PATH.
func Available() error {
	if os.Getenv("HERDR_ENV") != "1" || !shell.Has("herdr") {
		return ErrNotInside
	}

	return nil
}

// A Workspace is what opening a worktree yields: the ids the agent calls
// are addressed by.
type Workspace struct {
	ID          string
	RootPane    string
	AlreadyOpen bool // Herdr was showing this checkout before the call
}

// OpenWorktree turns the checkout at path into a workspace labelled label,
// or returns the one already showing it. The main checkout goes as --cwd:
// without it Herdr takes the repo from the focused workspace and refuses
// when that one shows a linked worktree.
func OpenWorktree(ctx context.Context, dir, path, label string) (Workspace, error) {
	res, err := call(ctx, dir, "worktree", "open", "--cwd", dir, "--path", path, "--label", label)
	if err != nil {
		return Workspace{}, err
	}

	ws := Workspace{
		ID:          field(res, "workspace", "workspace_id"),
		RootPane:    field(res, "root_pane", "pane_id"),
		AlreadyOpen: res["already_open"] == true,
	}

	switch {
	case ws.ID == "":
		return Workspace{}, errors.New("herdr worktree open: no workspace.workspace_id in the response")
	case ws.RootPane == "":
		return Workspace{}, errors.New("herdr worktree open: no root_pane.pane_id in the response")
	}

	return ws, nil
}

// StartAgent launches an agent of kind in pane under name, args on its own
// command line. A shell still in its rc files answers busy, or refuses a
// line past the canonical limit its line editor has not lifted yet, so those
// refusals alone are retried until StartDeadline; waiting (when not nil)
// hears how long it has, on the first such answer then within StartReport.
func StartAgent(
	ctx context.Context,
	dir, name, kind, pane string,
	args []string,
	waiting func(waited time.Duration),
) error {
	cmd := []string{"agent", "start", name, "--kind", kind, "--pane", pane}
	if len(args) > 0 {
		cmd = append(append(cmd, "--"), args...)
	}

	begun := time.Now()
	deadline := begun.Add(StartDeadline)

	var reported time.Time

	for {
		_, err := call(ctx, dir, cmd...)
		if err == nil || !shellStarting(err) || !time.Now().Before(deadline) {
			return err
		}

		// report a poll early: the sleep and the herdr call both overrun, and
		// only a herdr call slower than a poll can push a gap past StartReport
		if waiting != nil && (reported.IsZero() || time.Since(reported)+2*StartPoll > StartReport) {
			reported = time.Now()
			waiting(reported.Sub(begun))
		}

		timer := time.NewTimer(StartPoll)

		select {
		case <-ctx.Done():
			timer.Stop()

			return errors.Join(err, ctx.Err())
		case <-timer.C:
		}
	}
}

// shellStarting reports a refusal that means the pane's shell has not
// reached its prompt. Herdr gives the canonical-mode case no code of its
// own, so its message tells it from other input failures.
func shellStarting(err error) bool {
	var he *Error

	return errors.As(err, &he) && (he.Code == CodePaneBusy ||
		he.Code == CodeStartInputFailed && strings.Contains(he.Message, "canonical mode"))
}

// AgentExists reports whether a live agent answers to target: its name, or
// the id of the pane hosting it.
func AgentExists(ctx context.Context, dir, target string) (bool, error) {
	_, err := call(ctx, dir, "agent", "get", target)

	switch {
	case err == nil:
		return true, nil
	case IsCode(err, CodeAgentNotFound):
		return false, nil
	default:
		return false, err
	}
}

// PaneIdleShell reports whether pane sits at its shell's prompt: the shell
// owns the terminal's foreground process group. Anything the shell runs,
// an rc child or a program, owns a group of its own.
func PaneIdleShell(ctx context.Context, dir, pane string) (bool, error) {
	res, err := call(ctx, dir, "pane", "process-info", "--pane", pane)
	if err != nil {
		return false, err
	}

	info, _ := res["process_info"].(map[string]any)
	shellPID, _ := info["shell_pid"].(float64)
	group, _ := info["foreground_process_group_id"].(float64)

	return shellPID != 0 && shellPID == group, nil
}

// Prompt submits text to the named agent and returns as soon as it is
// submitted. Never --wait: the caller may itself be an agent in Herdr. An
// agent just started refuses as not ready, writing nothing, so that refusal
// is retried until ReadyDeadline.
func Prompt(ctx context.Context, dir, name, text string) error {
	deadline := time.Now().Add(ReadyDeadline)

	for {
		_, err := call(ctx, dir, "agent", "prompt", name, text)
		if err == nil || !IsCode(err, CodeAgentNotReady) || !time.Now().Before(deadline) {
			return err
		}

		timer := time.NewTimer(StartPoll)

		select {
		case <-ctx.Done():
			timer.Stop()

			return errors.Join(err, ctx.Err())
		case <-timer.C:
		}
	}
}

// AskSource is the source f10 reports a pane's ask under, so a release
// drops only the state f10 set.
const AskSource = "f10:inbox"

// ReportBlocked marks pane's agent blocked on message, under AskSource.
func ReportBlocked(ctx context.Context, dir, pane, message string) error {
	_, err := call(ctx, dir, "pane", "report-agent", pane, "--source", AskSource, "--agent", "claude",
		"--state", "blocked", "--seq", seq(), "--message="+message)

	return err
}

// ReleaseAgent drops the state AskSource reported on pane, so herdr's own
// detection reads the agent again. Reporting working instead would hold
// the pane working after the agent's turn ends.
func ReleaseAgent(ctx context.Context, dir, pane string) error {
	_, err := call(ctx, dir, "pane", "release-agent", pane, "--source", AskSource, "--agent", "claude",
		"--seq", seq())

	return err
}

// seq orders reports from one source: herdr ignores one older than the last.
func seq() string { return strconv.FormatInt(time.Now().UnixNano(), 10) }

// RenameAgent gives the named agent a new name.
func RenameAgent(ctx context.Context, dir, name, to string) error {
	_, err := call(ctx, dir, "agent", "rename", name, to)

	return err
}

// RenameWorkspace gives the workspace a new label.
func RenameWorkspace(ctx context.Context, dir, id, label string) error {
	_, err := call(ctx, dir, "workspace", "rename", id, label)

	return err
}

// Screen is the named agent's visible screen, as text: `agent read`
// prints the terminal itself, not a JSON envelope.
func Screen(ctx context.Context, dir, name string) (string, error) {
	args := []string{"agent", "read", name, "--source", "visible"}

	res, err := shell.Capture(ctx, dir, "herdr", args...)
	if err != nil {
		return "", fmt.Errorf("running herdr agent read: %w", err)
	}

	if res.Code != 0 {
		if he := failure("herdr agent read", cmp.Or(res.Stderr, res.Stdout)); he != nil {
			return "", he
		}

		return "", fmt.Errorf("herdr agent read: %s", cmp.Or(res.Stderr, fmt.Sprintf("exit %d", res.Code)))
	}

	return res.Stdout, nil
}

// SendKeys presses keys in the named agent's terminal, by herdr's key names.
func SendKeys(ctx context.Context, dir, name string, keys ...string) error {
	_, err := call(ctx, dir, append([]string{"agent", "send-keys", name}, keys...)...)

	return err
}

// A Listed is one workspace as `workspace list` reports it. Path is the
// checkout the workspace shows, or "" for a workspace with no worktree.
type Listed struct {
	ID      string
	Label   string
	Path    string
	Focused bool
	Agent   string // herdr's agent_status: idle, working, done, unknown
}

// Workspaces lists every workspace the session shows.
func Workspaces(ctx context.Context, dir string) ([]Listed, error) {
	res, err := call(ctx, dir, "workspace", "list")
	if err != nil {
		return nil, err
	}

	raw, _ := res["workspaces"].([]any)

	list := make([]Listed, 0, len(raw))

	for _, item := range raw {
		obj, ok := item.(map[string]any)
		if !ok {
			continue
		}

		list = append(list, Listed{
			ID:      field(obj, "workspace_id"),
			Label:   field(obj, "label"),
			Path:    field(obj, "worktree", "checkout_path"),
			Focused: obj["focused"] == true,
			Agent:   field(obj, "agent_status"),
		})
	}

	return list, nil
}

// A Pane is one pane of a workspace as `pane list` reports it. Agent is the
// kind of agent the pane hosts, or "" for none.
type Pane struct {
	ID    string
	Agent string
}

// Panes lists the panes of one workspace, in Herdr's order.
func Panes(ctx context.Context, dir, workspace string) ([]Pane, error) {
	res, err := call(ctx, dir, "pane", "list", "--workspace", workspace)
	if err != nil {
		return nil, err
	}

	raw, _ := res["panes"].([]any)

	list := make([]Pane, 0, len(raw))

	for _, item := range raw {
		if obj, ok := item.(map[string]any); ok {
			list = append(list, Pane{ID: field(obj, "pane_id"), Agent: field(obj, "agent")})
		}
	}

	return list, nil
}

// A Running is one agent `agent list` reports: its name when f10 or the
// user named it, else "", and the pane it runs in.
type Running struct {
	Name      string
	Kind      string
	Status    string
	Pane      string
	Workspace string
}

// Agents lists every agent the session runs.
func Agents(ctx context.Context, dir string) ([]Running, error) {
	res, err := call(ctx, dir, "agent", "list")
	if err != nil {
		return nil, err
	}

	raw, _ := res["agents"].([]any)

	list := make([]Running, 0, len(raw))

	for _, item := range raw {
		if obj, ok := item.(map[string]any); ok {
			list = append(list, Running{
				Name:      field(obj, "name"),
				Kind:      field(obj, "agent"),
				Status:    field(obj, "agent_status"),
				Pane:      field(obj, "pane_id"),
				Workspace: field(obj, "workspace_id"),
			})
		}
	}

	return list, nil
}

// FocusWorkspace brings the workspace to the front.
func FocusWorkspace(ctx context.Context, dir, id string) error {
	_, err := call(ctx, dir, "workspace", "focus", id)

	return err
}

// CloseWorkspace closes the workspace, its tabs and panes, and whatever
// agent ran in them.
func CloseWorkspace(ctx context.Context, dir, id string) error {
	_, err := call(ctx, dir, "workspace", "close", id)

	return err
}

// A PluginPane says where a plugin pane opens. With Target set it opens as
// a split beside that pane, on Direction's side ("right" or "down"),
// otherwise in the placement the plugin's manifest gives it.
type PluginPane struct {
	Plugin, Entrypoint string
	Target, Direction  string
	Env                []string // KEY=VALUE for the pane's command
}

// OpenPluginPane opens a plugin's pane with its working directory at cwd
// and returns the new pane's id. A refusal comes back as the error.
func OpenPluginPane(ctx context.Context, cwd string, p PluginPane) (string, error) {
	args := []string{"plugin", "pane", "open", "--plugin", p.Plugin, "--entrypoint", p.Entrypoint, "--cwd", cwd}
	if p.Target != "" {
		args = append(
			args,
			"--placement",
			"split",
			"--target-pane",
			p.Target,
			"--direction",
			cmp.Or(p.Direction, "right"),
		)
	}

	for _, kv := range p.Env {
		args = append(args, "--env", kv)
	}

	res, err := call(ctx, cwd, args...)
	if err != nil {
		return "", err
	}

	return field(res, "plugin_pane", "pane", "pane_id"), nil
}

// ResizePane moves the border of the split nearest pane toward direction.
// The amount is a share of the split, and Herdr caps it at 0.5.
func ResizePane(ctx context.Context, dir, pane, direction string, amount float64) error {
	_, err := call(ctx, dir, "pane", "resize", "--pane", pane, "--direction", direction,
		"--amount", strconv.FormatFloat(amount, 'f', -1, 64))

	return err
}

// PaneExists reports whether Herdr still has the pane. Any answer but
// pane_not_found is an error, so a Herdr that stopped answering never
// reads as a closed pane.
func PaneExists(ctx context.Context, dir, pane string) (bool, error) {
	_, err := call(ctx, dir, "pane", "get", pane)
	if IsCode(err, CodePaneNotFound) {
		return false, nil
	}

	return err == nil, err
}

// call runs one herdr command and returns its `result` object. A failure
// is JSON on stderr; its code and message are what the user needs.
func call(ctx context.Context, dir string, args ...string) (map[string]any, error) {
	res, err := shell.Capture(ctx, dir, "herdr", args...)
	if err != nil {
		return nil, fmt.Errorf("running herdr %s: %w", args[0], err)
	}

	what := "herdr " + strings.Join(args[:min(2, len(args))], " ")

	if res.Code != 0 {
		if he := failure(what, res.Stderr); he != nil {
			return nil, he
		}

		return nil, fmt.Errorf("%s: %s", what, cmp.Or(res.Stderr, fmt.Sprintf("exit %d", res.Code)))
	}

	var env struct {
		Result map[string]any `json:"result"`
	}

	if err := json.Unmarshal([]byte(res.Stdout), &env); err != nil {
		return nil, fmt.Errorf("parsing %s output: %w", what, err)
	}

	return env.Result, nil
}

// failure reads herdr's error envelope, or returns nil when stderr is not one.
func failure(op, stderr string) *Error {
	var env struct {
		Error struct {
			Code    string `json:"code"`
			Message string `json:"message"`
		} `json:"error"`
	}

	// stderr that is not JSON is not herdr's envelope: the caller quotes it raw
	_ = json.Unmarshal([]byte(stderr), &env)

	if env.Error.Message == "" {
		return nil
	}

	return &Error{Op: op, Code: env.Error.Code, Message: env.Error.Message}
}

// field walks a nested object and returns the string at the path, or "".
func field(obj map[string]any, path ...string) string {
	var cur any = obj

	for _, key := range path {
		m, ok := cur.(map[string]any)
		if !ok {
			return ""
		}

		cur = m[key]
	}

	s, _ := cur.(string)

	return s
}
