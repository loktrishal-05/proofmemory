package gate

import (
	"strings"
	"testing"

	"github.com/loktrishal-05/proofmemory/internal/jsjson"
)

func TestReplaySeedsWithoutTestFiles(t *testing.T) {
	receipt := jsjson.New("tests", []any{})
	if seeds := ReplaySeeds(receipt, false); seeds == nil || len(seeds) != 0 {
		t.Fatalf("empty receipt scheduled seeds: %v", seeds)
	}
}

func TestWriteTestsRejectsProtectedPaths(t *testing.T) {
	err := WriteTests(t.TempDir(), []TestFile{{Path: ".git/config"}})
	if err == nil || !strings.Contains(err.Error(), "Protected") {
		t.Fatalf("WriteTests returned %v", err)
	}
}
