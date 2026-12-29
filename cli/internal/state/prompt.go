package state

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/amberpixels/f10/cli/internal/fsx"
)

const promptExt = ".prompted"

// PromptedPath is the mark a session's last prompt leaves: which checkout and
// when, so a drive can tell a turn that ran between two looks from one never
// taken.
func PromptedPath(dir, session string) string {
	return filepath.Join(dir, unsafe.ReplaceAllString(session, "_")+promptExt)
}

// A Prompt is one session's mark: the checkout root and the prompt's time.
// ID is Claude Code's id for the prompt, "" from a version that sends none.
type Prompt struct {
	Session string
	Root    string
	At      time.Time
	ID      string
}

// MarkPrompt writes session's mark. It never touches the run file, so a
// session f10 does not run leaves no run behind.
func MarkPrompt(dir, session, root, id string, at time.Time) error {
	if dir == "" || session == "" {
		return nil
	}

	if err := os.MkdirAll(dir, 0o750); err != nil {
		return fmt.Errorf("state: %w", err)
	}

	body := "root " + oneLine(root) + "\nat " + strconv.FormatInt(at.UnixMilli(), 10) + "\n"
	if id != "" {
		body += "id " + oneLine(id) + "\n"
	}

	if err := fsx.WriteFile(PromptedPath(dir, session), []byte(body), 0o600); err != nil {
		return fmt.Errorf("state: %w", err)
	}

	return nil
}

// SessionPrompt is the mark session itself left last, false for none.
func SessionPrompt(dir, session string) (Prompt, bool) {
	return readPrompt(PromptedPath(dir, session))
}

// LastPrompt is the newest mark any session left in root, false for none.
func LastPrompt(dir, root string) (Prompt, bool) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return Prompt{}, false
	}

	var last Prompt

	found := false

	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), promptExt) {
			continue
		}

		p, ok := readPrompt(filepath.Join(dir, e.Name()))
		if ok && p.Root == root && (!found || p.At.After(last.At)) {
			last, found = p, true
		}
	}

	return last, found
}

func readPrompt(path string) (Prompt, bool) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return Prompt{}, false
	}

	p := Prompt{Session: strings.TrimSuffix(filepath.Base(path), promptExt)}

	for line := range strings.SplitSeq(string(raw), "\n") {
		key, value, _ := strings.Cut(line, " ")

		switch key {
		case "root":
			p.Root = value
		case "id":
			p.ID = value
		case "at":
			if ms, err := strconv.ParseInt(value, 10, 64); err == nil {
				p.At = time.UnixMilli(ms)
			}
		}
	}

	return p, p.Root != "" && !p.At.IsZero()
}

// FileRoot is the checkout a per-session file is about, an open wait taking
// its session's; "" for any other file, or a session with neither.
func FileRoot(dir, name string) string {
	path := filepath.Join(dir, name)

	switch {
	case strings.HasSuffix(name, promptExt):
		p, _ := readPrompt(path)

		return p.Root
	case strings.HasSuffix(name, fileExt):
		if r, err := Load(path); err == nil {
			return r.Root
		}
	case strings.HasSuffix(name, waitExt):
		session := strings.TrimSuffix(name, waitExt)
		if p, ok := readPrompt(filepath.Join(dir, session+promptExt)); ok {
			return p.Root
		}

		if r, err := Load(filepath.Join(dir, session+fileExt)); err == nil {
			return r.Root
		}
	}

	return ""
}
