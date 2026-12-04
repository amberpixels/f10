package lab

import (
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"net/http"
	"strings"
	"sync"
)

// searchLimit caps a search's matches, so a common word answers fast.
const searchLimit = 500

// Handler serves src under /api/ as JSON, for the lab UI. A file's path
// rides in the query, so any path reaches Content as the tree spells it.
func Handler(src Source) http.Handler {
	h := &handler{src: src, files: map[string][]File{}, steps: map[string]Timeline{}, pairs: map[[2]string]pair{}}
	mux := http.NewServeMux()

	mux.HandleFunc("GET /api/runs", func(w http.ResponseWriter, r *http.Request) {
		runs, err := src.Runs(r.Context())
		reply(w, runs, err)
	})

	mux.HandleFunc("GET /api/compare", h.compare)

	mux.HandleFunc("GET /api/runs/{run}", h.withRun(func(w http.ResponseWriter, r *http.Request, run Run) {
		inputs, err := run.Inputs(r.Context())
		reply(w, struct {
			RunInfo

			Inputs []Input `json:"inputs"`
		}{run.Info(), inputs}, err)
	}))

	mux.HandleFunc("GET /api/runs/{run}/files", h.withRun(func(w http.ResponseWriter, r *http.Request, run Run) {
		files, err := h.filesOf(r, run)
		reply(w, files, err)
	}))

	mux.HandleFunc("GET /api/runs/{run}/content", h.withRun(func(w http.ResponseWriter, r *http.Request, run Run) {
		side := Side(r.URL.Query().Get("side"))
		if side != Before && side != After {
			http.Error(w, "side is before or after", http.StatusBadRequest)

			return
		}

		// Content's root refuses an escape too. This check makes it a 400
		// rather than a 500
		p := r.URL.Query().Get("path")
		if !fs.ValidPath(p) || p == "." {
			http.Error(w, "path is a slash path inside the tree", http.StatusBadRequest)

			return
		}

		body, err := run.Content(r.Context(), side, p)
		raw(w, "application/octet-stream", body, err)
	}))

	mux.HandleFunc("GET /api/runs/{run}/search", h.withRun(func(w http.ResponseWriter, r *http.Request, run Run) {
		q := r.URL.Query().Get("q")
		if strings.TrimSpace(q) == "" {
			http.Error(w, "q is the text to find", http.StatusBadRequest)

			return
		}

		var (
			found Matches
			err   error
		)

		if own, ok := run.(searcher); ok {
			found, err = own.Search(r.Context(), q, searchLimit)
		} else {
			found, err = Search(r.Context(), h.cached(r, run), q, searchLimit)
		}
		reply(w, found, err)
	}))

	mux.HandleFunc("GET /api/runs/{run}/transcript", h.withRun(func(w http.ResponseWriter, r *http.Request, run Run) {
		events, err := run.Transcript(r.Context())
		reply(w, events, err)
	}))

	mux.HandleFunc("GET /api/runs/{run}/steps", h.withRun(func(w http.ResponseWriter, r *http.Request, run Run) {
		t, err := h.stepsOf(r, run)
		reply(w, t, err)
	}))

	mux.HandleFunc("GET /api/runs/{run}/diff", h.withRun(func(w http.ResponseWriter, r *http.Request, run Run) {
		body, err := run.Diff(r.Context())
		raw(w, "text/plain; charset=utf-8", body, err)
	}))

	return mux
}

// A liveRun reads a tree that may change while lab serves it, such as a
// worktree an agent is still working in, so its file list and timeline are
// never cached.
type liveRun interface {
	Live() bool
}

// A searcher is a run that searches its after tree faster than reading it
// file by file.
type searcher interface {
	Search(ctx context.Context, query string, limit int) (Matches, error)
}

// handler keeps each run's file list and timeline, and each pair's
// comparison, once read, because the UI asks for them on each view. A list
// compares every same-sized file of both trees, a timeline replays every
// write, and a comparison reads both before trees.
type handler struct {
	src   Source
	mu    sync.Mutex
	files map[string][]File
	steps map[string]Timeline
	pairs map[[2]string]pair
}

// compare answers /api/compare?a=<run>&b=<run>: two runs of one before tree,
// path by path, or a 409 saying why they cannot be compared.
func (h *handler) compare(w http.ResponseWriter, r *http.Request) {
	ids := [2]string{r.URL.Query().Get("a"), r.URL.Query().Get("b")}
	if ids[0] == "" || ids[1] == "" || ids[0] == ids[1] {
		http.Error(w, "a and b are two different runs", http.StatusBadRequest)

		return
	}

	// a pair is cached in id order, refusals included, because the before
	// check reads both trees whichever run the user picked first. A pair
	// with a live run is never cached, as its file list is not
	key, swapped := ids, ids[0] > ids[1]
	if swapped {
		key = [2]string{ids[1], ids[0]}
	}

	h.mu.Lock()
	p, ok := h.pairs[key]
	h.mu.Unlock()

	if !ok {
		var runs [2]Run

		for i, id := range key {
			run, err := h.src.Open(r.Context(), id)
			if err != nil {
				fail(w, err)

				return
			}

			runs[i] = h.cached(r, run)
		}

		p.c, p.err = Compare(r.Context(), runs[0], runs[1])
		if p.err != nil && !errors.Is(p.err, ErrNotComparable) {
			fail(w, p.err)

			return
		}

		if !isLive(runs[0]) && !isLive(runs[1]) {
			h.mu.Lock()
			h.pairs[key] = p
			h.mu.Unlock()
		}
	}

	if swapped {
		p.c = p.c.Swapped()
	}

	reply(w, p.c, p.err)
}

// isLive reports a run whose trees may change while lab serves it.
func isLive(run Run) bool {
	if c, ok := run.(cachedRun); ok {
		run = c.Run
	}

	l, ok := run.(liveRun)

	return ok && l.Live()
}

// pair is one comparison as computed, or the reason the two runs were refused.
type pair struct {
	c   Comparison
	err error
}

func (h *handler) stepsOf(r *http.Request, run Run) (Timeline, error) {
	if l, ok := run.(liveRun); ok && l.Live() {
		return Steps(r.Context(), h.cached(r, run))
	}

	id := run.Info().ID

	h.mu.Lock()
	t, ok := h.steps[id]
	h.mu.Unlock()

	if ok {
		return t, nil
	}

	t, err := Steps(r.Context(), h.cached(r, run))
	if err != nil {
		return Timeline{}, err
	}

	h.mu.Lock()
	h.steps[id] = t
	h.mu.Unlock()

	return t, nil
}

func (h *handler) withRun(next func(http.ResponseWriter, *http.Request, Run)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		run, err := h.src.Open(r.Context(), r.PathValue("run"))
		if err != nil {
			fail(w, err)

			return
		}

		next(w, r, run)
	}
}

func (h *handler) filesOf(r *http.Request, run Run) ([]File, error) {
	if l, ok := run.(liveRun); ok && l.Live() {
		return run.Files(r.Context())
	}

	id := run.Info().ID

	h.mu.Lock()
	files, ok := h.files[id]
	h.mu.Unlock()

	if ok {
		return files, nil
	}

	files, err := run.Files(r.Context())
	if err != nil {
		return nil, err
	}

	h.mu.Lock()
	h.files[id] = files
	h.mu.Unlock()

	return files, nil
}

// cached is run with its file list read through the handler's cache, so a
// search does not compare both trees again.
func (h *handler) cached(r *http.Request, run Run) Run {
	return cachedRun{Run: run, files: func() ([]File, error) { return h.filesOf(r, run) }}
}

type cachedRun struct {
	Run

	files func() ([]File, error)
}

func (c cachedRun) Files(context.Context) ([]File, error) { return c.files() }

func reply(w http.ResponseWriter, v any, err error) {
	if err != nil {
		fail(w, err)

		return
	}

	body, err := json.Marshal(v)
	if err != nil {
		fail(w, err)

		return
	}

	w.Header().Set("Content-Type", "application/json")
	_, _ = w.Write(body)
}

func raw(w http.ResponseWriter, contentType string, body []byte, err error) {
	if err != nil {
		fail(w, err)

		return
	}

	w.Header().Set("Content-Type", contentType)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	_, _ = w.Write(body) //nolint:gosec // served as octet-stream or plain text with nosniff, never rendered as HTML
}

// fail is a 404 for a run or file that is not there, a 409 for two runs
// that cannot be compared, else a 500.
func fail(w http.ResponseWriter, err error) {
	code := http.StatusInternalServerError

	switch {
	case errors.Is(err, fs.ErrNotExist):
		code = http.StatusNotFound
	case errors.Is(err, ErrNotComparable):
		code = http.StatusConflict
	}

	http.Error(w, err.Error(), code)
}
