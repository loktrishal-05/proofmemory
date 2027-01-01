package counter

import (
	"os"
	"strings"
	"testing"

	"github.com/loktrishal-05/proofmemory/internal/jsjson"
	"github.com/loktrishal-05/proofmemory/internal/run"
)

func TestUncheckedReplayHasAccurateReason(t *testing.T) {
	got := replayedPatchResult("candidate.patch", run.TestRun{Outcome: "error"})
	if got.Outcome != "unchecked" || got.Why != "Unchecked proof result" {
		t.Fatalf("unexpected patch result: %+v", got)
	}
}

func TestCheckErrorOmitsPath(t *testing.T) {
	err := &os.PathError{Op: "open", Path: "private-token-in-path", Err: os.ErrNotExist}
	got := checkError(err)
	if !strings.Contains(got, "required file is missing") || strings.Contains(got, err.Path) {
		t.Fatalf("unexpected missing-file diagnostic: %q", got)
	}
}

func TestCounterRequiresArrayOfProofTests(t *testing.T) {
	if hasTests(jsjson.New("tests", "a test name")) {
		t.Fatal("a string is not a replayable list of tests")
	}
}
