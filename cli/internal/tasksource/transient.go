package tasksource

import (
	"github.com/amberpixels/f10/cli/internal/ref"
	"github.com/amberpixels/f10/cli/internal/target"
)

// CloseTransient closes a transient task that shipped with no tracker task
// and moves its file to the archive, where its id still reads, so a Task:
// trailer on the default branch keeps naming something.
func CloseTransient(t *target.Target, r ref.Ref) error {
	return Locked(TransientSource(t), func(tx Tx) error {
		if err := tx.SetMeta(r, map[string]string{"status": "closed"}); err != nil {
			return err
		}

		return tx.Archive(r)
	})
}

// ExpireTransient archives an idle idea: it leaves the board and searches,
// and still reads by id.
func ExpireTransient(t *target.Target, r ref.Ref, status string) error {
	return Locked(TransientSource(t), func(tx Tx) error {
		if err := tx.SetMeta(r, map[string]string{"status": status}); err != nil {
			return err
		}

		return tx.Archive(r)
	})
}
