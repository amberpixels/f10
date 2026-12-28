package deliver

import (
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"time"

	"github.com/amberpixels/f10/cli/internal/asknotify"
)

// state is deliveries.json. It holds where the router is in each ledger and
// what waits. What went out is kept a week, so a ledger read again sends
// nothing twice.
type state struct {
	// Cursors are where the router is in each edition's ledger, by path. It
	// is nil before the first pass.
	Cursors   map[string]string    `json:"cursors"`
	Pending   []Delivery           `json:"pending,omitempty"`
	Delivered map[string]time.Time `json:"delivered,omitempty"`
	// Notify are the notifications read and not yet sent
	Notify []asknotify.Event `json:"notify,omitempty"`
	// HaltTold is when a batch's halt last notified, by root and number, so
	// its halted end does not notify again
	HaltTold map[string]time.Time `json:"halt_told,omitempty"`
}

// Path is the router's state file in the daemon dir.
func Path(dir string) string { return filepath.Join(dir, "deliveries.json") }

func load(dir string) (state, error) {
	st := state{Delivered: map[string]time.Time{}, HaltTold: map[string]time.Time{}}

	raw, err := os.ReadFile(Path(dir))
	if errors.Is(err, fs.ErrNotExist) {
		return st, nil
	}

	if err != nil {
		return st, err
	}

	if err := json.Unmarshal(raw, &st); err != nil {
		return state{Delivered: map[string]time.Time{}, HaltTold: map[string]time.Time{}}, err
	}

	if st.Delivered == nil {
		st.Delivered = map[string]time.Time{}
	}

	if st.HaltTold == nil {
		st.HaltTold = map[string]time.Time{}
	}

	return st, nil
}

// save writes through a rename, so a daemon killed mid-write leaves the old
// state whole.
func save(dir string, st state) error {
	raw, err := json.MarshalIndent(st, "", "  ")
	if err != nil {
		return err
	}

	tmp, err := os.CreateTemp(dir, "deliveries-*.json")
	if err != nil {
		return err
	}

	if _, err := tmp.Write(raw); err != nil {
		_ = tmp.Close()
		_ = os.Remove(tmp.Name())

		return err
	}

	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmp.Name())

		return err
	}

	return os.Rename(tmp.Name(), Path(dir))
}

func (st *state) has(event string) bool {
	return slices.ContainsFunc(st.Pending, func(d Delivery) bool { return d.Event == event })
}

func (st *state) drop(event string) {
	st.Pending = slices.DeleteFunc(st.Pending, func(d Delivery) bool { return d.Event == event })
}

// replace keeps d's latest counts, or puts it back when a pass dropped it.
func (st *state) replace(d Delivery) {
	for i := range st.Pending {
		if st.Pending[i].Event == d.Event {
			st.Pending[i] = d

			return
		}
	}

	st.Pending = append(st.Pending, d)
}

func (st *state) prune(now time.Time) {
	for id, at := range st.Delivered {
		if now.Sub(at) > keepDelivered {
			delete(st.Delivered, id)
		}
	}

	for key, at := range st.HaltTold {
		if now.Sub(at) > keepDelivered {
			delete(st.HaltTold, key)
		}
	}
}
