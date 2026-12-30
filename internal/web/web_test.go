package web

import (
	"io/fs"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestFiles(t *testing.T) {
	dir := t.TempDir()
	require.NoError(
		t,
		os.WriteFile(filepath.Join(dir, "index.html"), []byte("from the folder"), 0o600),
	)

	t.Setenv("WEB_DIR", "")
	builtIn, err := fs.ReadFile(Files(), "index.html")
	require.NoError(t, err)
	assert.Contains(t, string(builtIn), "<!doctype html>")

	t.Setenv("WEB_DIR", dir)
	fromFolder, err := fs.ReadFile(Files(), "index.html")
	require.NoError(t, err)
	assert.Equal(t, "from the folder", string(fromFolder))
}

func TestIndex(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("WEB_DIR", dir)
	write := func(name, content string) {
		require.NoError(t, os.WriteFile(filepath.Join(dir, name), []byte(content), 0o600))
	}
	index := func() string {
		page, err := Index()
		require.NoError(t, err)
		return string(page)
	}
	write("index.html", `<link href="/style.css"><script src="/app.js">`)
	write("style.css", "one")
	write("app.js", "one")

	first := index()
	assert.Regexp(t, `^<link href="/style.css\?v=[0-9a-f]{8}"><script src="/app.js\?v=[0-9a-f]{8}">$`, first)
	assert.Equal(t, first, index()) // the same files keep their addresses

	write("app.js", "two")
	assert.NotEqual(t, first, index())
}

// TestIndexBuiltIn checks the real page, in case its tags are written differently.
func TestIndexBuiltIn(t *testing.T) {
	t.Setenv("WEB_DIR", "")
	page, err := Index()
	require.NoError(t, err)
	assert.Contains(t, string(page), `"/app.js?v=`)
	assert.Contains(t, string(page), `"/style.css?v=`)
}
