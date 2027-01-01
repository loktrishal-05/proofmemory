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

func TestSavedPagesUseGoCommands(t *testing.T) {
	b := builder{root: filepath.Join("..", "..")}
	page, slides, _ := b.run()
	for _, sample := range []struct {
		name string
		html string
	}{
		{"index.html", page},
		{"slides.html", slides},
	} {
		old, err := os.ReadFile(filepath.Join(b.root, "docs", "site", sample.name))
		if err != nil {
			t.Fatal(err)
		}
		commands := strings.NewReplacer(
			"node demo/brief.ts", "proofmemory-demo brief",
			"node demo/handoff.ts", "proofmemory-demo handoff",
			"node demo/proof-upgrade.ts", "proofmemory-demo upgrade",
			"node benchmark/continuation/run.ts --dry-run", "proofmemory-bench continuation --dry-run",
			"npm run demo", "proofmemory-demo gate",
			"node docs/build.ts", "proofmemory-docs",
			"/test/adversarial.test.ts\">Attack tests", "/test/parity\">Attack tests",
		)
		if got, want := sample.html, commands.Replace(strings.ReplaceAll(string(old), "\r\n", "\n")); got != want {
			t.Errorf("%s differs from the saved page after command substitutions", sample.name)
		}
	}
}
