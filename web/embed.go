//go:build frontend

// Package web provides the dashboard assets embedded in production builds.
package web

import (
	"embed"
	"io/fs"
)

//go:embed all:dist
var bundle embed.FS

// FS contains the assets at the root of the SvelteKit static build.
var FS, _ = fs.Sub(bundle, "dist")
