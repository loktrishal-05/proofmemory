package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/loktrishal-05/proofmemory/internal/run"
	"github.com/loktrishal-05/proofmemory/internal/security"
)

func TestSavedReportRendering(t *testing.T) {
	dir := filepath.Join("..", "..", "evaluation")
	wantJSON, err := os.ReadFile(filepath.Join(dir, "results.json"))
	if err != nil {
		t.Fatal(err)
	}
	var rows []Row
	if err := json.Unmarshal(wantJSON, &rows); err != nil {
		t.Fatal(err)
	}
	if len(rows) != len(changes) || len(rows) == 0 {
		t.Fatalf("saved report has %d rows for %d cases", len(rows), len(changes))
	}
	normalize := func(s string) string { return strings.ReplaceAll(s, "\r\n", "\n") }
	if got, want := ReportJSON(rows), normalize(string(wantJSON)); got != want {
		t.Errorf("JSON report differs from the saved TypeScript output\nfirst Go row:\n%s", ReportJSON(rows[:1]))
	}
	wantMarkdown, err := os.ReadFile(filepath.Join(dir, "results.md"))
	if err != nil {
		t.Fatal(err)
	}
	if got, want := table(rows), normalize(string(wantMarkdown)); got != want {
		t.Errorf("Markdown report differs from the saved TypeScript output\n%s", got)
	}
}

func TestFilterEnvKeepsOnlyRequiredVariables(t *testing.T) {
	input := []string{
		"Path=tool-directory", "SYSTEMROOT=windows-directory", "TMPDIR=temp-directory",
		"OPENAI_API_KEY=sentinel", "ANTHROPIC_AUTH_TOKEN=sentinel", "AWS_SESSION_TOKEN=sentinel",
		"GH_TOKEN=sentinel", "MEKO_API_KEY=sentinel", "GIT_CONFIG_COUNT=1",
		"Node_Options=--require=unexpected.js", "NODE_PATH=unexpected-path", "MY_PRIVATE_VALUE=sentinel",
	}
	if got, want := filterEnv(input), input[:3]; !reflect.DeepEqual(got, want) {
		t.Errorf("filtered environment = %q, want %q", got, want)
	}
}

func TestGitConfigDoesNotComeFromProject(t *testing.T) {
	for _, entry := range evalGitEnv() {
		if value, found := strings.CutPrefix(entry, "GIT_CONFIG_GLOBAL="); found {
			if value != os.DevNull {
				t.Errorf("Git global config = %q, want %q", value, os.DevNull)
			}
			return
		}
	}
	t.Fatal("missing explicit Git global config")
}

func TestEvalArgumentsBeforeProjectAccess(t *testing.T) {
	for _, tc := range []struct {
		arg     string
		want    string
		wantErr bool
	}{
		{"--help", "Usage: proofmemory-eval [--write]", false},
		{"--dry-run", "Usage: proofmemory-eval [--write]", true},
	} {
		t.Run(tc.arg, func(t *testing.T) {
			out, err := evalProcess(t, tc.arg)
			if (err != nil) != tc.wantErr || !strings.Contains(out, tc.want) {
				t.Fatalf("%s returned %v and %q", tc.arg, err, out)
			}
		})
	}
}

func TestFailureRedactsDiagnostics(t *testing.T) {
	out, err := evalProcess(t, "test-diagnostic")
	if err == nil || strings.Contains(out, "synthetic-private-value") || !strings.Contains(out, "[REDACTED") {
		t.Fatalf("unexpected diagnostic handling, error = %v, redacted = %t", err, strings.Contains(out, "[REDACTED"))
	}
}

func TestReportRedactionKeepsDiagnosticPaths(t *testing.T) {
	const path = `C:\Users\placeholder\fixture\missing.js`
	const secret = "synthetic-private-value"
	options := security.Options{Secrets: []string{secret}, KeepHomePaths: true}
	got := redactText("Cannot import "+path+" with "+secret, options)
	if want := "Cannot import " + path + " with [REDACTED:env]"; got != want {
		t.Fatal("report diagnostic paths or credential redaction differ from the expected output")
	}
}

func TestNodeRejectsOutputBeyondSpawnSyncLimit(t *testing.T) {
	t.Setenv("NODE_OPTIONS", "")
	_, out, err := node(t.TempDir(), []string{"-e", `process.stdout.write('x'.repeat(1024 * 1024 + 1))`})
	if err == nil || !strings.Contains(err.Error(), "maxBuffer") {
		t.Fatalf("oversized Node output was accepted or misreported, size = %d, error = %v", len(out), err)
	}
}

func TestNodeTimeoutIsInconclusive(t *testing.T) {
	cmd := exec.Command("node", "-e", `setInterval(() => {}, 1000)`)
	cmd.Dir = t.TempDir()
	cmd.Env = evalGitEnv()
	check, _, err := nodeCommand(cmd, 500*time.Millisecond)
	if err != nil || check.Exit != nil || check.Detail != "ETIMEDOUT" || check.Status != inconclusive {
		t.Fatalf("timeout check = %+v, error = %v", check, err)
	}
}

func TestCopyTreeRejectsLinkedFixtureFile(t *testing.T) {
	dir := t.TempDir()
	source := filepath.Join(dir, "source")
	if err := os.Mkdir(source, 0700); err != nil {
		t.Fatal(err)
	}
	private := filepath.Join(dir, "private.txt")
	if err := os.WriteFile(private, []byte("synthetic private content"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(private, filepath.Join(source, "linked.txt")); err != nil {
		t.Skipf("cannot create test symlink: %v", err)
	}
	dest := filepath.Join(dir, "dest")
	if err := copyTree(source, dest); err == nil {
		t.Fatal("copyTree accepted a link out of the source tree")
	}
	if _, err := os.Stat(filepath.Join(dest, "linked.txt")); !os.IsNotExist(err) {
		t.Fatalf("linked file was copied: %v", err)
	}
}

func TestOutputReportsRequiresWrite(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "evaluation")
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	seed := "saved report\n"
	want := map[string]string{"results.json": ReportJSON(nil), "results.md": table(nil)}
	for name := range want {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(seed), 0600); err != nil {
			t.Fatal(err)
		}
	}
	checkSaved := func(write bool) {
		t.Helper()
		for name, report := range want {
			if !write {
				report = seed
			}
			got, err := os.ReadFile(filepath.Join(dir, name))
			if err != nil || string(got) != report {
				t.Errorf("%s differs from the expected content, read error = %v", name, err)
			}
		}
	}
	var stdout bytes.Buffer
	if err := outputReports(root, &stdout, false, nil); err != nil {
		t.Fatal(err)
	}
	if got := stdout.String(); got != table(nil) {
		t.Errorf("stdout = %q", got)
	}
	checkSaved(false)
	if err := outputReports(root, io.Discard, true, nil); err != nil {
		t.Fatal(err)
	}
	checkSaved(true)
}

func TestOutputReportsChecksBothTargetsBeforeReplacing(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "evaluation")
	if err := os.MkdirAll(filepath.Join(dir, "results.md"), 0700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "results.json")
	if err := os.WriteFile(path, []byte("saved report"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := outputReports(root, io.Discard, true, nil); err == nil {
		t.Fatal("accepted a directory as a report target")
	}
	got, err := os.ReadFile(path)
	if err != nil || string(got) != "saved report" {
		t.Fatalf("valid report changed when the other target was invalid: %q, %v", got, err)
	}
}

func TestEvalClassifier(t *testing.T) {
	p := run.TestRun{Outcome: "pass", Tests: 1}
	f := run.TestRun{Outcome: "fail", Tests: 1}
	e := run.TestRun{Outcome: "error", Tests: 1}
	s := run.TestRun{Outcome: "pass", Tests: 1, Skipped: 1}
	cases := []struct {
		Exit        *int
		Runs        []run.TestRun
		FailureExit int
		Want        string
	}{
		{intPtr(0), []run.TestRun{p}, 1, pass},
		{intPtr(1), []run.TestRun{f}, 1, assertion},
		{intPtr(3), []run.TestRun{f}, 3, assertion},
		{intPtr(3), []run.TestRun{e}, 3, inconclusive},
		{intPtr(3), []run.TestRun{f, e}, 3, inconclusive},
		{intPtr(0), []run.TestRun{s}, 1, inconclusive},
		{nil, []run.TestRun{f}, 1, inconclusive},
		{intPtr(5), []run.TestRun{}, 3, inconclusive},
		{intPtr(0), []run.TestRun{}, 3, inconclusive},
		{intPtr(5), []run.TestRun{p, e}, 3, inconclusive},
		{intPtr(5), []run.TestRun{p, s}, 3, inconclusive},
		{intPtr(0), []run.TestRun{p, p, p}, 3, pass},
		{intPtr(1), []run.TestRun{f, p}, 1, inconclusive},
		{intPtr(0), []run.TestRun{{Outcome: "pass"}}, 1, inconclusive},
	}
	for i, tc := range cases {
		got := Classify(tc.Exit, tc.Runs, tc.FailureExit)
		if got != tc.Want {
			t.Errorf("case %d: got %q, want %q", i, got, tc.Want)
		}
	}
}

func TestReviewWithoutTypeScriptSources(t *testing.T) {
	root := filepath.Join("..", "..")
	repo := t.TempDir()
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	if err := git(repo, "init", "-q", "--template="); err != nil {
		t.Fatal(err)
	}
	for _, path := range copyPaths {
		from := filepath.Join(root, filepath.FromSlash(path))
		to := filepath.Join(repo, filepath.FromSlash(path))
		if err := copyTree(from, to); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := os.Stat(filepath.Join(repo, "src")); !os.IsNotExist(err) {
		t.Fatalf("unexpected copy of the CLI source tree: %v", err)
	}
	if err := commit(repo, "Base shop"); err != nil {
		t.Fatal(err)
	}
	if err := apply(repo, changes[0].edits); err != nil {
		t.Fatal(err)
	}
	if err := commit(repo, "Trimming regression"); err != nil {
		t.Fatal(err)
	}
	check, err := reviewHead(repo)
	if err != nil {
		t.Fatal(err)
	}
	if check.Status != assertion || check.Exit == nil || *check.Exit != 3 ||
		!reflect.DeepEqual(check.Receipts, []string{"PM-8906035620947ef7"}) {
		t.Fatalf("Go review = %+v", check)
	}
}

func evalProcess(t *testing.T, arg string) (string, error) {
	t.Helper()
	bin, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(bin, "-test.run=^TestEvalProcess$", "--", arg)
	cmd.Dir = t.TempDir()
	if err := os.WriteFile(filepath.Join(cmd.Dir, "package.json"), []byte("{}"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(cmd.Dir, "showcase"), 0700); err != nil {
		t.Fatal(err)
	}
	cmd.Env = append(filterEnv(os.Environ()), "OPENAI_API_KEY=synthetic-private-value")
	out, err := cmd.CombinedOutput()
	return string(out), err
}

func TestEvalProcess(t *testing.T) {
	if len(os.Args) != 4 || os.Args[2] != "--" {
		return
	}
	if os.Args[3] == "test-diagnostic" {
		fail(fmt.Errorf("Git stderr: %s", os.Getenv("OPENAI_API_KEY")), security.EnvironmentSecrets(nil))
	}
	os.Args = []string{"proofmemory-eval", os.Args[3]}
	main()
	os.Exit(0)
}
