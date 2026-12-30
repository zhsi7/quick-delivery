//go:build bundled

// Package web supplies the same-origin UI to the HTTP server.
package web

import (
	"embed"
	"io/fs"
)

//go:embed dist content.json
var files embed.FS

func Load() (fs.FS, []byte, error) {
	content, err := files.ReadFile("content.json")
	if err != nil {
		return nil, nil, err
	}
	public, err := fs.Sub(files, "dist")
	return public, content, err
}
