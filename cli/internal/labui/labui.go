// Package labui serves the lab's page, built from ts/web/lab into dist/app
// and embedded, so the page always matches the binary whose API it reads.
package labui

import (
	"embed"
	"net/http"

	"github.com/amberpixels/f10/cli/internal/webui"
)

//go:embed all:dist
var files embed.FS

// Handler serves the embedded page. The lab's server never replaces itself, as
// the daemon does, so a new binary needs it started again.
func Handler() http.Handler {
	return webui.Embedded(files, "The lab page", "stop this lab and start it again")
}
