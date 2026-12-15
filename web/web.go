// Package web embeds the browser client that `npm run build` writes to dist/.
package web

import (
	"embed"
	"io/fs"
)

// all: keeps the committed placeholder, so the package builds before the client does.
//
//go:embed all:dist
var dist embed.FS

// Dist returns the built client; an unbuilt tree has no index.html and serves no page.
func Dist() fs.FS {
	sub, err := fs.Sub(dist, "dist")
	if err != nil {
		panic(err) // unreachable: "dist" is a valid embedded directory name
	}
	return sub
}
