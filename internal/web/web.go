// Package web embeds the built frontend.
package web

import (
	"embed"
	"fmt"
	"io/fs"
)

//go:embed dist
var files embed.FS

// Dist returns the built frontend as a filesystem rooted at dist/.
func Dist() fs.FS {
	dist, err := fs.Sub(files, "dist")
	if err != nil {
		panic(fmt.Sprintf("web: embedded dist: %v", err))
	}
	return dist
}
