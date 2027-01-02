package memory

import (
	"errors"
	"os"
	"strings"
	"testing"

	"github.com/loktrishal-05/proofmemory/internal/run"
	"github.com/loktrishal-05/proofmemory/internal/store"
)

func TestDefaultReviewResolvesHeadBeforeReadingLedger(t *testing.T) {
	repo := t.TempDir()
	gitOK := func(args ...string) string {
		t.Helper()
		out, err := run.Git(repo, args, nil)
		if err != nil {
			t.Fatal(err)
		}
		return strings.TrimSpace(out)
	}
	gitOK("init", "--quiet")
	base := gitOK("-c", "user.name=Proof", "-c", "user.email=proof@example.test",
		"commit-tree", gitOK("write-tree"), "-m", "fixture")
	// An unreadable ledger must not mask an invalid ref at startup.
	if err := os.MkdirAll(store.LedgerPath(repo), 0700); err != nil {
		t.Fatal(err)
	}
	_, err := Review(repo, base, "missing-review-head", false)
	var commandErr *run.CommandError
	if !errors.As(err, &commandErr) || !strings.Contains(commandErr.Command, "missing-review-head") {
		t.Fatalf("expected early head resolution error, got %v", err)
	}
}
