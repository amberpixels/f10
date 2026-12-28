package asks

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/amberpixels/f10/cli/internal/fsx"
)

// A notice is a batch's end or a halt, shown on the status line. It is one
// file under the inbox, named <project hash>.<batch>.<kind>[.<task>], whose
// one line is the text. The status line globs the names and reads the first.
const (
	noticesDir = "notices"
	noticeDone = "done" // a batch that ended clean; the user's status read clears it
	noticeHalt = "halt" // a halted task or batch; it stays until the batch is taken up again
	// keepNotice bounds a notice nobody cleared
	keepNotice = 24 * time.Hour
)

// NoticesDir is where the notices of the inbox at dir live.
func NoticesDir(dir string) string { return filepath.Join(dir, noticesDir) }

func noticePrefix(root string, batch int) string {
	return ProjectHash(root) + "." + strconv.Itoa(batch) + "."
}

func writeNotice(dir, name, text string) error {
	if dir == "" {
		return nil
	}

	nd := NoticesDir(dir)
	if err := os.MkdirAll(nd, 0o700); err != nil {
		return err
	}

	return fsx.WriteFile(filepath.Join(nd, name), []byte(strings.TrimSpace(text)+"\n"), 0o600)
}

// NoticeHalt shows task's halt in batch of the project at root.
func NoticeHalt(dir, root string, batch int, task, text string) error {
	return writeNotice(dir, noticePrefix(root, batch)+noticeHalt+"."+strings.ToUpper(task), text)
}

// NoticeEnd shows a batch's end in place of that batch's halts, as a halt
// when it ended halted.
func NoticeEnd(dir, root string, batch int, halted bool, text string) error {
	ClearBatchNotices(dir, root, batch)

	kind := noticeDone
	if halted {
		kind = noticeHalt
	}

	return writeNotice(dir, noticePrefix(root, batch)+kind, text)
}

// ClearBatchNotices drops every notice of one batch, for a drive that takes
// the batch up again.
func ClearBatchNotices(dir, root string, batch int) {
	removeNotices(dir, noticePrefix(root, batch)+"*")
}

// ClearDoneNotices drops the clean ends of the project at root, once the
// user read its status. Halts stay.
func ClearDoneNotices(dir, root string) {
	removeNotices(dir, ProjectHash(root)+".*."+noticeDone)
}

func removeNotices(dir, pattern string) {
	if dir == "" {
		return
	}

	names, _ := filepath.Glob(filepath.Join(NoticesDir(dir), pattern))
	for _, name := range names {
		_ = os.Remove(name)
	}
}

// PruneNotices drops notices older than a day, which nobody cleared.
func PruneNotices(dir string, now time.Time) {
	entries, err := os.ReadDir(NoticesDir(dir))
	if err != nil {
		return
	}

	for _, e := range entries {
		if info, err := e.Info(); err == nil && now.Sub(info.ModTime()) > keepNotice {
			_ = os.Remove(filepath.Join(NoticesDir(dir), e.Name()))
		}
	}
}
