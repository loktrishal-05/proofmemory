package parity

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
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

// evalEnv allows the evaluator to locate its tools and temporary directories.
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

// evalFixture lets the evaluator write its reports in a scratch project.
func evalFixture(t *testing.T, root string) string {
	t.Helper()
	scratch := t.TempDir()
	check(t, os.Mkdir(filepath.Join(scratch, "evaluation"), 0755))
	for _, path := range []string{"package.json", "showcase", ".proofmemory/ledger.jsonl"} {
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
var evalDetailLine = regexp.MustCompile(`(?m)^      "detail": ".*"$`)
var evalPathSeparators = strings.NewReplacer(`\\`, "/", `\`, "/")
var evalWorktreeSuffix = regexp.MustCompile(`^[a-zA-Z0-9]{0,6}$`)

func normalizeEvalImportDiagnostic(line, tempDir string) string {
	const field = `      "detail": `
	const missing = `"Cannot find module 'showcase/src/api/missing.js' imported from `
	const importerPath = "showcase/src/api/customers.js"
	var detail string
	if err := json.Unmarshal([]byte(strings.TrimPrefix(line, field)), &detail); err != nil {
		return line
	}
	importer, ok := strings.CutPrefix(evalPathSeparators.Replace(detail), missing)
	if !ok || importer == "" {
		return line
	}
	if path, complete := strings.CutSuffix(importer, `"`); complete {
		if path != importerPath {
			return line
		}
	} else if !strings.HasPrefix(importerPath, importer) && !truncatedEvalWorktree(importer, tempDir, importerPath) {
		return line
	}
	return fmt.Sprintf("%s%q", field, missing+importerPath+`"`)
}

func truncatedEvalWorktree(importer, tempDir, importerPath string) bool {
	prefix := filepath.ToSlash(filepath.Join(tempDir, "proofmemory-"))
	if filepath.IsAbs(filepath.FromSlash(importer)) && strings.HasPrefix(prefix, importer) {
		return true
	}
	suffix, ok := strings.CutPrefix(importer, prefix)
	if !ok {
		return false
	}
	random, path, hasPath := strings.Cut(suffix, "/")
	if !evalWorktreeSuffix.MatchString(random) {
		return false
	}
	return !hasPath || len(random) == 6 && strings.HasPrefix("tree/"+importerPath, path)
}

// normalizeEvalReport ignores measured milliseconds and uses slashes for
// fixture paths in JSON diagnostics.
func normalizeEvalReport(name string, data []byte) string {
	report := string(data)
	if strings.HasSuffix(name, ".json") {
		report = evalTiming.ReplaceAllString(report, `${1}0,`)
		tempDir := os.TempDir()
		if real, err := filepath.EvalSymlinks(tempDir); err == nil {
			tempDir = real
		}
		return evalDetailLine.ReplaceAllStringFunc(report, func(line string) string {
			return normalizeEvalImportDiagnostic(line, tempDir)
		})
	}
	lines := strings.Split(report, "\n")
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
	first := normalizeEvalReport("results.md", []byte(row))
	if first != normalizeEvalReport("results.md", []byte(duration)) {
		t.Error("timing-only changes affect the comparison")
	}
	if first == normalizeEvalReport("results.md", []byte(text)) {
		t.Error("a change to the comparison text was masked as timing")
	}
	crlf := strings.ReplaceAll(row, "\n", "\r\n")
	if first == normalizeEvalReport("results.md", []byte(crlf)) {
		t.Error("CRLF report output matched the LF recording")
	}
}

// TestEvalReportParity checks the shop evaluation against its recorded reports.
func TestEvalReportParity(t *testing.T) {
	if testing.Short() {
		t.Skip("runs the full shop evaluation")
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
	goRes := runEval(evalFixture(t, root), goBin, "--write")
	if goRes.err != nil {
		t.Fatalf("go proofmemory-eval: %v: %s", goRes.err, goRes.out)
	}
	for _, name := range []string{"results.json", "results.md"} {
		got := goRes.json
		if strings.HasSuffix(name, ".md") {
			got = goRes.md
		}
		saved, err := os.ReadFile(filepath.Join(root, "evaluation", name))
		check(t, err)
		wantText := normalizeEvalReport(name, saved)
		gotText := normalizeEvalReport(name, got)
		if wantText == gotText {
			continue
		}
		t.Errorf("%s differs from the recording:%s", name, evalLineDiff(wantText, gotText))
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
			fmt.Fprintf(&b, "\nline %d:\n  want: %s\n  go:   %s", i+1, w, g)
		}
	}
	return b.String()
}
