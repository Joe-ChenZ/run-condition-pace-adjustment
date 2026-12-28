// Package web has the files of the web page.
package web

import "embed"

// Files is built into the program, so restart it to see a change.
//
//go:embed index.html style.css app.js
var Files embed.FS
