//go:build !bundled

// Package web supplies the same-origin UI to the HTTP server.
package web

import (
	"io/fs"
	"os"
)

// Source builds can run tests without generating Vite output. Docker builds
// always select the bundled implementation and have no filesystem overrides.
func Load() (fs.FS, []byte, error) {
	public := os.Getenv("APP_WEB")
	if public == "" {
		public = "web/dist"
	}
	path := os.Getenv("APP_CONTENT")
	if path == "" {
		path = "web/content.json"
	}
	content, err := os.ReadFile(path)
	return os.DirFS(public), content, err
}
