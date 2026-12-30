// Package webuitest is for the tests that read the pages a binary embeds.
package webuitest

import (
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
)

// NeedsPages skips a test of the pages h embeds when this test binary was
// built without them, as a plain `go test` with no Node may be. The recipes
// build them first and set F10_WEB_BUILT, under which they must be there.
func NeedsPages(t testing.TB, h http.Handler) {
	t.Helper()

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/", nil))

	if rec.Code != http.StatusServiceUnavailable {
		return
	}

	if os.Getenv("F10_WEB_BUILT") != "" {
		t.Fatal("the pages are not built into this test binary")
	}

	t.Skip("the pages are not built; `just web::build` builds them")
}
