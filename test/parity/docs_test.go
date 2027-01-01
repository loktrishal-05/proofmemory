package parity

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

// docsFixture lists the inputs copied into the build's scratch directory.
var docsFixture = []string{
	".proofmemory",
	"docs/img",
	"evaluation/results.json",
	"results",
}

func copyFixture(t *testing.T) string {
	t.Helper()
	source, err := filepath.Abs("../..")
	check(t, err)
	target := t.TempDir()
	for _, entry := range docsFixture {
		from := filepath.Join(source, filepath.FromSlash(entry))
		to := filepath.Join(target, filepath.FromSlash(entry))
		check(t, os.MkdirAll(filepath.Dir(to), 0755))
		if err := copyTree(from, to); err != nil {
			t.Fatalf("copy %s: %v", entry, err)
		}
	}
	return target
}

func copyTree(from, to string) error {
	info, err := os.Stat(from)
	if err != nil {
		return err
	}
	if !info.IsDir() {
		data, err := os.ReadFile(from)
		if err != nil {
			return err
		}
		return os.WriteFile(to, data, info.Mode().Perm())
	}
	if err := os.MkdirAll(to, 0755); err != nil {
		return err
	}
	entries, err := os.ReadDir(from)
	if err != nil {
		return err
	}
	for _, entry := range entries {
		if err := copyTree(filepath.Join(from, entry.Name()), filepath.Join(to, entry.Name())); err != nil {
			return err
		}
	}
	return nil
}

func buildGoDocs(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	binary := filepath.Join(dir, "proofmemory-docs")
	if runtime.GOOS == "windows" {
		binary += ".exe"
	}
	ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
	defer cancel()
	root, err := filepath.Abs("../..")
	check(t, err)
	cmd := exec.CommandContext(ctx, "go", "build", "-o", binary, filepath.Join(root, "cmd", "proofmemory-docs"))
	cmd.Dir = root
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("build proofmemory-docs: %v\n%s", err, out)
	}
	return binary
}

func runGoDocs(t *testing.T, binary, repo string) string {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, binary)
	cmd.Dir = repo
	cmd.Env = append(os.Environ(), "PROOFMEMORY_DOCS_ROOT=")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("proofmemory-docs: %v\n%s", err, out)
	}
	return string(out)
}

func outputFiles(t *testing.T, site string) map[string][]byte {
	t.Helper()
	entries, err := os.ReadDir(site)
	check(t, err)
	files := map[string][]byte{}
	for _, entry := range entries {
		if entry.IsDir() {
			t.Fatalf("unexpected directory in docs/site: %s", entry.Name())
		}
		data, err := os.ReadFile(filepath.Join(site, entry.Name()))
		check(t, err)
		files[entry.Name()] = data
	}
	return files
}

func firstDifference(got, want []byte) string {
	if bytes.Equal(got, want) {
		return ""
	}
	i := 0
	for i < len(got) && i < len(want) && got[i] == want[i] {
		i++
	}
	from := i - 60
	if from < 0 {
		from = 0
	}
	end := func(n int) int {
		if i+60 < n {
			return i + 60
		}
		return n
	}
	return fmt.Sprintf("first difference at byte %d:\n  Go:   %q\n  Node: %q", i,
		string(got[from:end(len(got))]), string(want[from:end(len(want))]))
}

func TestDocsParity(t *testing.T) {
	repo := copyFixture(t)
	binary := buildGoDocs(t)
	out := runGoDocs(t, binary, repo)
	compareRecordedText(t, strings.TrimSpace(out)+"\n", recordedText(t, "stdout"))

	want := make(map[string][]byte)
	for _, name := range []string{"index.html", "slides.html"} {
		// The recording predates the removal of the TypeScript attack tests.
		page := strings.ReplaceAll(recordedText(t, name), "/test/adversarial.test.ts\">Attack tests", "/test/parity\">Attack tests")
		want[name] = []byte(page)
	}
	got := outputFiles(t, filepath.Join(repo, "docs", "site"))
	if len(want) != len(got) {
		t.Errorf("generated %d files, want %d", len(got), len(want))
	}
	for name, expected := range want {
		actual, ok := got[name]
		if !ok {
			t.Errorf("missing generated file %s", name)
			continue
		}
		if !bytes.Equal(actual, expected) {
			t.Errorf("%s differs: %s", name, firstDifference(actual, expected))
		}
	}
}

func TestDocsInvalidInput(t *testing.T) {
	repo := copyFixture(t)
	binary := buildGoDocs(t)
	for _, tc := range []struct{ file, data string }{
		{"evaluation/results.json", "{}"},
		{"evaluation/results.json", "\ufeff[]"},
		{"evaluation/results.json", `[{"id":"O1"}]`},
		{"results/transfer/review-of-bad-branch.json", "{}"},
		{"results/transfer/proof-upgrade.json", `{"original":{"status":"shared"},"replacement":{"status":"verified"}}`},
		{"results/transfer/3-claude-uses-codex-rule.json", "{}"},
		{"results/benchmark/memory-given.json", "{}"},
		{"results/benchmark/runs.jsonl", "null\n"},
	} {
		t.Run(filepath.Base(tc.file), func(t *testing.T) {
			file := filepath.Join(repo, tc.file)
			old, err := os.ReadFile(file)
			check(t, err)
			t.Cleanup(func() { check(t, os.WriteFile(file, old, 0600)) })
			check(t, os.WriteFile(file, []byte(tc.data), 0600))
			env := map[string]string{"PROOFMEMORY_DOCS_ROOT": repo, "GIT_CEILING_DIRECTORIES": filepath.Dir(repo)}
			got := demoRun(t, repo, binary, nil, env)
			compareRecordedText(t, fmt.Sprintln(got.code), recordedText(t, "exit"))
		})
	}
}
