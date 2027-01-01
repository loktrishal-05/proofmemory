package brief

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/loktrishal-05/proofmemory/internal/run"
)

func TestBriefRefusesTrackableGitDirThroughAlias(t *testing.T) {
	root := t.TempDir()
	repo := filepath.Join(root, "checkout")
	common := filepath.Join(repo, "inner-common.git")
	if err := os.Mkdir(repo, 0777); err != nil {
		t.Fatal(err)
	}
	if _, err := run.Git(repo, []string{"init", "--quiet", "--separate-git-dir", common}, nil); err != nil {
		t.Fatal(err)
	}
	alias := filepath.Join(root, "alias")
	if err := os.Symlink(repo, alias); err != nil {
		t.Skipf("cannot create a directory link: %v", err)
	}
	_, err := briefPath(alias)
	if err == nil || !strings.Contains(err.Error(), "trackable directory") {
		t.Fatalf("expected a trackable Git directory error, got %v", err)
	}
}

func TestDamagedBriefReportsLineWithoutContents(t *testing.T) {
	file := filepath.Join(t.TempDir(), "brief.jsonl")
	if err := os.WriteFile(file, []byte("private-token-in-line\n"), 0600); err != nil {
		t.Fatal(err)
	}
	_, err := read(file)
	if err == nil || !strings.Contains(err.Error(), "line 1 of proofmemory/brief.jsonl") || strings.Contains(err.Error(), "private-token-in-line") {
		t.Fatalf("expected a safe recovery message, got %v", err)
	}
}

func TestResumeBudgetReportsMinimum(t *testing.T) {
	report := resumeReport{goal: "Review the patch\n"}
	full, err := report.fit(1000)
	if err != nil {
		t.Fatal(err)
	}
	_, err = report.fit(len(full) - 1)
	if err == nil || !strings.HasSuffix(err.Error(), fmt.Sprintf("Use at least %d bytes.", len(full))) {
		t.Fatalf("expected minimum of %d bytes, got %v", len(full), err)
	}
}
