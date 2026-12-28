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
