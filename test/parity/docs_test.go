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

// docsFixture is the input of docs/build.ts and cmd/proofmemory-docs. The
// temporary copy includes the private ledger the build reads, only inside
// the test's own directory.
var docsFixture = []string{
	".proofmemory",
	"docs/build.ts",
	"docs/img",
	"evaluation/results.json",
	"results",
	"src",
}

func copyFixture(t *testing.T, includeReference bool) string {
	t.Helper()
	source, err := filepath.Abs("../..")
	check(t, err)
	target := t.TempDir()
	for _, entry := range docsFixture {
		if !includeReference && (entry == "src" || entry == "docs/build.ts") {
			continue
		}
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

func runNodeDocs(t *testing.T, repo string) string {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "node", "docs/build.ts")
	cmd.Dir = repo
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("node docs/build.ts: %v\n%s", err, out)
	}
	return string(out)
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
	nodeRepo := copyFixture(t, true)
	goRepo := copyFixture(t, false)

	binary := buildGoDocs(t)
	nodeOut := runNodeDocs(t, nodeRepo)
	goOut := runGoDocs(t, binary, goRepo)
	if strings.TrimSpace(nodeOut) != strings.TrimSpace(goOut) {
		t.Errorf("console output differs:\n  Go:   %q\n  Node: %q", goOut, nodeOut)
	}

	want := outputFiles(t, filepath.Join(nodeRepo, "docs", "site"))
	got := outputFiles(t, filepath.Join(goRepo, "docs", "site"))
	for _, name := range []string{"index.html", "slides.html"} {
		if _, ok := want[name]; !ok {
			t.Fatalf("node did not write %s", name)
		}
		if _, ok := got[name]; !ok {
			t.Fatalf("go did not write %s", name)
		}
	}
	if len(want) != len(got) {
		t.Errorf("output file sets differ: Node %d files, Go %d files", len(want), len(got))
	}
	for name, expected := range want {
		expected = []byte(strings.NewReplacer(
			"node demo/brief.ts", "proofmemory-demo brief",
			"node demo/handoff.ts", "proofmemory-demo handoff",
			"node demo/proof-upgrade.ts", "proofmemory-demo upgrade",
			"node benchmark/continuation/run.ts --dry-run", "proofmemory-bench continuation --dry-run",
			"npm run demo", "proofmemory-demo gate",
			"node docs/build.ts", "proofmemory-docs",
		).Replace(string(expected)))
		actual, ok := got[name]
		if !ok {
			t.Errorf("Go did not write %s", name)
			continue
		}
		if !bytes.Equal(actual, expected) {
			t.Errorf("%s differs (%d bytes in Go, %d bytes in Node): %s", name, len(actual), len(expected), firstDifference(actual, expected))
			continue
		}
		t.Logf("%s is byte-identical after the command substitutions (%d bytes)", name, len(actual))
	}
	for name := range got {
		if _, ok := want[name]; !ok {
			t.Errorf("Go wrote unexpected file %s", name)
		}
	}
}

func TestDocsInvalidInput(t *testing.T) {
	repo := copyFixture(t, true)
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
			ts := demoRun(t, repo, "node", []string{"docs/build.ts"}, env)
			goRun := demoRun(t, repo, binary, nil, env)
			if ts.code != 1 || goRun.code != ts.code {
				t.Fatalf("invalid evidence: Node exit %d, Go exit %d", ts.code, goRun.code)
			}
		})
	}
}
