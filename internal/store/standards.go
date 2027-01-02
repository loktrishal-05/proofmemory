package store

import "path/filepath"

const MaxStandardSize = 1 << 20

func StandardsDir(repo string) string {
	return filepath.Join(repo, ".proofmemory", "standards")
}
