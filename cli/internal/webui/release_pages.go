//go:build editionsource

package webui

import "embed"

// A release is built with this tag. Naming its pages one by one makes a
// release without one of them fail to compile.
//
//go:embed dist/app/index.html dist/app/design.html dist/app/frame.html dist/app/frame.js
//go:embed dist/app/sw.js dist/app/manifest.webmanifest dist/app/assets
var _ embed.FS
