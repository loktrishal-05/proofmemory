package contextfit

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/loktrishal-05/proofmemory/internal/store"
)

func TestRecallStandardsRequireLocalText(t *testing.T) {
	repo, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	dir := store.StandardsDir(repo)
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "style.md"), []byte("Style guide:\nUse\t two\nspaces."), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "large.md"), []byte("Too large."+strings.Repeat(" ", store.MaxStandardSize)), 0600); err != nil {
		t.Fatal(err)
	}
	got, err := PackRecall(Diagnostics{Repo: repo, Source: "meko"}, nil,
		[]string{"Use two spaces.", "Remote only.", "Too large."}, nil, Options{})
	if err != nil {
		t.Fatal(err)
	}
	approved := got.Get("approvedStandards").([]any)
	unverified := got.Get("unverifiedGuidance").([]any)
	if len(approved) != 1 || approved[0] != "Use two spaces." || len(unverified) != 2 {
		t.Fatalf("approved = %v, unverified = %v", approved, unverified)
	}
}
