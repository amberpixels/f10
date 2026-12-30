package explainrun

import (
	"context"
	"errors"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"

	"github.com/amberpixels/f10/cli/internal/agentctl"
	"github.com/amberpixels/f10/cli/internal/daemon"
	"github.com/amberpixels/f10/cli/internal/explain"
	"github.com/amberpixels/f10/cli/internal/shell"
)

// readTools are the only tools a run has.
const readTools = "Read,Grep,Glob"

// hidden are the files a run may not open though its checkout holds them: a
// record is readable by devices that may not read the checkout.
var hidden = []string{
	".env*", "*.pem", "*.key", "*.p12", "*.pfx", "id_rsa*", "id_ed25519*", "id_ecdsa*",
	"credentials.json", ".netrc", ".npmrc", ".git/config",
}

// args is the confined run's command line. Each flag closes something:
//   - --restricted keeps the file tools inside the working directory and
//     inputs, through links too, and ignores the user's and the project's
//     settings with their hooks. A Claude Code without it refuses to start.
//   - --tools removes every other tool, and --allowedTools approves these.
//   - --strict-mcp-config and --disable-slash-commands drop MCP and skills.
//   - --permission-prompts none denies whatever would still ask.
//
// The prompt goes on stdin, since the tool flags are variadic. No text of the
// caller's is ever an argument.
func args(inputs, schema string, p agentctl.Profile) []string {
	deny := make([]string, len(hidden))
	for i, h := range hidden {
		deny[i] = "Read(**/" + h + ")"
	}

	out := []string{
		"-p", "--restricted", "--strict-mcp-config", "--disable-slash-commands",
		"--permission-prompts", "none", "--no-session-persistence",
		"--tools", readTools, "--allowedTools", readTools,
		"--disallowedTools", strings.Join(deny, ","),
		"--add-dir", inputs,
		"--json-schema", schema, "--output-format", "json",
	}

	return append(out, p.Args()...)
}

// keptClaudeEnv is what a run keeps of CLAUDE_*: who is signed in and through
// which provider. The rest belongs to the session the environment came from.
var keptClaudeEnv = []string{
	"CLAUDE_CONFIG_DIR", "CLAUDE_CODE_OAUTH_TOKEN",
	"CLAUDE_CODE_USE_BEDROCK", "CLAUDE_CODE_USE_VERTEX", "CLAUDE_CODE_USE_FOUNDRY",
}

// Env is environ as a run gets it: what a batch passes on, extra being the
// project's own batch_env. An API key is in neither unless the project names
// it, so one exported for something else never pays for an explain.
func Env(environ, extra []string) []string {
	return slices.DeleteFunc(daemon.DriveEnv(environ, extra), func(kv string) bool {
		key, _, _ := strings.Cut(kv, "=")

		return !slices.Contains(extra, key) && (strings.HasPrefix(key, "F10_") ||
			strings.HasPrefix(key, "CLAUDE_") && !slices.Contains(keptClaudeEnv, key))
	})
}

func envValue(env []string, key string) string {
	for _, kv := range env {
		if v, ok := strings.CutPrefix(kv, key+"="); ok {
			return v
		}
	}

	return ""
}

// lookClaude finds claude on env's PATH, since a daemon started at login has
// a shorter one of its own.
var lookClaude = func(env []string) (string, error) {
	for _, dir := range filepath.SplitList(envValue(env, "PATH")) {
		if dir == "" {
			continue
		}

		if p, err := exec.LookPath(filepath.Join(dir, "claude")); err == nil {
			return p, nil
		}
	}

	return shell.LookPath("claude")
}

// A call is one confined run.
type call struct {
	Dir, Inputs, Prompt, Schema string
	Profile                     agentctl.Profile
	Env                         []string
}

// The reasons a run failed that a person can do something about.
var (
	errNoClaude  = errors.New("claude was not found on this machine's PATH: install Claude Code")
	errOldClaude = errors.New(
		"this Claude Code cannot be confined to reading, so nothing ran: update it with claude update",
	)
	errSignedOut = errors.New("nobody is signed in to Claude Code on this machine: run claude there and sign in")
	errNoReply   = errors.New("claude's reply was not in the shape asked for: try again")
)

// ask runs c and reads the schema's reply into v.
func (c call) ask(ctx context.Context, v any) error {
	bin, err := lookClaude(c.Env)
	if err != nil {
		return errNoClaude
	}

	res, err := shell.CaptureGroup(
		shell.WithEnv(ctx, c.Env),
		c.Dir,
		c.Prompt,
		bin,
		args(c.Inputs, c.Schema, c.Profile)...)
	if ctx.Err() != nil {
		return ctx.Err()
	}

	if err != nil {
		return err
	}

	out, err := explain.ParseEnvelope(res.Stdout)

	refused, isRefusal := errors.AsType[*explain.RefusalError](err)

	switch {
	case isRefusal:
		return reasonOf(refused)
	case res.Code != 0 && strings.Contains(res.Stderr, "unknown option"):
		return errOldClaude
	case res.Code != 0:
		return errors.New("claude failed: " + firstLine(res.Stderr+"\n"+res.Stdout))
	case err != nil:
		return err
	case !out.Decode(v):
		return errNoReply
	}

	return nil
}

// reasonOf is a refusal in words that say what to do. A limit keeps Claude's
// own, which name when it resets.
func reasonOf(e *explain.RefusalError) error {
	if e.APIError == "no_credential" || e.APIStatus == 401 {
		return errSignedOut
	}

	if e.APIStatus == 429 {
		return errors.New("a usage limit was reached: " + e.Error())
	}

	return errors.New(e.Error())
}

func firstLine(s string) string {
	s, _, _ = strings.Cut(strings.TrimSpace(s), "\n")

	return s
}
