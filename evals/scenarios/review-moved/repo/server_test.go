package main

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func do(h http.Handler, method, url, body string) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(method, url, strings.NewReader(body)))

	return rec
}

func TestHealth(t *testing.T) {
	if rec := do((&server{dir: t.TempDir()}).routes(), http.MethodGet, "/health", ""); rec.Code != http.StatusNoContent {
		t.Fatalf("health = %d", rec.Code)
	}
}

func TestSaveThenList(t *testing.T) {
	h := (&server{dir: t.TempDir()}).routes()

	if rec := do(h, http.MethodPost, "/note?name=todo", "milk\n"); rec.Code != http.StatusCreated {
		t.Fatalf("save = %d", rec.Code)
	}

	if rec := do(h, http.MethodPost, "/note?name=TODO", "milk\n"); rec.Code != http.StatusBadRequest {
		t.Fatalf("save of a bad name = %d", rec.Code)
	}

	if got := do(h, http.MethodGet, "/notes", "").Body.String(); got != "todo\n" {
		t.Fatalf("list = %q", got)
	}
}

func TestImport(t *testing.T) {
	dir := t.TempDir()
	h := (&server{dir: dir}).routes()

	if got := do(h, http.MethodPost, "/import", "a=one\nb=two\n").Body.String(); got != "imported 2\n" {
		t.Fatalf("import = %q", got)
	}

	if body, err := os.ReadFile(filepath.Join(dir, "b.txt")); err != nil || string(body) != "two\n" {
		t.Fatalf("b.txt = %q, %v", body, err)
	}
}
