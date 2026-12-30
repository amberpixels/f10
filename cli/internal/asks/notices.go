package asks

import (
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/amberpixels/f10/cli/internal/fsx"
	"github.com/amberpixels/f10/cli/internal/ref"
)

// A notice is a batch's end or a halt, shown on the status line. It is one
// file under the inbox, named <project hash>.<batch>.<kind>[.<task>]. Its one
// line is the task ids joined with +, then a word. A line an older daemon
// wrote names one task and counts the rest as +N. The status line adds up
// every waiting file, so the line keeps that shape.
const (
	noticesDir = "notices"
	noticeDone = "done" // a batch that ended clean; the user's status read clears it
	noticeHalt = "halt" // a halted task or batch; it stays until the task or the batch runs again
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

// NoticeEnd shows a batch's end. A clean end replaces the batch's notices.
// A halted one is a halt of its own only when no task's halt already shows,
// so a halt is never counted twice.
func NoticeEnd(dir, root string, batch int, halted bool, text string) error {
	if !halted {
		ClearBatchNotices(dir, root, batch)

		return writeNotice(dir, noticePrefix(root, batch)+noticeDone, text)
	}

	if dir == "" {
		return nil
	}

	shown, _ := filepath.Glob(filepath.Join(NoticesDir(dir), noticePrefix(root, batch)+noticeHalt+".*"))
	if len(shown) > 0 {
		return nil
	}

	return writeNotice(dir, noticePrefix(root, batch)+noticeHalt, text)
}

// ClearBatchNotices drops every notice of one batch.
func ClearBatchNotices(dir, root string, batch int) {
	removeNotices(dir, noticePrefix(root, batch)+"*")
}

// ClearEndNotices drops a batch's end, for a drive that takes the batch up
// again. Its tasks' halts stay, because a resume may leave them halted.
func ClearEndNotices(dir, root string, batch int) {
	removeNotices(dir, noticePrefix(root, batch)+noticeDone)
	removeNotices(dir, noticePrefix(root, batch)+noticeHalt)
}

// ClearTaskNotice drops task's halt, once the batch runs the task again.
func ClearTaskNotice(dir, root string, batch int, task string) {
	removeNotices(dir, noticePrefix(root, batch)+noticeHalt+"."+strings.ToUpper(task))
}

// ClearTaskHalts drops the halts of a task, a bundle by its members, in every
// batch of the project at root: the task runs again or is finished, so the
// user has nothing left to act on. A halted batch's end keeps its other tasks.
func ClearTaskHalts(dir, root string, members ...string) {
	if dir == "" {
		return
	}

	for _, id := range members {
		removeNotices(dir, ProjectHash(root)+".*."+noticeHalt+"."+strings.ToUpper(id))
	}

	ends, _ := filepath.Glob(filepath.Join(NoticesDir(dir), ProjectHash(root)+".*."+noticeHalt))
	for _, name := range ends {
		text, err := os.ReadFile(name)
		if err != nil {
			continue
		}

		ids, word, _ := strings.Cut(strings.TrimSpace(string(text)), " ")
		all := strings.Split(ids, ref.Separator)
		left := slices.DeleteFunc(slices.Clone(all), func(row string) bool {
			id, _ := ref.SplitSuffix(row)

			return slices.ContainsFunc(members, func(m string) bool { return strings.EqualFold(m, id) })
		})

		switch {
		case len(left) == len(all):
		case len(left) == 0:
			_ = os.Remove(name)
		default:
			_ = writeNotice(dir, filepath.Base(name), strings.Join(left, ref.Separator)+" "+word)
		}
	}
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
