package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestFindRootFromSavedFiles(t *testing.T) {
	root := t.TempDir()
	for _, path := range []string{"docs/nested", "results/benchmark"} {
		if err := os.MkdirAll(filepath.Join(root, filepath.FromSlash(path)), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PROOFMEMORY_DOCS_ROOT", "")
	t.Chdir(filepath.Join(root, "docs", "nested"))
	got, err := findRoot()
	if err != nil || got != root {
		t.Fatalf("findRoot = %q, %v, want %q", got, err, root)
	}
}

func TestSavedPages(t *testing.T) {
	b := builder{root: filepath.Join("..", "..")}
	page, slides, _ := b.run()
	for name, generated := range map[string]string{"index.html": page, "slides.html": slides} {
		saved, err := os.ReadFile(filepath.Join(b.root, "docs", "site", name))
		if err != nil {
			t.Fatal(err)
		}
		if generated != strings.ReplaceAll(string(saved), "\r\n", "\n") {
			t.Errorf("%s differs from the generated output", name)
		}
	}
	if got := strings.Count(slides, "<section>"); got != 12 {
		t.Errorf("got %d slides, want 12", got)
	}
	if !strings.Contains(page, "The shared task brief") || strings.Contains(slides, "The shared task brief") {
		t.Error("the shared task brief belongs on the page only")
	}
}

func TestBuildRequiresSavedResults(t *testing.T) {
	root := t.TempDir()
	source := filepath.Join("..", "..")
	for _, path := range []string{
		ledgerPath,
		"results/transfer/3-claude-uses-codex-rule.json",
		"results/transfer/4-codex-searches-meko-itself.json",
	} {
		data, err := os.ReadFile(filepath.Join(source, path))
		if err != nil {
			t.Fatal(err)
		}
		target := filepath.Join(root, path)
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(target, data, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PROOFMEMORY_DOCS_ROOT", root)
	if err := build(); err == nil || !strings.Contains(err.Error(), "round4.jsonl") {
		t.Fatalf("build with missing round 4 results = %v", err)
	}
	if _, err := os.Stat(filepath.Join(root, "docs", "site")); !os.IsNotExist(err) {
		t.Fatalf("output directory after failed build: %v", err)
	}
}
