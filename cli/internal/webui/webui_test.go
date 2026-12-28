package webui

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"
)

// A file is served by its path, an app route gets index.html, and a missing
// asset is a 404 rather than the shell, so a stale page fails visibly.
func TestServeFallsBackToTheShell(t *testing.T) {
	t.Parallel()

	h := Serve(fstest.MapFS{
		"index.html":           {Data: []byte("shell")},
		"assets/app-1.js":      {Data: []byte("js")},
		"sw.js":                {Data: []byte("worker")},
		"manifest.webmanifest": {Data: []byte("{}")},
	})

	for _, c := range []struct {
		path, body, cache string
		code              int
	}{
		{"/", "shell", "no-cache", http.StatusOK},
		{"/asks", "shell", "no-cache", http.StatusOK},
		{"/task/FT-1", "shell", "no-cache", http.StatusOK},
		{"/assets/app-1.js", "js", "immutable", http.StatusOK},
		{"/sw.js", "worker", "no-cache", http.StatusOK},
		{"/assets/gone.js", "", "", http.StatusNotFound},
		{"/../../etc/passwd", "shell", "no-cache", http.StatusOK}, // cleaned to an app route, never outside dist
	} {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequestWithContext(t.Context(), http.MethodGet, c.path, nil))

		body, _ := io.ReadAll(rec.Body)
		if rec.Code != c.code || (c.body != "" && string(body) != c.body) ||
			!strings.Contains(rec.Header().Get("Cache-Control"), c.cache) {
			t.Errorf("GET %s = %d %q cache %q, want %d %q %q",
				c.path, rec.Code, body, rec.Header().Get("Cache-Control"), c.code, c.body, c.cache)
		}
	}
}

func TestEmbeddedAppHasAShell(t *testing.T) {
	t.Parallel()

	rec := httptest.NewRecorder()
	Handler().ServeHTTP(rec, httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/", nil))

	if rec.Code != http.StatusOK || rec.Header().Get("Content-Security-Policy") == "" {
		t.Errorf("embedded / = %d, csp %q", rec.Code, rec.Header().Get("Content-Security-Policy"))
	}
}

// The template frame gets a policy of its own, with no origin and no
// network, and every other file keeps the app's, which alone may frame it.
func TestFrameHasItsOwnPolicy(t *testing.T) {
	t.Parallel()

	h := Serve(fstest.MapFS{
		"index.html": {Data: []byte("shell")},
		"frame.html": {Data: []byte("frame")},
		"frame.js":   {Data: []byte("js")},
	})

	get := func(path string) (string, string, string) {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequestWithContext(t.Context(), http.MethodGet, path, nil))

		body, _ := io.ReadAll(rec.Body)

		return string(body), rec.Header().Get("Content-Security-Policy"), rec.Header().Get("Cache-Control")
	}

	body, policy, cache := get("/frame.html")
	if body != "frame" || cache != "no-cache" {
		t.Errorf("/frame.html = %q, cache %q", body, cache)
	}

	for _, want := range []string{
		"sandbox allow-scripts;", "default-src 'none'", "connect-src 'none'", "script-src 'self' blob:",
		"form-action 'none'", "frame-ancestors 'self'",
	} {
		if !strings.Contains(policy, want) {
			t.Errorf("the frame's policy lacks %q: %s", want, policy)
		}
	}

	for _, never := range []string{"allow-same-origin", "allow-popups", "allow-top-navigation", "allow-forms", "unsafe-eval"} {
		if strings.Contains(policy, never) {
			t.Errorf("the frame's policy has %q: %s", never, policy)
		}
	}

	for _, path := range []string{"/", "/day", "/frame", "/frame.js"} {
		body, policy, _ := get(path)
		if strings.Contains(policy, "sandbox") || !strings.Contains(policy, "frame-ancestors 'none'") ||
			!strings.Contains(policy, "frame-src 'self' blob:") {
			t.Errorf("%s has policy %s", path, policy)
		}

		if body == "frame" {
			t.Errorf("%s served the frame", path)
		}
	}
}

func TestEmbeddedAppHasTheFrame(t *testing.T) {
	t.Parallel()

	for _, path := range []string{"/frame.html", "/frame.js"} {
		rec := httptest.NewRecorder()
		Handler().ServeHTTP(rec, httptest.NewRequestWithContext(t.Context(), http.MethodGet, path, nil))

		if rec.Code != http.StatusOK || rec.Body.Len() == 0 {
			t.Errorf("embedded %s = %d, %d bytes", path, rec.Code, rec.Body.Len())
		}
	}
}
