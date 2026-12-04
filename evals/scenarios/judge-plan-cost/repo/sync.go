package main

import "slices"

// changed lists the folders a mirror must re-pull: those whose note_count
// differs from the count the mirror saw at its last sync. A mirror polls
// it every few minutes, so a stale count hides a change until the count moves.
func (s *store) changed(seen map[string]int) []string {
	s.mu.Lock()
	defer s.mu.Unlock()

	var out []string

	for folder, n := range s.noteCount {
		if seen[folder] != n {
			out = append(out, folder)
		}
	}

	slices.Sort(out)

	return out
}
