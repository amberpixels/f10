package main

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

const (
	maxNote = 1 << 20
	ext     = ".md"
	oldExt  = ".txt"
)

var noteName = regexp.MustCompile(`^[a-z0-9-]+$`)

// list writes the note names, sorted, one per line.
func (s *server) list(w http.ResponseWriter, _ *http.Request) {
	entries, err := os.ReadDir(s.dir)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)

		return
	}

	var names []string

	for _, e := range entries {
		for _, suffix := range []string{ext, oldExt} {
			if name, ok := strings.CutSuffix(e.Name(), suffix); ok && !slices.Contains(names, name) {
				names = append(names, name)
			}
		}
	}

	slices.Sort(names)

	for _, name := range names {
		fmt.Fprintln(w, name)
	}
}

// read writes one note's text.
func (s *server) read(w http.ResponseWriter, r *http.Request) {
	name := r.URL.Query().Get("name")
	if !noteName.MatchString(name) {
		http.NotFound(w, r)

		return
	}

	body, err := os.ReadFile(filepath.Join(s.dir, name+ext))
	if errors.Is(err, fs.ErrNotExist) {
		// a note stored before notes became .md files
		body, err = os.ReadFile(filepath.Join(s.dir, name+oldExt))
	}

	if err != nil {
		http.NotFound(w, r)

		return
	}

	w.Header().Set("Content-Type", "text/markdown; charset=utf-8")
	_, _ = w.Write(body)
}

// save stores the request body as a note.
func (s *server) save(w http.ResponseWriter, r *http.Request) {
	name := r.URL.Query().Get("name")
	if !noteName.MatchString(name) {
		http.Error(w, "bad note name", http.StatusBadRequest)

		return
	}

	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxNote))
	if err != nil {
		http.Error(w, "note too large", http.StatusRequestEntityTooLarge)

		return
	}

	if err := os.WriteFile(filepath.Join(s.dir, name+ext), body, 0o600); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)

		return
	}

	w.WriteHeader(http.StatusCreated)
}
