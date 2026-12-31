package parity

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"
)

// evalRoot is the repository root, two levels above test/parity.
func evalRoot(t *testing.T) string {
	t.Helper()
	root, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	return root
}

// evalEnv allows both runners to locate their tools and temporary directories.
func evalEnv() []string {
	var env []string
	for _, entry := range os.Environ() {
		name, _, _ := strings.Cut(entry, "=")
		switch strings.ToUpper(name) {
		case "PATH", "PATHEXT", "SYSTEMROOT", "WINDIR", "TEMP", "TMP", "TMPDIR":
			env = append(env, entry)
		}
	}
	return env
}

type evalOutcome struct {
	json []byte
	md   []byte
	err  error
	out  []byte
}

// evalFixture lets each runner write its reports in its own scratch project.
func evalFixture(t *testing.T, root string) string {
	t.Helper()
	scratch := t.TempDir()
	for _, path := range []string{"package.json", "src", "showcase", ".proofmemory/ledger.jsonl", "evaluation/run.ts"} {
		if err := evalCopyAll(filepath.Join(root, path), filepath.Join(scratch, path)); err != nil {
			t.Fatal(err)
		}
	}
	return scratch
}

func runEval(scratch, name string, args ...string) evalOutcome {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Dir = scratch
	cmd.Env = evalEnv()
	cmd.WaitDelay = 5 * time.Second
	out, err := cmd.CombinedOutput()
	res := evalOutcome{err: err, out: out}
	if ctx.Err() != nil {
		res.err = ctx.Err()
	}
	if res.err != nil {
		return res
	}
	res.json, res.err = os.ReadFile(filepath.Join(scratch, "evaluation", "results.json"))
	if res.err == nil {
		res.md, res.err = os.ReadFile(filepath.Join(scratch, "evaluation", "results.md"))
	}
	return res
}

func evalCopyAll(from, to string) error {
	info, err := os.Stat(from)
	if err != nil {
		return err
	}
	if !info.IsDir() {
		data, err := os.ReadFile(from)
		if err != nil {
			return err
		}
		if err := os.MkdirAll(filepath.Dir(to), 0755); err != nil {
			return err
		}
		return os.WriteFile(to, data, info.Mode().Perm())
	}
	entries, err := os.ReadDir(from)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(to, 0755); err != nil {
		return err
	}
	for _, entry := range entries {
		if err := evalCopyAll(filepath.Join(from, entry.Name()), filepath.Join(to, entry.Name())); err != nil {
			return err
		}
	}
	return nil
}

var evalTiming = regexp.MustCompile(`(?m)^(      "ms": )[0-9]+,$`)
var evalCell = regexp.MustCompile(`^(blocked-inconclusive|blocked-by-assertion|pass) \([0-9]+\)$`)

// withoutTimings blanks the measured milliseconds, the only part of the report
// that legitimately differs between two runs.
func withoutTimings(name string, data []byte) string {
	if strings.HasSuffix(name, ".json") {
		return evalTiming.ReplaceAllString(string(data), `${1}0,`)
	}
	lines := strings.Split(string(data), "\n")
	for i, line := range lines {
		if cells := strings.Split(line, " | "); len(cells) == 6 && strings.HasPrefix(line, "| ") {
			for col := 1; col <= 3; col++ {
				cells[col] = evalCell.ReplaceAllString(cells[col], `$1 (0)`)
			}
			lines[i] = strings.Join(cells, " | ")
		}
	}
	return strings.Join(lines, "\n")
}

func TestEvalTimingNormalizationPreservesReportText(t *testing.T) {
	const row = "| O1 | pass (1) | pass (2) | pass (3) | - | Observed pass (10) |\n"
	const duration = "| O1 | pass (4) | pass (5) | pass (6) | - | Observed pass (10) |\n"
	const text = "| O1 | pass (4) | pass (5) | pass (6) | - | Observed pass (11) |\n"
	first := withoutTimings("results.md", []byte(row))
	if first != withoutTimings("results.md", []byte(duration)) {
		t.Error("timing-only changes affect the comparison")
	}
	if first == withoutTimings("results.md", []byte(text)) {
		t.Error("a change to the comparison text was masked as timing")
	}
}

// TestEvalReportParity runs node evaluation/run.ts and the Go command side by
// side in scratch copies of the project and requires identical outcomes,
// receipt lists, details and report text apart from measured milliseconds.
func TestEvalReportParity(t *testing.T) {
	if testing.Short() {
		t.Skip("runs the full shop evaluation twice")
	}
	root := evalRoot(t)
	goBin := filepath.Join(t.TempDir(), "proofmemory-eval")
	if runtime.GOOS == "windows" {
		goBin += ".exe"
	}
	build := exec.Command("go", "build", "-o", goBin, "./cmd/proofmemory-eval")
	build.Dir = root
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build evaluator: %v: %s", err, out)
	}
	nodeRoot, goRoot := evalFixture(t, root), evalFixture(t, root)
	var node, goRes evalOutcome
	var wg sync.WaitGroup
	wg.Go(func() { node = runEval(nodeRoot, "node", "evaluation/run.ts") })
	wg.Go(func() { goRes = runEval(goRoot, goBin, "--write") })
	wg.Wait()
	if node.err != nil {
		t.Fatalf("node evaluation/run.ts: %v: %s", node.err, node.out)
	}
	if goRes.err != nil {
		t.Fatalf("go proofmemory-eval: %v: %s", goRes.err, goRes.out)
	}
	for _, name := range []string{"results.json", "results.md"} {
		want, got := node.json, goRes.json
		if strings.HasSuffix(name, ".md") {
			want, got = node.md, goRes.md
		}
		if len(want) == 0 || len(got) == 0 {
			t.Fatalf("%s missing: node %d bytes, go %d bytes", name, len(want), len(got))
		}
		wantText := withoutTimings(name, want)
		gotText := withoutTimings(name, got)
		if wantText == gotText {
			continue
		}
		t.Errorf("%s differs between TypeScript and Go:%s", name, evalLineDiff(wantText, gotText))
	}
}

func evalLineDiff(want, got string) string {
	wantLines := strings.Split(want, "\n")
	gotLines := strings.Split(got, "\n")
	var b strings.Builder
	for i := 0; i < len(wantLines) || i < len(gotLines); i++ {
		var w, g string
		if i < len(wantLines) {
			w = wantLines[i]
		}
		if i < len(gotLines) {
			g = gotLines[i]
		}
		if w != g {
			fmt.Fprintf(&b, "\nline %d:\n  node: %s\n  go:   %s", i+1, w, g)
		}
	}
	return b.String()
}
