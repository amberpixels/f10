package drivestore

import "github.com/amberpixels/f10/cli/internal/ui"

// An AskedBack is what asking a running batch for a task came to.
type AskedBack int

const (
	// NotHalted: the task's row has not ended halted, so nothing was written.
	NotHalted AskedBack = iota
	// TakenBack: the row ended on a halt of its own and now carries the request.
	TakenBack
	// HaltedOnBase: the row ended because its base halted, so only resuming
	// that base brings it back, and nothing was written.
	HaltedOnBase
)

// Halt reads a row's standing as a resume sees it, with the base that ended
// it for HaltedOnBase. TakenBack here means the row can be taken back.
func (t *Task) Halt() (AskedBack, string) {
	switch out := t.Outcome; {
	case out == nil || out.Code != ui.ExitHalted:
		return NotHalted, ""
	case out.Base != "":
		return HaltedOnBase, out.Base
	}

	return TakenBack, ""
}

// AskBack asks the batch running record n to take back the halted task one
// of names means, and is the only writer of that request. The batch reads it
// at its next tick. For HaltedOnBase it also returns the base.
func AskBack(root string, n int, names []string) (AskedBack, string, error) {
	var (
		res  AskedBack
		base string
	)

	_, err := Update(root, n, func(rec *Record) {
		for _, id := range names {
			i := HolderOf(rec.Tasks, id)
			if i < 0 {
				continue
			}

			if res, base = rec.Tasks[i].Halt(); res == TakenBack {
				rec.Tasks[i].Resume = true
			}

			return
		}
	})

	return res, base, err
}
