// Package web has the files of the web page.
package web

import (
	"embed"
	"io/fs"
	"os"
)

//go:embed index.html style.css app.js sw.js manifest.json *.png
var embedded embed.FS

// Files returns the files of the web page. They're built into the program, and
// that's what a real server uses.
//
// Only for development: if the WEB_DIR env var is set (in .env, which isn't in
// git), the files are read from that folder on every request instead, so a
// change to the page shows up without restarting the server.
func Files() fs.FS {
	if dir := os.Getenv("WEB_DIR"); dir != "" {
		return os.DirFS(dir)
	}
	return embedded
}
