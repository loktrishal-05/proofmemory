package memory

import (
	"os"
	"path/filepath"
	"testing"
)

// macOS keeps temporary folders under a symbolic link, and ProofMemory refuses
// paths through links. The command line gets resolved paths from Git; tests
// call the library directly, so they resolve the folder first.
func TestMain(m *testing.M) {
	if dir, err := filepath.EvalSymlinks(os.TempDir()); err == nil {
		os.Setenv("TMPDIR", dir)
	}
	os.Exit(m.Run())
}
