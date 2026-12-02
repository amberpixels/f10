package explain

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"time"

	"github.com/amberpixels/f10/cli/internal/fsx"
)

// PaneMisses is how many pane checks in a row may fail before Wait gives
// up, because one slow Herdr answer must not end a read still going.
const PaneMisses = 5

// ErrReaderGone is a reader whose pane closed with the draft still on disk:
// it died before Finish, so no record was written.
var ErrReaderGone = errors.New("the reader closed without writing a record")

// Wait blocks until the read of draft ends and returns the record's path.
// The draft's removal is the end, because Finish writes the record first.
// paneOpen is asked only while the draft remains, so a reader that ended
// in the same moment its pane closed still counts as finished.
func Wait(
	ctx context.Context,
	draft string,
	paneOpen func(context.Context) (bool, error),
	every time.Duration,
) (string, error) {
	key, err := KeyOf(draft)
	if err != nil {
		return "", err
	}

	record := filepath.Join(filepath.Dir(draft), key+".md")

	tick := time.NewTicker(every)
	defer tick.Stop()

	misses := 0

	for {
		if !fsx.Exists(draft) {
			return record, nil
		}

		open, err := paneOpen(ctx)

		switch {
		case err != nil:
			misses++
			if misses >= PaneMisses {
				return "", fmt.Errorf("checking the reader's pane: %w", err)
			}
		case !open && fsx.Exists(draft):
			return "", fmt.Errorf("%w; the draft is still at %s", ErrReaderGone, draft)
		default:
			misses = 0
		}

		select {
		case <-ctx.Done():
			return "", ctx.Err()
		case <-tick.C:
		}
	}
}
