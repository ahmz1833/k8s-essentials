// Package web holds the built UI.
package web

import (
	"embed"
	"io/fs"
)

//go:embed all:dist
var dist embed.FS

// Files is empty apart from a placeholder until the UI is built.
func Files() (fs.FS, error) {
	return fs.Sub(dist, "dist")
}
