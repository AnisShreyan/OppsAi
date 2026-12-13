//go:build !frontend

// Package web provides the dashboard assets embedded in production builds.
package web

import "io/fs"

// FS is nil in source builds. Run npm ci && npm run build in web/ and use
// go build -tags frontend to embed the production dashboard.
var FS fs.FS
