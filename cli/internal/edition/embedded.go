//go:build editionsource

package edition

import (
	"embed"
	"io/fs"
)

// The release workflow copies the plugin source into source/ and builds with
// this tag, so a release binary can build an edition from its own prose.
//
//go:embed all:source
var embedded embed.FS

func init() {
	sub, err := fs.Sub(embedded, "source")
	if err != nil {
		panic(err)
	}

	embeddedSource = sub
}
