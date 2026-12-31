package parity

import "os"

// Both implementations build their own fixture repository. Fixed commit dates give them
// the same commit IDs even when the two are built in different seconds.
func init() {
	// A repo-local TEMP must not let Git discover the developer's checkout.
	os.Setenv("GIT_CEILING_DIRECTORIES", os.TempDir())
	os.Setenv("GIT_AUTHOR_DATE", "2026-12-31T00:00:00Z")
	os.Setenv("GIT_COMMITTER_DATE", "2026-12-31T00:00:00Z")
}
