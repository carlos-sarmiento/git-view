// Package webassets exposes the compiled Vite application to the Go service.
package webassets

import (
	"embed"
	"io/fs"
)

// Files contains the production frontend. Build the web workspace before the
// Go binary so Vite output is captured in the executable.
//
//go:embed all:dist
var files embed.FS

func Files() fs.FS {
	dist, err := fs.Sub(files, "dist")
	if err != nil {
		panic(err)
	}
	return dist
}
