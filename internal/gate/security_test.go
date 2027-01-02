package gate

import (
	"strings"
	"testing"

	"github.com/loktrishal-05/proofmemory/internal/jsjson"
	"github.com/loktrishal-05/proofmemory/internal/run"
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

func TestPatchRejectionSuggestsRegeneratingDiff(t *testing.T) {
	dir := t.TempDir()
	if _, err := run.Git(dir, []string{"init", "--quiet"}, nil); err != nil {
		t.Fatal(err)
	}
	_, err := applyPatch(dir, "invalid diff")
	if err == nil || !strings.Contains(err.Error(), "git diff --binary") {
		t.Fatalf("expected patch recovery instructions, got %v", err)
	}
}

func TestReplayCapsRecordedSeeds(t *testing.T) {
	runs := make([]any, 21)
	for i := range runs {
		runs[i] = jsjson.New("seed", i+1)
	}
	receipt := jsjson.New("flaky", true, "tests", []any{jsjson.New("path", "proof.test.js")},
		"evidence", jsjson.New("withChange", runs))
	for _, strict := range []bool{false, true} {
		seeds := ReplaySeeds(receipt, strict)
		if len(seeds) != 20 || seeds[19].(*jsjson.Object).Get("seed") != 20 {
			t.Fatalf("strict=%v: unexpected seeds %v", strict, seeds)
		}
	}
}
