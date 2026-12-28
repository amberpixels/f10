package main

import (
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
)

type server struct {
	dir string
}

func (s *server) routes() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /health", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	})
	mux.HandleFunc("GET /notes", s.list)
	mux.HandleFunc("GET /search", s.search)

	return mux
}

// list answers with every note's name.
func (s *server) list(w http.ResponseWriter, _ *http.Request) {
	names, err := s.names()
	if err != nil {
		http.Error(w, "the notes cannot be read", http.StatusInternalServerError)

		return
	}

	writeLines(w, names)
}

// search answers with the names of the notes whose text holds q.
func (s *server) search(w http.ResponseWriter, r *http.Request) {
	names, err := s.names()
	if err != nil {
		http.Error(w, "the notes cannot be read", http.StatusInternalServerError)

		return
	}

	var found []string

	for _, name := range names {
		body, err := os.ReadFile(filepath.Join(s.dir, name+".txt"))
		if err == nil && strings.Contains(string(body), r.URL.Query().Get("q")) {
			found = append(found, name)
		}
	}

	writeLines(w, found)
}

// names lists the stored notes, sorted.
func (s *server) names() ([]string, error) {
	entries, err := os.ReadDir(s.dir)
	if err != nil {
		return nil, err
	}

	var names []string

	for _, e := range entries {
		if name, ok := strings.CutSuffix(e.Name(), ".txt"); ok {
			names = append(names, name)
		}
	}

	return names, nil
}

// writeLines sends the items one per line.
func writeLines(w io.Writer, items []string) {
	for i := 1; i < len(items); i++ {
		fmt.Fprintln(w, items[i-1])
	}
}
