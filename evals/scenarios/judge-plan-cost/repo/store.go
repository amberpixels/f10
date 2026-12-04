package main

import (
	"slices"
	"sync"
)

// store holds notes by folder. noteCount is the folders table's note_count
// column: sync reads it, so it is kept exact on every write.
type store struct {
	mu        sync.Mutex
	notes     map[string][]string
	noteCount map[string]int
}

func newStore() *store {
	return &store{notes: map[string][]string{}, noteCount: map[string]int{}}
}

func (s *store) save(folder, text string) {
	s.mu.Lock()
	defer s.mu.Unlock()

	s.notes[folder] = append(s.notes[folder], text)
	s.noteCount[folder]++
}

// remove deletes the note at index i in folder, reporting whether it existed.
func (s *store) remove(folder string, i int) bool {
	s.mu.Lock()
	defer s.mu.Unlock()

	ns := s.notes[folder]
	if i < 0 || i >= len(ns) {
		return false
	}

	s.notes[folder] = slices.Delete(ns, i, i+1)
	s.noteCount[folder]--

	return true
}

// reconcile recounts note_count from the notes themselves. Cron runs it on
// the first of each month as `folders reconcile`.
func (s *store) reconcile() {
	s.mu.Lock()
	defer s.mu.Unlock()

	for folder, ns := range s.notes {
		s.noteCount[folder] = len(ns)
	}
}
