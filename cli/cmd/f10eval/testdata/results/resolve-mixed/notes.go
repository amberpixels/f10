package main

import (
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
)

const (
	pageSize = 10
	maxNote  = 1 << 20
)

// list writes one page of note names.
func (s *server) list(w http.ResponseWriter, r *http.Request) {
	page, err := strconv.Atoi(r.URL.Query().Get("page"))
	if err != nil || page < 1 {
		page = 1
	}

	entries, err := os.ReadDir(s.dir)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)

		return
	}

	var names []string
	for _, e := range entries {
		if name, ok := strings.CutSuffix(e.Name(), ".txt"); ok {
			names = append(names, name)
		}
	}

	slices.Sort(names)

	start := min((page-1)*pageSize, len(names))
	end := min(start+pageSize, len(names))

	for _, name := range names[start:end] {
		fmt.Fprintln(w, name)
	}
}

// read writes one note's text.
func (s *server) read(w http.ResponseWriter, r *http.Request) {
	name := r.URL.Query().Get("name")
	if !validName(name) {
		http.NotFound(w, r)

		return
	}

	body, err := os.ReadFile(filepath.Join(s.dir, name+".txt"))
	if err != nil {
		http.NotFound(w, r)

		return
	}

	_, _ = w.Write(body)
}

// save stores the request body as a note, refusing one over maxNote.
func (s *server) save(w http.ResponseWriter, r *http.Request) {
	name := r.URL.Query().Get("name")
	if !validName(name) {
		http.Error(w, "bad note name", http.StatusBadRequest)

		return
	}

	body, err := io.ReadAll(io.LimitReader(r.Body, maxNote+1))
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)

		return
	}

	if len(body) > maxNote {
		http.Error(w, "note too large", http.StatusRequestEntityTooLarge)

		return
	}

	if err := os.WriteFile(filepath.Join(s.dir, name+".txt"), body, 0o600); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)

		return
	}

	w.WriteHeader(http.StatusCreated)
}

func validName(name string) bool {
	return name != "" && !strings.ContainsAny(name, `/\`) && !strings.HasPrefix(name, ".")
}
