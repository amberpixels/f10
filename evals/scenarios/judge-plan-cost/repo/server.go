package main

import (
	"encoding/json"
	"io"
	"net/http"
	"strconv"
)

type server struct {
	st *store
}

func (s *server) routes() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /note", s.saveNote)
	mux.HandleFunc("DELETE /note", s.removeNote)
	mux.HandleFunc("POST /sync", s.sync)

	return mux
}

func (s *server) saveNote(w http.ResponseWriter, r *http.Request) {
	folder := r.URL.Query().Get("folder")
	if folder == "" {
		http.Error(w, "no folder", http.StatusBadRequest)

		return
	}

	body, err := io.ReadAll(io.LimitReader(r.Body, 1<<20))
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)

		return
	}

	s.st.save(folder, string(body))
	w.WriteHeader(http.StatusCreated)
}

func (s *server) removeNote(w http.ResponseWriter, r *http.Request) {
	i, err := strconv.Atoi(r.URL.Query().Get("index"))
	if err != nil || !s.st.remove(r.URL.Query().Get("folder"), i) {
		http.NotFound(w, r)

		return
	}

	w.WriteHeader(http.StatusNoContent)
}

// sync takes the counts a mirror saw last and answers the folders it must re-pull.
func (s *server) sync(w http.ResponseWriter, r *http.Request) {
	var seen map[string]int
	if err := json.NewDecoder(r.Body).Decode(&seen); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)

		return
	}

	_ = json.NewEncoder(w).Encode(s.st.changed(seen))
}
