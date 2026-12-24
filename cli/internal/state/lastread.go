package state

import (
	"encoding/json"
	"os"
	"path/filepath"
	"time"
)

// readExt holds the task the user last loaded to talk about. It is kept
// apart from the run, because a read starts no phase and must not rename
// the task a run is on.
const readExt = ".read"

type lastRead struct {
	Task string    `json:"task"`
	At   time.Time `json:"at"`
}

// readPath is where a session's last read task is kept.
func readPath(dir, session string) string {
	return filepath.Join(dir, unsafe.ReplaceAllString(session, "_")+readExt)
}

// MarkRead records task as the one the session last loaded.
func MarkRead(dir, session, task string, now time.Time) error {
	if dir == "" || session == "" || task == "" {
		return nil
	}

	b, err := json.Marshal(lastRead{Task: task, At: now})
	if err != nil {
		return err
	}

	if err := os.MkdirAll(dir, 0o750); err != nil {
		return err
	}

	return os.WriteFile(readPath(dir, session), b, 0o600)
}

// SkillRead records the task a read skill's own read printed: the first one
// after the skill started, while it is the session's latest. A related task
// read later in the chat is the model's choice, not the user's.
func SkillRead(dir, session, task string, now time.Time) error {
	a, ok := latestArgs(dir, session)
	if !ok || !a.of("read") {
		return nil
	}

	if r, ok := loadRead(dir, session); ok && !r.At.Before(a.At) {
		return nil
	}

	return MarkRead(dir, session, task, now)
}

// LastRead is the task the session last loaded, "" for none.
func LastRead(dir, session string) string {
	r, _ := loadRead(dir, session)

	return r.Task
}

// ForgetRead drops the record: a run that starts has a newer task.
func ForgetRead(dir, session string) {
	if dir != "" && session != "" {
		_ = os.Remove(readPath(dir, session))
	}
}

func loadRead(dir, session string) (lastRead, bool) {
	var r lastRead

	if dir == "" || session == "" {
		return r, false
	}

	b, err := os.ReadFile(readPath(dir, session))
	if err != nil || json.Unmarshal(b, &r) != nil {
		return lastRead{}, false
	}

	return r, true
}
