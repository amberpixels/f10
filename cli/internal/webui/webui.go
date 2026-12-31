// Package webui serves f10 web's files, a progressive web app.
// scripts/build-web.sh builds it from ts/web into dist/app. It is embedded, so
// the page always matches the daemon that serves it. The build is not
// committed, and a binary made without it says so.
package webui

import (
	"embed"
	"fmt"
	"io/fs"
	"net/http"
	"path"
	"strings"

	"github.com/amberpixels/f10/cli/internal/edition"
)

//go:embed all:dist
var files embed.FS

// Handler serves the embedded app.
func Handler() http.Handler { return Embedded(files, edition.CLI()+" web", "reload this page") }

// Embedded serves the build in the dist/app of files. With none there, every
// page says that name is not built. It names the install and then the step
// that puts the new binary behind the page, such as "reload this page".
func Embedded(files fs.FS, name, then string) http.Handler {
	app, err := fs.Sub(files, "dist/app")
	if err != nil {
		panic(err) // the path is a constant
	}

	if _, err := fs.Stat(app, "index.html"); err != nil {
		return unbuilt(name, then)
	}

	return Serve(app)
}

const unbuiltPage = `<!doctype html>
<html lang="en">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<meta name="color-scheme" content="light dark">
<title>%[1]s is not built</title>
</head>
<body style="font: 1rem/1.5 system-ui, sans-serif; max-width: 40rem; margin: 3rem auto; padding: 0 1rem">
<h1>%[1]s is not built into this binary</h1>
<p>In a checkout of its source, with Node installed, run <code>just install</code>, then %[2]s.</p>
<p>A binary from <code>go install</code> never has it. The one the plugin downloads does.</p>
</body>
</html>
`

// unbuilt answers every page with the one that says name is not built. It is
// an error and never stored, so an installed app does not keep it as its shell.
func unbuilt(name, then string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if isAsset(strings.TrimPrefix(path.Clean("/"+r.URL.Path), "/")) {
			http.NotFound(w, r)

			return
		}

		h := w.Header()
		h.Set("Content-Type", "text/html; charset=utf-8")
		h.Set("Content-Security-Policy", csp)
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("Cache-Control", "no-store")
		w.WriteHeader(http.StatusServiceUnavailable)
		fmt.Fprintf(w, unbuiltPage, name, then)
	})
}

// cspShared keeps a page to its own origin. Images take blob and data URLs,
// because artifacts arrive through the API and render from memory.
//
// A page may frame its own origin: the app frames a project's template, and
// the stylebook frames itself. The same rule keeps those frames from leaving
// for another site.
const cspShared = "default-src 'self'; img-src 'self' blob: data:; style-src 'self' 'unsafe-inline'; " +
	"frame-src 'self' blob:; worker-src 'self'; base-uri 'none'; form-action 'none'; "

// csp is the app's policy: it calls the API and nothing frames it.
const csp = cspShared + "connect-src 'self'; frame-ancestors 'none'"

// DesignPath is the stylebook: the design's pages, drawn from sample data.
const DesignPath = "/design"

// designFile is the document every page of the stylebook is served from.
const designFile = "design.html"

// designCSP is the stylebook's policy. It reaches no API, so it needs no
// sign-in, and it frames its own pages to show them at a phone's width.
const designCSP = cspShared + "connect-src 'none'; frame-ancestors 'self'"

// FramePath is the document a project's template runs in.
const FramePath = "frame.html"

// frameCSP gives the template frame no origin and no network, so project
// code holds no token and reaches no API. It is in the response, so it
// holds when the address is opened in a tab of its own. Scripts and styles
// are made inside the frame from text the app hands it, hence blob:.
const frameCSP = "sandbox allow-scripts; default-src 'none'; script-src 'self' blob:; " +
	"style-src 'unsafe-inline' blob:; img-src blob: data:; font-src blob: data:; connect-src 'none'; " +
	"base-uri 'none'; form-action 'none'; frame-ancestors 'self'"

// policyOf is the policy a file is served under.
func policyOf(name string) string {
	switch name {
	case FramePath:
		return frameCSP
	case designFile:
		return designCSP
	default:
		return csp
	}
}

// shellOf is the document an extensionless path opens: the stylebook under
// its own path, where fsys has one, and the app everywhere else.
func shellOf(fsys fs.FS, name string) string {
	design := strings.TrimPrefix(DesignPath, "/")
	if name == design || strings.HasPrefix(name, design+"/") {
		if _, err := fs.Stat(fsys, designFile); err == nil {
			return designFile
		}
	}

	return "index.html"
}

// isAsset says a path asks for a file of the build: one with an extension at
// the top or beside the build's own files. Any deeper one is a page, whose
// last part may be a file's name, as /widgets/tasks/ABC-1/files/plan/x.md.
func isAsset(name string) bool {
	if path.Ext(name) == "" {
		return false
	}

	top, _, deep := strings.Cut(name, "/")

	return !deep || top == "assets" || "/"+top == DesignPath
}

// Serve serves fsys as a single-page app: a file by its path, and
// index.html for any other path but a missing asset's, which is one of the
// app's routes. The stylebook's paths get a document of their own.
func Serve(fsys fs.FS) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		name := strings.TrimPrefix(path.Clean("/"+r.URL.Path), "/")
		if name == "" {
			name = "index.html"
		}

		if fi, err := fs.Stat(fsys, name); err != nil || fi.IsDir() {
			if isAsset(name) {
				http.NotFound(w, r)

				return
			}

			name = shellOf(fsys, name)
		}

		h := w.Header()
		h.Set("Content-Security-Policy", policyOf(name))
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "no-referrer")

		// hashed assets never change; the shell, worker and manifest must
		// be read again so a new release reaches an installed app
		if strings.HasPrefix(name, "assets/") {
			h.Set("Cache-Control", "public, max-age=31536000, immutable")
		} else {
			h.Set("Cache-Control", "no-cache")
		}

		f, err := fsys.Open(name)
		if err != nil {
			http.NotFound(w, r)

			return
		}
		defer f.Close()

		fi, err := f.Stat()
		if err != nil {
			http.NotFound(w, r)

			return
		}

		rs, ok := f.(interface {
			Read(p []byte) (int, error)
			Seek(offset int64, whence int) (int64, error)
		})
		if !ok {
			http.Error(w, "unreadable file", http.StatusInternalServerError)

			return
		}

		http.ServeContent(w, r, name, fi.ModTime(), rs)
	})
}
