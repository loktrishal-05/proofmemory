package parity

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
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

// evalEnv returns the environment evaluation/run.ts keeps for its own process:
// no GIT_*, MEKO_* or NODE_OPTIONS inherited from the caller.
func evalEnv() []string {
	env := []string{}
	for _, entry := range os.Environ() {
		name, _, _ := strings.Cut(entry, "=")
		upper := strings.ToUpper(name)
		if strings.HasPrefix(upper, "GIT_") || strings.HasPrefix(upper, "MEKO_") || upper == "NODE_OPTIONS" {
			continue
		}
		env = append(env, entry)
	}
	return env
}

type evalOutcome struct {
	json []byte
	md   []byte
	err  error
	out  []byte
}

// runEval copies the shop and the two runners into a scratch project and runs
// it there, so neither runner can overwrite evaluation/results.* in the
// working tree. The copy keeps evaluation/no-gitconfig if the repository has one.
func runEval(t *testing.T, root, name string, args []string, timeout time.Duration) evalOutcome {
	t.Helper()
	scratch := t.TempDir()
	for _, name := range []string{"package.json"} {
		data, err := os.ReadFile(filepath.Join(root, name))
		if err != nil {
			t.Fatal(err)
		}
		if err := os.MkdirAll(filepath.Join(scratch, "evaluation"), 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(scratch, name), data, 0644); err != nil {
			t.Fatal(err)
		}
	}
	for _, dir := range []string{"src", "showcase", filepath.Join(".proofmemory", "ledger.jsonl"), filepath.Join("evaluation", "run.ts")} {
		if err := evalCopyAll(filepath.Join(root, dir), filepath.Join(scratch, dir)); err != nil {
			t.Fatal(err)
		}
	}
	if data, err := os.ReadFile(filepath.Join(root, "evaluation", "no-gitconfig")); err == nil {
		if err := os.WriteFile(filepath.Join(scratch, "evaluation", "no-gitconfig"), data, 0644); err != nil {
			t.Fatal(err)
		}
	}
	if !filepath.IsAbs(name) {
		if found, err := exec.LookPath(name); err == nil {
			name = found
		}
	}
	cmd := exec.Command(name, args...)
	cmd.Dir = scratch
	cmd.Env = evalEnv()
	var out bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &out
	if err := cmd.Start(); err != nil {
		return evalOutcome{err: err, out: out.Bytes()}
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	var err error
	select {
	case err = <-done:
	case <-time.After(timeout):
		_ = cmd.Process.Kill()
		<-done
		t.Fatalf("%s timed out after %s: %s", name, timeout, out.String())
	}
	res := evalOutcome{err: err, out: out.Bytes()}
	if err != nil {
		return res
	}
	res.json, _ = os.ReadFile(filepath.Join(scratch, "evaluation", "results.json"))
	res.md, _ = os.ReadFile(filepath.Join(scratch, "evaluation", "results.md"))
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

var (
	evalTiming = regexp.MustCompile(`"(ms)": [0-9]+`)
	evalCell   = regexp.MustCompile(`(blocked-inconclusive|blocked-by-assertion|pass) \([0-9]+\)`)
)

// withoutTimings blanks the measured milliseconds, the only part of the report
// that legitimately differs between two runs.
func withoutTimings(name string, data []byte) string {
	if strings.HasSuffix(name, ".json") {
		return evalTiming.ReplaceAllString(string(data), `"$1": 0`)
	}
	return evalCell.ReplaceAllString(string(data), `$1 (0)`)
}

// TestEvalClassifierParity runs evaluation/run.test.ts and the Go classifier
// on the same table of inputs and compares the statuses.
func TestEvalClassifierParity(t *testing.T) {
	root := evalRoot(t)
	out := t.TempDir()
	mod := scratchRoot(t, root)
	pkg := filepath.Join(mod, "classifyprobe")
	if err := os.MkdirAll(pkg, 0755); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"eval.go", "proc_windows.go", "proc_unix.go"} {
		data, err := os.ReadFile(filepath.Join(root, "cmd", "proofmemory-eval", name))
		if err != nil {
			t.Fatal(err)
		}
		// The CLI entry point is replaced by the probe's main.
		if name == "eval.go" {
			src := string(data)
			start := strings.Index(src, "func main() {")
			end := strings.Index(src[start:], "\nfunc fail(")
			if start < 0 || end < 0 {
				t.Fatal("cannot locate main in eval.go")
			}
			src = src[:start] + src[start+end+1:]
			src += "\nfunc main() { runProbe() }\n"
			data = []byte(src)
		}
		if err := os.WriteFile(filepath.Join(pkg, name), data, 0644); err != nil {
			t.Fatal(err)
		}
	}
	const probe = `package main

import (
	"fmt"

	"github.com/loktrishal-05/proofmemory/internal/run"
)

func runProbe() {
	p := run.TestRun{Outcome: "pass", Tests: 1}
	f := run.TestRun{Outcome: "fail", Tests: 1}
	e := run.TestRun{Outcome: "error", Tests: 1, Detail: "Timed out"}
	s := run.TestRun{Outcome: "pass", Tests: 1, Skipped: 1}
	row := func(v ...string) {
		for _, status := range v {
			fmt.Println(status)
		}
	}
	row(Classify(intPtr(0), []run.TestRun{p}))
	row(Classify(intPtr(1), []run.TestRun{f}))
	row(Classify(intPtr(3), []run.TestRun{f}, 3))
	row(Classify(intPtr(3), []run.TestRun{e}, 3))
	row(Classify(intPtr(3), []run.TestRun{f, e}, 3))
	row(Classify(intPtr(0), []run.TestRun{s}))
	row(Classify(nil, []run.TestRun{f}))
	row(Classify(intPtr(5), nil, 3))
	row(Classify(intPtr(0), nil, 3))
	row(Classify(intPtr(5), []run.TestRun{p, e}, 3))
	row(Classify(intPtr(5), []run.TestRun{p, s}, 3))
	row(Classify(intPtr(0), []run.TestRun{p, p, p}, 3))
}
`
	if err := os.WriteFile(filepath.Join(pkg, "main.go"), []byte(probe), 0644); err != nil {
		t.Fatal(err)
	}
	goBin := filepath.Join(out, "classify")
	if runtime.GOOS == "windows" {
		goBin += ".exe"
	}
	if err := evalGo(t, mod, "build", "-o", goBin, "./classifyprobe"); err != nil {
		t.Fatal(err)
	}
	goOut, err := evalCommand(out, goBin)
	if err != nil {
		t.Fatalf("classify probe: %v: %s", err, goOut)
	}
	nodeScript := `import { classify } from './evaluation/run.ts';
const pass = { outcome: 'pass', tests: 1, skipped: 0, detail: '' };
const fail = { ...pass, outcome: 'fail' };
const error = { ...pass, outcome: 'error', detail: 'Timed out' };
const cases = [
  [0, [pass]], [1, [fail]], [3, [fail], 3], [3, [error], 3], [3, [fail, error], 3],
  [0, [{ ...pass, skipped: 1 }]], [null, [fail]], [5, [], 3], [0, [], 3], [5, [pass, error], 3],
  [5, [pass, { ...pass, skipped: 1 }], 3], [0, [pass, pass, pass], 3],
];
for (const [exit, runs, failureExit] of cases) {
  console.log(failureExit === undefined ? classify(exit, runs) : classify(exit, runs, failureExit));
}
`
	tsFile := filepath.Join(root, "evaluation", "run.ts")
	if _, err := os.Stat(tsFile); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(out, "cases.mjs"), []byte(nodeScript), 0644); err != nil {
		t.Fatal(err)
	}
	for _, dir := range []string{"src", "evaluation", "showcase", filepath.Join(".proofmemory", "ledger.jsonl")} {
		if err := evalCopyAll(filepath.Join(root, dir), filepath.Join(out, dir)); err != nil {
			t.Fatal(err)
		}
	}
	nodeOut, err := evalCommand(out, "node", "cases.mjs")
	if err != nil {
		t.Fatalf("node probe: %v: %s", err, nodeOut)
	}
	if goOut != nodeOut {
		t.Fatalf("classify parity failed; go: %q node: %q", goOut, nodeOut)
	}
}

// scratchRoot makes a temporary root of the module that shares the working
// tree's internal packages, so probe packages can be built without writing
// into the working tree.
func scratchRoot(t *testing.T, root string) string {
	t.Helper()
	dir := t.TempDir()
	mod, err := os.ReadFile(filepath.Join(root, "go.mod"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "go.mod"), mod, 0644); err != nil {
		t.Fatal(err)
	}
	link := func(name string) {
		p := filepath.Join(dir, name)
		if err := os.Symlink(filepath.Join(root, name), p); err != nil {
			t.Skipf("cannot link %s into the probe module: %v", name, err)
		}
	}
	link("internal")
	return dir
}

func evalGo(t *testing.T, root string, args ...string) error {
	t.Helper()
	cmd := exec.Command("go", args...)
	cmd.Dir = root
	var out bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &out
	if err := cmd.Run(); err != nil {
		t.Fatalf("go %v: %v: %s", args, err, out.String())
	}
	return nil
}

func evalCommand(dir, name string, args ...string) (string, error) {
	cmd := exec.Command(name, args...)
	cmd.Dir = dir
	cmd.Env = evalEnv()
	out, err := cmd.CombinedOutput()
	return string(out), err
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
	if err := evalGo(t, root, "build", "-o", goBin, "./cmd/proofmemory-eval"); err != nil {
		t.Fatal(err)
	}
	// cmd.Env replaces the whole environment; Windows needs SystemRoot to
	// create temporary directories.
	canonical, err := filepath.EvalSymlinks(goBin)
	if err != nil {
		t.Fatal(err)
	}
	const timeout = 20 * time.Minute
	var node, goRes evalOutcome
	var wg sync.WaitGroup
	wg.Add(2)
	go func() { defer wg.Done(); node = runEval(t, root, "node", []string{"evaluation/run.ts"}, timeout) }()
	go func() { defer wg.Done(); goRes = runEval(t, root, canonical, nil, timeout) }()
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
			b.WriteString("\nline " + strconv.Itoa(i+1) + ":\n  node: " + w + "\n  go:   " + g)
		}
	}
	return b.String()
}
