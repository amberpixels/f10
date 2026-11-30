// Package labui serves the lab's page, built from ts/web/lab into dist and
// embedded, so the page always matches the binary whose API it reads.
package labui

import (
	"embed"
	"io/fs"
	"net/http"

	"github.com/amberpixels/f10/cli/internal/webui"
)

//go:embed all:dist
var files embed.FS

// Handler serves the embedded page.
func Handler() http.Handler {
	sub, err := fs.Sub(files, "dist")
	if err != nil {
		panic(err) // dist is embedded at build time
	}

	return webui.Serve(sub)
}
