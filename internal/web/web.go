// Package web has the files of the web page.
package web

import (
	"bytes"
	"crypto/sha256"
	"embed"
	"fmt"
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

// Index returns index.html with a version in the addresses of its files, such as
// /app.js?v=3f9a2c1b. The version comes from the file's content, so when a file
// changes, browsers can't use an old copy of it with the new page.
func Index() ([]byte, error) {
	files := Files()
	page, err := fs.ReadFile(files, "index.html")
	if err != nil {
		return nil, err
	}
	for _, name := range []string{"app.js", "style.css"} {
		content, err := fs.ReadFile(files, name)
		if err != nil {
			return nil, err
		}
		address := fmt.Sprintf(`"/%s?v=%.4x"`, name, sha256.Sum256(content))
		page = bytes.ReplaceAll(page, []byte(`"/`+name+`"`), []byte(address))
	}
	return page, nil
}
