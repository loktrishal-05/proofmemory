package ledger

import (
	"path/filepath"
	"testing"
)

// tempDir resolves links: on macOS the temporary folder is behind one.
func tempDir(t *testing.T) string {
	t.Helper()
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return dir
}
