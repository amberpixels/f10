package state

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/amberpixels/f10/cli/internal/edition"
)

// argsExt holds the arguments a skill was invoked with, written by the hook
// before the skill expands. A skill's `!` line cannot take $ARGUMENTS, because
// Claude Code pastes it into the shell as text, and `&&` in a chain would run.
const argsExt = ".args"

// argsFresh bounds how old a hand-over may be and still belong to this load.
const argsFresh = 10 * time.Minute

type skillArgs struct {
	Skill string    `json:"skill"`
	Args  string    `json:"args"`
	At    time.Time `json:"at"`
}

// ArgsPath is where the hook leaves a session's latest skill arguments.
func ArgsPath(dir, session string) string {
	return filepath.Join(dir, unsafe.ReplaceAllString(session, "_")+argsExt)
}

// WriteArgs records the arguments the session's skill was invoked with.
func WriteArgs(dir, session, skill, args string, now time.Time) error {
	if dir == "" || session == "" || skill == "" {
		return nil
	}

	b, err := json.Marshal(skillArgs{Skill: skill, Args: args, At: now})
	if err != nil {
		return err
	}

	if err := os.MkdirAll(dir, 0o750); err != nil {
		return err
	}

	return os.WriteFile(ArgsPath(dir, session), b, 0o600)
}

// ReadArgs is the arguments recorded for skill, when the latest hand-over
// names it and is fresh. `f10:plan` and `plan` name the same skill, under
// the edition's prefix.
func ReadArgs(dir, session, skill string, now time.Time) (string, bool) {
	a, ok := latestArgs(dir, session)
	if !ok || !a.of(skill) || now.Sub(a.At) > argsFresh {
		return "", false
	}

	return a.Args, true
}

// latestArgs is the session's latest hand-over, however old.
func latestArgs(dir, session string) (skillArgs, bool) {
	var a skillArgs

	if dir == "" || session == "" {
		return a, false
	}

	b, err := os.ReadFile(ArgsPath(dir, session))
	if err != nil || json.Unmarshal(b, &a) != nil {
		return a, false
	}

	return a, true
}

func (a skillArgs) of(skill string) bool {
	prefix := edition.Process().Prefix()

	return strings.TrimPrefix(a.Skill, prefix) == strings.TrimPrefix(skill, prefix)
}
