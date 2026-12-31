package labui

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/amberpixels/f10/cli/internal/webui/webuitest"
)

func TestEmbeddedPageHasAShell(t *testing.T) {
	t.Parallel()
	webuitest.NeedsPages(t, Handler())

	rec := httptest.NewRecorder()
	Handler().ServeHTTP(rec, httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/", nil))

	body, _ := io.ReadAll(rec.Body)
	if rec.Code != http.StatusOK || !strings.Contains(string(body), `id="app"`) ||
		rec.Header().Get("Content-Security-Policy") == "" {
		t.Errorf("embedded / = %d, csp %q: %.80s", rec.Code, rec.Header().Get("Content-Security-Policy"), body)
	}
}
