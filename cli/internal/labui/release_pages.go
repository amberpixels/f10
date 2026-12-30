//go:build editionsource

package labui

import "embed"

// A release is built with this tag. Naming its pages one by one makes a
// release without one of them fail to compile.
//
//go:embed dist/app/index.html dist/app/assets
var _ embed.FS
