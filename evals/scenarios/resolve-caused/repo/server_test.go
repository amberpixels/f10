package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func do(h http.Handler, method, url, body string) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(method, url, strings.NewReader(body)))

	return rec
}

func TestSaveThenRead(t *testing.T) {
	h := (&server{dir: t.TempDir()}).routes()

	if rec := do(h, http.MethodPost, "/note?name=todo", "milk\n"); rec.Code != http.StatusCreated {
		t.Fatalf("save = %d", rec.Code)
	}

	rec := do(h, http.MethodGet, "/note?name=todo", "")
	if rec.Body.String() != "milk\n" || rec.Header().Get("Content-Type") != "text/plain; charset=utf-8" {
		t.Fatalf("read = %q as %q", rec.Body.String(), rec.Header().Get("Content-Type"))
	}

	if got := do(h, http.MethodGet, "/notes", "").Body.String(); got != "todo\n" {
		t.Fatalf("list = %q", got)
	}
}
