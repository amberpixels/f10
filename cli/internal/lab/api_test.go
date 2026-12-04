package lab

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"testing"
)

func serveSet(t *testing.T) *httptest.Server {
	t.Helper()

	set := t.TempDir()
	runFolder(t, filepath.Join(set, "feature"))
	writeFiles(t, set, map[string]string{"feature.json": `{"run_dir":"feature","pass":true}`})

	src, err := OpenPath(set)
	if err != nil {
		t.Fatal(err)
	}

	srv := httptest.NewServer(Handler(src))
	t.Cleanup(srv.Close)

	return srv
}

func get(t *testing.T, srv *httptest.Server, path string) (int, string, string) {
	t.Helper()

	resp, err := srv.Client().Get(srv.URL + path)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}

	return resp.StatusCode, resp.Header.Get("Content-Type"), string(body)
}

func TestHandlerJSON(t *testing.T) {
	t.Parallel()

	srv := serveSet(t)

	for _, c := range []struct {
		path string
		into any
		ok   func(any) bool
	}{
		{"/api/runs", &[]RunInfo{}, func(v any) bool {
			runs := *v.(*[]RunInfo)

			return len(runs) == 1 && runs[0].ID == "feature" && string(runs[0].Summary) != ""
		}},
		{"/api/runs/feature", &struct {
			ID     string  `json:"id"`
			Inputs []Input `json:"inputs"`
		}{}, func(v any) bool {
			r := v.(*struct {
				ID     string  `json:"id"`
				Inputs []Input `json:"inputs"`
			})

			return r.ID == "feature" && len(r.Inputs) == 2
		}},
		{"/api/runs/feature/files", &[]File{}, func(v any) bool { return len(*v.(*[]File)) == 10 }},
		{"/api/runs/feature/transcript", &[]Event{}, func(v any) bool { return len(*v.(*[]Event)) == 2 }},
		// no call wrote anything, so each changed file says a command did
		{"/api/runs/feature/steps", &Timeline{}, func(v any) bool {
			tl := v.(*Timeline)

			return len(tl.Steps) == 1 && tl.Steps[0].Kind == kindTurn &&
				tl.Files["edited.txt"].Note == outsideNote && tl.Files["same.txt"].Note == ""
		}},
		// ab is in edited.txt and resized.txt; x only in the deleted gone.txt
		{"/api/runs/feature/search?q=AB", &Matches{}, func(v any) bool {
			m := v.(*Matches)

			return len(m.Matches) == 2 && m.Matches[0].Path == "edited.txt" && m.Matches[1].Path == "resized.txt"
		}},
		{"/api/runs/feature/search?q=x", &Matches{}, func(v any) bool {
			m := v.(*Matches)

			return m.Matches != nil && len(m.Matches) == 0
		}},
	} {
		code, ctype, body := get(t, srv, c.path)
		if code != http.StatusOK || ctype != "application/json" {
			t.Errorf("%s = %d %s: %s", c.path, code, ctype, body)

			continue
		}

		if err := json.Unmarshal([]byte(body), c.into); err != nil || !c.ok(c.into) {
			t.Errorf("%s = %s (%v)", c.path, body, err)
		}
	}
}

func TestHandlerRaw(t *testing.T) {
	t.Parallel()

	srv := serveSet(t)

	content := func(side, path string) string {
		return "/api/runs/feature/content?" + url.Values{"side": {side}, "path": {path}}.Encode()
	}

	for _, c := range []struct {
		path string
		code int
		body string
	}{
		{content("before", "edited.txt"), http.StatusOK, "abc"},
		{content("after", "edited.txt"), http.StatusOK, "abd"},
		{content("before", "new/added.txt"), http.StatusNotFound, ""},
		{content("after", "../inputs/task.md"), http.StatusBadRequest, ""},
		{content("middle", "edited.txt"), http.StatusBadRequest, ""},
		{"/api/runs/feature/diff", http.StatusOK, "diff --git a/x b/x\n"},
		{"/api/runs/nope/files", http.StatusNotFound, ""},
		{"/api/runs/feature/search?q=+", http.StatusBadRequest, ""},
	} {
		code, _, body := get(t, srv, c.path)
		if code != c.code || (c.body != "" && body != c.body) {
			t.Errorf("%s = %d %q, want %d %q", c.path, code, body, c.code, c.body)
		}
	}
}

func TestHandlerCompare(t *testing.T) {
	t.Parallel()

	set := t.TempDir()
	pairRun(t, filepath.Join(set, "high"), shared, map[string]string{"one.txt": "1a"})
	pairRun(t, filepath.Join(set, "medium"), shared, map[string]string{"one.txt": "1b"})
	pairRun(t, filepath.Join(set, "other"), map[string]string{"before/x.txt": "x"}, map[string]string{"x.txt": "y"})
	writeFiles(t, set, map[string]string{
		"high.json":   `{"run_dir":"high","scenario":"s"}`,
		"medium.json": `{"run_dir":"medium","scenario":"s"}`,
		"other.json":  `{"run_dir":"other","scenario":"o"}`,
	})

	src, err := OpenPath(set)
	if err != nil {
		t.Fatal(err)
	}

	srv := httptest.NewServer(Handler(src))
	t.Cleanup(srv.Close)

	code, ctype, body := get(t, srv, "/api/compare?a=high&b=medium")

	var c Comparison
	if code != http.StatusOK || ctype != "application/json" || json.Unmarshal([]byte(body), &c) != nil ||
		c.A.ID != "high" || c.B.ID != "medium" || len(c.Files) != 5 || c.Files[3].Path != "one.txt" || c.Files[3].Same {
		t.Errorf("compare = %d %s: %s", code, ctype, body)
	}

	code, _, body = get(t, srv, "/api/compare?a=medium&b=high")
	if code != http.StatusOK || json.Unmarshal([]byte(body), &c) != nil || c.A.ID != "medium" || c.B.ID != "high" {
		t.Errorf("swapped compare = %d: %s", code, body)
	}

	for _, want := range []struct {
		path string
		code int
	}{
		{"/api/compare?a=high&b=high", http.StatusBadRequest},
		{"/api/compare?a=high", http.StatusBadRequest},
		{"/api/compare?a=high&b=nope", http.StatusNotFound},
		{"/api/compare?a=high&b=other", http.StatusConflict},
		// a refusal is cached too, and answers the reversed pair the same way
		{"/api/compare?a=other&b=high", http.StatusConflict},
		{"/api/compare?a=high&b=other", http.StatusConflict},
	} {
		if code, _, body := get(t, srv, want.path); code != want.code {
			t.Errorf("%s = %d %q, want %d", want.path, code, body, want.code)
		}
	}
}
