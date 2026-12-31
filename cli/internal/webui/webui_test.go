package webui

import (
	"io"
	"maps"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/amberpixels/f10/cli/internal/webui/webuitest"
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
		{"/widgets/tasks/ABC-12/files/plan/ABC-12.md", "shell", "no-cache", http.StatusOK},
		{"/widgets/tasks/ABC-12/files/demo/shots/1.png", "shell", "no-cache", http.StatusOK},
		{"/widgets/records/explains/archive%2Fv1.2", "shell", "no-cache", http.StatusOK},
		{"/gone.js", "", "", http.StatusNotFound},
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
	webuitest.NeedsPages(t, Handler())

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

func TestStylebookIsADocumentOfItsOwn(t *testing.T) {
	t.Parallel()

	files := fstest.MapFS{
		"index.html":  {Data: []byte("shell")},
		"design.html": {Data: []byte("stylebook")},
	}
	get := func(h http.Handler, path string) (int, string, string) {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequestWithContext(t.Context(), http.MethodGet, path, nil))

		return rec.Code, rec.Body.String(), rec.Header().Get("Content-Security-Policy")
	}

	for path, want := range map[string]string{
		"/design":                    "stylebook",
		"/design/":                   "stylebook",
		"/design/controls/button":    "stylebook",
		"/design/controls/button?a=": "stylebook",
		"/design.html":               "stylebook",
		"/designs":                   "shell",
		"/day/design":                "shell",
		"/":                          "shell",
	} {
		code, body, policy := get(Serve(files), path)

		own := designCSP
		if want == "shell" {
			own = csp
		}

		if code != http.StatusOK || body != want || policy != own {
			t.Errorf("GET %s = %d %q under %q, want %q", path, code, body, policy, want)
		}
	}

	if code, _, _ := get(Serve(files), "/design/gone.js"); code != http.StatusNotFound {
		t.Errorf("a missing file under the stylebook = %d, want 404", code)
	}

	// the lab page is served by the same handler and has no stylebook
	delete(files, "design.html")

	if _, body, policy := get(Serve(files), "/design"); body != "shell" || policy != csp {
		t.Errorf("with no stylebook /design = %q under %q", body, policy)
	}
}

func TestEmbeddedAppHasTheStylebook(t *testing.T) {
	t.Parallel()
	webuitest.NeedsPages(t, Handler())

	rec := httptest.NewRecorder()
	Handler().ServeHTTP(rec, httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/design/controls/button", nil))

	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "/assets/design-") {
		t.Errorf("embedded stylebook = %d %.200q", rec.Code, rec.Body)
	}
}

// With no build the folder holds only its .gitignore. Every page says so and
// how to get one, and no browser or service worker keeps the answer.
func TestUnbuiltSaysSo(t *testing.T) {
	t.Parallel()

	h := Embedded(fstest.MapFS{"dist/.gitignore": {Data: []byte("*")}}, "f10 web", "start it again")

	for path, code := range map[string]int{
		"/":                         http.StatusServiceUnavailable,
		"/widgets/tasks/ABC-1":      http.StatusServiceUnavailable,
		"/widgets/files/plan/x.md":  http.StatusServiceUnavailable,
		"/design/controls/button":   http.StatusServiceUnavailable,
		"/sw.js":                    http.StatusNotFound,
		"/assets/index-B2mP7ixg.js": http.StatusNotFound,
	} {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequestWithContext(t.Context(), http.MethodGet, path, nil))

		if rec.Code != code {
			t.Errorf("GET %s = %d, want %d", path, rec.Code, code)
		}

		if code == http.StatusNotFound {
			continue
		}

		if body := rec.Body.String(); !strings.Contains(body, "f10 web is not built") ||
			!strings.Contains(body, "<code>just install</code>, then start it again.") ||
			rec.Header().Get("Cache-Control") != "no-store" || rec.Header().Get("Content-Security-Policy") != csp {
			t.Errorf("GET %s = %v %q", path, rec.Header(), body)
		}
	}
}

// What the stylebook shows to work under its policy has to work under the
// app's, so the two may differ only in reaching the API and in who frames them.
func TestStylebookPolicyIsTheAppsButForTwoRules(t *testing.T) {
	t.Parallel()

	rules := func(policy string) map[string]string {
		out := map[string]string{}

		for rule := range strings.SplitSeq(policy, "; ") {
			name, value, _ := strings.Cut(rule, " ")
			out[name] = value
		}

		return out
	}

	app, design := rules(csp), rules(designCSP)
	if app["connect-src"] != "'self'" || design["connect-src"] != "'none'" ||
		app["frame-ancestors"] != "'none'" || design["frame-ancestors"] != "'self'" {
		t.Errorf("app %v, stylebook %v", app, design)
	}

	for _, own := range []string{"connect-src", "frame-ancestors"} {
		delete(app, own)
		delete(design, own)
	}

	if !maps.Equal(app, design) || len(app) == 0 {
		t.Errorf("the policies differ: app %v, stylebook %v", app, design)
	}
}

func TestEmbeddedAppHasTheFrame(t *testing.T) {
	t.Parallel()
	webuitest.NeedsPages(t, Handler())

	for _, path := range []string{"/frame.html", "/frame.js"} {
		rec := httptest.NewRecorder()
		Handler().ServeHTTP(rec, httptest.NewRequestWithContext(t.Context(), http.MethodGet, path, nil))

		if rec.Code != http.StatusOK || rec.Body.Len() == 0 {
			t.Errorf("embedded %s = %d, %d bytes", path, rec.Code, rec.Body.Len())
		}
	}
}

// Every font the page names comes from the daemon as a file: the policy
// refuses another origin and a data: address. Each family's licence is
// served beside them.
func TestEmbeddedFontsAreServedHere(t *testing.T) {
	t.Parallel()
	webuitest.NeedsPages(t, Handler())

	get := func(path string) (int, string) {
		rec := httptest.NewRecorder()
		Handler().ServeHTTP(rec, httptest.NewRequestWithContext(t.Context(), http.MethodGet, path, nil))

		return rec.Code, rec.Body.String()
	}

	_, shell := get("/")

	sheet := regexp.MustCompile(`href="(/assets/[^"]+\.css)"`).FindStringSubmatch(shell)
	if sheet == nil {
		t.Fatal("the shell names no stylesheet")
	}

	_, css := get(sheet[1])

	urls := regexp.MustCompile(`url\(["']?([^"')]+)`).FindAllStringSubmatch(css, -1)
	if len(urls) == 0 {
		t.Fatal("the stylesheet names no font")
	}

	for _, u := range urls {
		if code, _ := get(u[1]); !strings.HasPrefix(u[1], "/assets/") || code != http.StatusOK {
			t.Errorf("%.80s = %d, want a file of the daemon's", u[1], code)
		}
	}

	for _, family := range []string{"next", "mono"} {
		code, text := get("/assets/atkinson-hyperlegible-" + family + "-LICENSE.txt")
		if code != http.StatusOK || !strings.Contains(text, "SIL Open Font License") {
			t.Errorf("the licence of %s = %d", family, code)
		}
	}
}
