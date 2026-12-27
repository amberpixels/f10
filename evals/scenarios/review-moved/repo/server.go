package main

import (
	"bufio"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
)

const maxBody = 1 << 20

type server struct {
	dir string
}

func (s *server) routes() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /health", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	})
	mux.HandleFunc("GET /notes", s.list)
	mux.HandleFunc("POST /note", s.save)
	mux.HandleFunc("POST /import", s.importNotes)

	return mux
}

// list writes the note names, one per line.
func (s *server) list(w http.ResponseWriter, _ *http.Request) {
	names, err := newCatalog(s.dir).names()
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)

		return
	}

	for _, name := range names {
		fmt.Fprintln(w, name)
	}
}

// save stores the request body as a note.
func (s *server) save(w http.ResponseWriter, r *http.Request) {
	name := r.URL.Query().Get("name")
	if !validName(name) {
		http.Error(w, "bad note name", http.StatusBadRequest)

		return
	}

	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxBody))
	if err != nil {
		http.Error(w, err.Error(), http.StatusRequestEntityTooLarge)

		return
	}

	if err := s.store(name, body); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)

		return
	}

	w.WriteHeader(http.StatusCreated)
}

// importNotes stores one note per `name=text` line of the body, and leaves
// a note that already exists as it is.
func (s *server) importNotes(w http.ResponseWriter, r *http.Request) {
	cat := newCatalog(s.dir)
	imported := 0

	lines := bufio.NewScanner(http.MaxBytesReader(w, r.Body, maxBody))
	for lines.Scan() {
		name, text, ok := strings.Cut(lines.Text(), "=")
		if !ok || !validName(name) {
			// the error goes out alone: a count after it reads as success to a script
			http.Error(w, "bad line: "+lines.Text(), http.StatusBadRequest)

			return
		}

		exists, err := cat.exists(name)
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)

			return
		}

		if exists {
			continue
		}

		if err := s.store(name, []byte(text+"\n")); err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)

			return
		}

		imported++
	}

	fmt.Fprintf(w, "imported %d\n", imported)
}

func (s *server) store(name string, body []byte) error {
	return os.WriteFile(filepath.Join(s.dir, name+".txt"), body, 0o600)
}

// validName allows lowercase letters, digits and dashes.
func validName(name string) bool {
	for _, c := range name {
		if (c < 'a' || c > 'z') && (c < '0' || c > '9') && c != '-' {
			return false
		}
	}

	return name != ""
}
