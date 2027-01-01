package parity

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/loktrishal-05/proofmemory/cmd/proofmemory-bench/agents"
	"github.com/loktrishal-05/proofmemory/cmd/proofmemory-bench/continuation"
	"github.com/loktrishal-05/proofmemory/cmd/proofmemory-bench/setup"
	"github.com/loktrishal-05/proofmemory/cmd/proofmemory-bench/tasks"
	"github.com/loktrishal-05/proofmemory/internal/jsjson"
	"github.com/loktrishal-05/proofmemory/internal/run"
)

type benchCmdResult struct {
	code   int
	stdout string
	stderr string
}

func benchRepoRoot(t *testing.T) string {
	t.Helper()
	for _, candidate := range []string{filepath.Join("..", ".."), "."} {
		abs, err := filepath.Abs(candidate)
		if err != nil {
			continue
		}
		if info, err := os.Stat(filepath.Join(abs, "go.mod")); err == nil && !info.IsDir() {
			return abs
		}
	}
	t.Fatal("could not locate repository root")
	return ""
}

func benchGoBinary(t *testing.T, repoRoot string) string {
	t.Helper()
	if env := strings.TrimSpace(os.Getenv("PROOFMEMORY_BENCH_GO_BIN")); env != "" {
		abs, err := filepath.Abs(env)
		if err != nil {
			t.Fatalf("resolve PROOFMEMORY_BENCH_GO_BIN: %v", err)
		}
		return abs
	}
	goBin, err := exec.LookPath("go")
	if err != nil {
		t.Fatalf("go not found: %v", err)
	}
	name := "proofmemory-bench"
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	out := filepath.Join(t.TempDir(), name)
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, goBin, "build", "-o", out, "./cmd/proofmemory-bench")
	cmd.Dir = repoRoot
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		t.Fatalf("build proofmemory-bench: %v\n%s", err, stderr.String())
	}
	return out
}

func benchExec(t *testing.T, dir string, timeout time.Duration, exe string, args ...string) benchCmdResult {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, exe, args...)
	cmd.Dir = dir
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err := cmd.Run()
	code := 0
	if err != nil {
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) {
			code = exitErr.ExitCode()
		} else {
			t.Fatalf("exec %s %v in %s failed: %v", exe, args, dir, err)
		}
	}
	return benchCmdResult{code: code, stdout: stdout.String(), stderr: stderr.String()}
}

func benchSnapshotDir(t *testing.T, dir string) string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("readdir %s: %v", dir, err)
	}
	var parts []string
	for _, entry := range entries {
		info, err := entry.Info()
		if err != nil {
			t.Fatalf("stat %s/%s: %v", dir, entry.Name(), err)
		}
		parts = append(parts, entry.Name()+"="+info.ModTime().UTC().Format(time.RFC3339Nano))
	}
	return strings.Join(parts, "\n")
}

func benchCopyPath(t *testing.T, src, dst string) {
	t.Helper()
	info, err := os.Stat(src)
	if err != nil {
		t.Fatalf("stat %s: %v", src, err)
	}
	if !info.IsDir() {
		if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
			t.Fatalf("mkdir parent of %s: %v", dst, err)
		}
		data, err := os.ReadFile(src)
		if err != nil {
			t.Fatalf("read %s: %v", src, err)
		}
		if err := os.WriteFile(dst, data, 0o644); err != nil {
			t.Fatalf("write %s: %v", dst, err)
		}
		return
	}
	if err := filepath.WalkDir(src, func(p string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		rel, err := filepath.Rel(src, p)
		if err != nil {
			return err
		}
		target := filepath.Join(dst, rel)
		if d.IsDir() {
			return os.MkdirAll(target, 0o755)
		}
		if d.Type()&fs.ModeSymlink != 0 {
			return nil
		}
		data, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		return os.WriteFile(target, data, 0o644)
	}); err != nil {
		t.Fatalf("copy %s to %s: %v", src, dst, err)
	}
}

func TestBenchRefusalParity(t *testing.T) {
	repoRoot := benchRepoRoot(t)
	goBin := benchGoBinary(t, repoRoot)
	cases := []struct {
		name   string
		prefix []string
		args   [][]string
	}{
		{"round3-refusal", nil, [][]string{
			{}, {"--round", "3"}, {"--dry-run", "--execute"}, {"--dry-run", "--agent", "claude"},
			{"--dry-run", "--only", "times"}, {"--dry-run", "--repeats", "1"}, {"--dry-run", "--report"},
		}},
		{"continuation-refusal", []string{"continuation"}, [][]string{
			{}, {"--execute", "--dry-run"}, {"--report", "--execute"}, {"--execute", "--repeats", "3"},
		}},
	}
	for _, tc := range cases {
		for _, args := range tc.args {
			want := nextRecordedObject(t, tc.name)
			cmd := append(slices.Clone(tc.prefix), args...)
			got := benchExec(t, repoRoot, 30*time.Second, goBin, cmd...)
			if got.code != int(want.Get("exit").(float64)) || strings.TrimSpace(got.stderr) != want.String("error") {
				t.Errorf("%v: got exit %d and %q, want %s", cmd, got.code, got.stderr, jsjson.Stringify(want, 0))
			}
		}
	}
}

func TestBenchRestrictedPathParity(t *testing.T) {
	dir := t.TempDir()
	env := []string{"PATH=" + dir, "SystemRoot=" + os.Getenv("SystemRoot")}
	got := agents.Start([]string{"git", "--version"}, dir, "", env, 10*time.Second)
	ran := got.Code != nil && *got.Code == 0
	compareRecordedText(t, fmt.Sprintln(ran), recordedText(t, "lookup"))
}

func TestBenchExistingWorkspaceParity(t *testing.T) {
	for _, existing := range []string{"repo", "root"} {
		t.Run(existing, func(t *testing.T) {
			dir := t.TempDir()
			rel := existing + "/work.mjs"
			writeFixture(t, dir, rel, "original")
			want := strings.TrimSpace(recordedText(t, "workspace"))
			if _, err := continuation.Prepare("", dir, "new", false); want != "EEXIST" || !errors.Is(err, os.ErrExist) {
				t.Errorf("workspace creation got %v, want %s", err, want)
			}
			got, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(rel)))
			check(t, err)
			compareRecordedText(t, string(got), recordedText(t, "work.txt"))
		})
	}
}

func TestBenchRound3DryRunParity(t *testing.T) {
	repoRoot := benchRepoRoot(t)
	goBin := benchGoBinary(t, repoRoot)

	resultsDir := filepath.Join(repoRoot, "results", "benchmark")
	before := benchSnapshotDir(t, resultsDir)

	goRes := benchExec(t, repoRoot, 3*time.Minute, goBin, "--dry-run")
	if goRes.code != 0 {
		t.Fatalf("go dry-run failed (%d): %s", goRes.code, goRes.stderr)
	}
	if after := benchSnapshotDir(t, resultsDir); after != before {
		t.Fatalf("results/benchmark changed during dry-run:\nbefore:\n%s\nafter:\n%s", before, after)
	}

	goOut := goRes.stdout
	compareRecordedText(t, goOut, recordedText(t, "dry-run"))
	if !strings.HasSuffix(strings.TrimSpace(goOut), "Planned jobs: 120") {
		t.Fatalf("expected Planned jobs: 120, got:\n%s", goOut)
	}
}

func TestBenchReportParity(t *testing.T) {
	repoRoot := benchRepoRoot(t)
	goBin := benchGoBinary(t, repoRoot)

	goDir := t.TempDir()
	shared := []string{
		"package.json",
		"results/benchmark/meko-order.json",
		"results/benchmark/memory-given.json",
		"results/benchmark/runs.jsonl",
		"results/benchmark/round3.jsonl",
	}
	for _, rel := range shared {
		src := filepath.Join(repoRoot, filepath.FromSlash(rel))
		benchCopyPath(t, src, filepath.Join(goDir, filepath.FromSlash(rel)))
	}

	compareReports := func(t *testing.T) {
		t.Helper()
		goRes := benchExec(t, goDir, 60*time.Second, goBin, "--report")
		if goRes.code != 0 {
			t.Fatalf("go --report failed (%d): %s", goRes.code, goRes.stderr)
		}
		for _, name := range []string{"summary.md", "round3-summary.md"} {
			goBytes, err := os.ReadFile(filepath.Join(goDir, "results", "benchmark", name))
			if err != nil {
				t.Fatal(err)
			}
			compareRecordedText(t, string(goBytes), recordedText(t, name))
		}
	}
	t.Run("saved-runs", compareReports)

	attempt := func(condition string, repeat int, follows, finished bool, agent string, code *string) string {
		var codeVal any
		if code != nil {
			codeVal = *code
		}
		return jsjson.Stringify(jsjson.New(
			"key", "round 3/times/"+condition+"/"+agent+"/"+string(rune('0'+repeat)),
			"round", float64(3),
			"task", "times",
			"kind", "stale rule",
			"condition", condition,
			"agent", agent,
			"repeat", float64(repeat),
			"finished", finished,
			"follows", follows,
			"code", codeVal,
			"works", true,
			"seconds", float64(2),
			"inputTokens", float64(10),
			"outputTokens", float64(5),
		), 0)
	}
	defaultCode := "export default 1"
	lines := []string{
		attempt("no memory", 1, false, true, "claude", &defaultCode),
		attempt("ordinary Meko", 1, true, true, "claude", &defaultCode),
		attempt("gate only", 1, false, true, "claude", &defaultCode),
		attempt("Meko + ProofMemory", 1, true, false, "claude", nil),
		attempt("Meko + ProofMemory", 1, false, true, "claude", &defaultCode),
		attempt("no memory", 2, true, true, "claude", &defaultCode),
		attempt("ordinary Meko", 2, false, true, "claude", &defaultCode),
		attempt("gate only", 2, true, true, "claude", &defaultCode),
		attempt("Meko + ProofMemory", 2, true, false, "claude", nil),
		attempt("ordinary Meko", 1, true, false, "codex", nil),
		attempt("gate only", 1, true, false, "codex", &defaultCode),
	}
	payload := []byte(strings.Join(lines, "\n"))
	if err := os.WriteFile(filepath.Join(goDir, "results", "benchmark", "round3.jsonl"), payload, 0o644); err != nil {
		t.Fatal(err)
	}

	t.Run("synthetic-retries", compareReports)
	repoSummary, err := os.ReadFile(filepath.Join(repoRoot, "results", "benchmark", "summary.md"))
	if err != nil {
		t.Fatal(err)
	}
	goSummary, err := os.ReadFile(filepath.Join(goDir, "results", "benchmark", "summary.md"))
	if err != nil {
		t.Fatal(err)
	}
	repoSummary = bytes.ReplaceAll(repoSummary, []byte("node benchmark/run.ts --report"), []byte("proofmemory-bench --report"))
	if !bytes.Equal(goSummary, repoSummary) {
		t.Fatalf("summary.md differs from committed results/benchmark/summary.md")
	}
	for _, round := range []string{"0x1p0", "0_1", "0x1", "0b10", "0o1"} {
		t.Run(round, func(t *testing.T) {
			got := benchExec(t, goDir, 30*time.Second, goBin, "--report", "--round", round)
			compareRecordedText(t, fmt.Sprintln(got.code), recordedText(t, "round-exit"))
		})
	}
}

func TestBenchRound3SetupAndAgentsParity(t *testing.T) {

	built, err := setup.BuildRepo(3)
	if err != nil {
		t.Fatal(err)
	}
	defer built.Remove()

	logOut, err := run.Git(built.Repo, []string{"log", "--all", "--format=%s"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if strings.TrimSpace(logOut) != "Initial commit" {
		t.Fatalf("expected Initial commit, got %q", logOut)
	}
	entries, err := os.ReadDir(built.Repo)
	if err != nil {
		t.Fatal(err)
	}
	names := make([]string, len(entries))
	for i, e := range entries {
		names[i] = e.Name()
	}
	slices.Sort(names)
	if !slices.Equal(names, []string{".git", "package.json", "src"}) {
		t.Fatalf("unexpected top-level entries: %v", names)
	}
	repoTree, err := run.Git(built.Repo, []string{"rev-parse", "HEAD^{tree}"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	proofTree, err := run.Git(built.ProofRepo, []string{"rev-parse", "HEAD^{tree}"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if repoTree != proofTree {
		t.Fatalf("tree mismatch: repo=%q proof=%q", repoTree, proofTree)
	}
	built.RemoveProof()
	if _, err := os.Stat(built.ProofRepo); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("expected proofRepo to be removed, stat err=%v", err)
	}
	var selected []tasks.Task
	for _, task := range tasks.Tasks {
		if task.Other != nil {
			selected = append(selected, task)
		}
	}
	ids := make([]string, len(selected))
	for i, task := range selected {
		ids[i] = task.ID
		dir := filepath.Join(built.Repo, filepath.Dir(filepath.FromSlash(task.Target)))
		dirEntries, err := os.ReadDir(dir)
		if err != nil {
			t.Fatal(err)
		}
		var examples []string
		for _, e := range dirEntries {
			data, err := os.ReadFile(filepath.Join(dir, e.Name()))
			if err != nil {
				t.Fatal(err)
			}
			examples = append(examples, string(data))
		}
		old := task.Legacy[1]
		if task.ID == "times" {
			old = strings.ReplaceAll(task.Before, "shipped", "delivered")
		} else if task.ID == "retries" {
			old = task.Before
		}
		want := []string{old, task.After}
		slices.Sort(examples)
		slices.Sort(want)
		if !slices.Equal(examples, want) {
			t.Fatalf("%s examples mismatch:\ngot:  %q\nwant: %q", task.ID, examples, want)
		}
	}
	if !slices.Equal(ids, []string{"access", "times", "logs", "retries", "flags"}) {
		t.Fatalf("unexpected selected tasks: %v", ids)
	}

	pair := func(in *int64, out *int64) []any {
		var a, b any
		if in != nil {
			a = float64(*in)
		}
		if out != nil {
			b = float64(*out)
		}
		return []any{a, b}
	}
	goAgents := jsjson.New(
		"claude", agents.Command(agents.Claude, false),
		"claudeIso", agents.Command(agents.Claude, true),
		"codex", agents.Command(agents.Codex, false),
		"codexIso", agents.Command(agents.Codex, true),
		"shellClaude", agents.ShellCommand(agents.Claude),
		"shellCodex", agents.ShellCommand(agents.Codex),
		"u1", pair(agents.Usage(agents.Claude, jsjson.Stringify(jsjson.New("usage", jsjson.New("input_tokens", 1, "cache_read_input_tokens", 2, "cache_creation_input_tokens", 3, "output_tokens", 0)), 0))),
		"u2", pair(agents.Usage(agents.Claude, jsjson.Stringify(jsjson.New("usage", jsjson.New("output_tokens", 8)), 0))),
		"u3", pair(agents.Usage(agents.Codex, "junk\n"+jsjson.Stringify(jsjson.New("type", "turn.completed", "usage", jsjson.New("input_tokens", 8, "cached_input_tokens", 4)), 0))),
		"u4", pair(agents.Usage(agents.Codex, "no result")),
	)
	compareJSON(t, goAgents, recordedObject(t, "agent-arguments"))
}

func TestBenchContinuationPlanAndReportParity(t *testing.T) {
	repoRoot := benchRepoRoot(t)
	goBin := benchGoBinary(t, repoRoot)

	realPlan, err := continuation.Plan(repoRoot, false)
	if err != nil {
		t.Fatal(err)
	}
	fakePlan, err := continuation.Plan(repoRoot, true)
	if err != nil {
		t.Fatal(err)
	}
	instr, err := continuation.Instructions(repoRoot)
	if err != nil {
		t.Fatal(err)
	}
	openObj := func(task continuation.Scenario) *jsjson.Object {
		p, c, err := continuation.Opening(repoRoot, task)
		if err != nil {
			t.Fatal(err)
		}
		return jsjson.New("prompt", p, "context", c)
	}
	codexMsg := strings.Join([]string{
		jsjson.Stringify(jsjson.New("type", "item.completed", "item", jsjson.New("type", "agent_message", "text", "first")), 0),
		jsjson.Stringify(jsjson.New("type", "item.completed", "item", jsjson.New("type", "agent_message", "text", "last")), 0),
	}, "\n")
	goPlan := jsjson.New(
		"real", realPlan.ToObject(),
		"fake", fakePlan.ToObject(),
		"instructions", instr,
		"openingDispatch", openObj(continuation.Dispatch),
		"openingReceipts", openObj(continuation.Receipts),
		"openingDigest", openObj(continuation.Digest),
		"codexReply", continuation.Reply(agents.Codex, codexMsg),
	)
	fingerprintPattern := regexp.MustCompile(`^go-v1:[0-9a-f]{64}$`)
	for _, key := range []string{"real", "fake"} {
		plan := goPlan.Get(key).(*jsjson.Object)
		if fingerprint := plan.String("fingerprint"); !fingerprintPattern.MatchString(fingerprint) {
			t.Fatalf("%s plan has invalid fingerprint %q", key, fingerprint)
		}
		plan.Set("fingerprint", "<FINGERPRINT>")
	}
	compareJSON(t, goPlan, recordedObject(t, "continuation-plan"))

	// Deterministic report parity with finished, missing-brief, unfinished-start, and interrupted slots.
	for _, isFake := range []bool{false, true} {
		planData := realPlan
		if isFake {
			planData = fakePlan
		}
		goDir := t.TempDir()
		planBytes := []byte(jsjson.Stringify(planData.ToObject(), 2) + "\n")
		{
			dir := goDir
			if err := os.WriteFile(filepath.Join(dir, "plan.json"), planBytes, 0o644); err != nil {
				t.Fatal(err)
			}
			// Block 0: finished start with brief; repo & history finished; brief interrupted with raw.json.
			b0 := planData.Blocks[0]
			saveSlot := func(block continuation.Block, phase continuation.Phase, req, raw, res *jsjson.Object) {
				slotDir := continuation.Slot(dir, block, phase)
				if err := os.MkdirAll(slotDir, 0o755); err != nil {
					t.Fatal(err)
				}
				if req != nil {
					if err := os.WriteFile(filepath.Join(slotDir, "request.json"), []byte(jsjson.Stringify(req, 2)+"\n"), 0o644); err != nil {
						t.Fatal(err)
					}
				}
				if raw != nil {
					if err := os.WriteFile(filepath.Join(slotDir, "raw.json"), []byte(jsjson.Stringify(raw, 2)+"\n"), 0o644); err != nil {
						t.Fatal(err)
					}
				}
				if res != nil {
					if err := os.WriteFile(filepath.Join(slotDir, "result.json"), []byte(jsjson.Stringify(res, 2)+"\n"), 0o644); err != nil {
						t.Fatal(err)
					}
				}
			}
			claudeOut := jsjson.Stringify(jsjson.New("usage", jsjson.New("input_tokens", 10, "cache_read_input_tokens", 2, "cache_creation_input_tokens", 3, "output_tokens", 4)), 0)
			codexOut := jsjson.Stringify(jsjson.New("type", "turn.completed", "usage", jsjson.New("input_tokens", 20, "output_tokens", 0)), 0)
			saveSlot(b0, continuation.PhaseStart,
				jsjson.New("promptBytes", 100, "contextBytes", 80),
				jsjson.New("code", 0, "output", claudeOut, "stderr", "", "timedOut", false, "seconds", 1.5),
				jsjson.New("promptBytes", 100, "contextBytes", 80, "seconds", 1.5, "inputTokens", 15, "outputTokens", 4, "finished", true, "brief", "notes"),
			)
			saveSlot(b0, continuation.Phase(continuation.Repo),
				jsjson.New("promptBytes", 50, "contextBytes", 0),
				jsjson.New("code", 0, "output", codexOut, "stderr", "", "timedOut", false, "seconds", 2.0),
				jsjson.New("promptBytes", 50, "contextBytes", 0, "seconds", 2.0, "inputTokens", 20, "outputTokens", 0, "finished", true, "passed", []any{true, true, false, false, true, false}),
			)
			saveSlot(b0, continuation.Phase(continuation.HistoryCond),
				jsjson.New("promptBytes", 150, "contextBytes", 120),
				jsjson.New("code", 0, "output", codexOut, "stderr", "", "timedOut", false, "seconds", 2.5),
				jsjson.New("promptBytes", 150, "contextBytes", 120, "seconds", 2.5, "inputTokens", 20, "outputTokens", nil, "finished", true, "passed", []any{true, true, true, false, false, false}),
			)
			saveSlot(b0, continuation.Phase(continuation.Brief),
				jsjson.New("promptBytes", 90, "contextBytes", 30),
				jsjson.New("code", 0, "output", codexOut, "stderr", "", "timedOut", false, "seconds", 3.0),
				nil,
			)
			// Block 1: finished start with missing brief; repo finished, others pending.
			b1 := planData.Blocks[1]
			saveSlot(b1, continuation.PhaseStart,
				jsjson.New("promptBytes", 110, "contextBytes", 85),
				nil,
				jsjson.New("promptBytes", 110, "contextBytes", 85, "seconds", 1.0, "inputTokens", nil, "outputTokens", nil, "finished", true, "brief", ""),
			)
			saveSlot(b1, continuation.Phase(continuation.Repo),
				jsjson.New("promptBytes", 50, "contextBytes", 0),
				nil,
				jsjson.New("promptBytes", 50, "contextBytes", 0, "seconds", 1.25, "inputTokens", 12, "outputTokens", 3, "finished", true, "passed", []any{true, false, false, false, false, false}),
			)
			// Block 2: interrupted start without raw.json (unfinished start excluded).
			saveSlot(planData.Blocks[2], continuation.PhaseStart, nil, nil, nil)
		}

		goMD, err := continuation.Report(goDir)
		if err != nil {
			t.Fatal(err)
		}
		compareRecordedText(t, goMD, recordedText(t, fmt.Sprintf("continuation-report-%t", isFake)))
	}

	// Launch cap check (60 existing directories refuse any launch).
	capDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(capDir, "plan.json"), []byte(jsjson.Stringify(fakePlan.ToObject(), 0)), 0o644); err != nil {
		t.Fatal(err)
	}
	for i := range 60 {
		if err := os.Mkdir(filepath.Join(capDir, "cap-"+string(rune('a'+i%26))+string(rune('0'+i/26))), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := continuation.Run(repoRoot, capDir, true); err == nil || !strings.Contains(err.Error(), "launch cap") {
		t.Fatalf("expected launch cap error, got %v", err)
	}
	capEntries, err := os.ReadDir(capDir)
	if err != nil {
		t.Fatal(err)
	}
	if len(capEntries) != 61 {
		t.Fatalf("expected 61 entries (plan.json + 60 dirs), got %d", len(capEntries))
	}

	// Report with no real continuation data and full fake rehearsal dry-run leave results/ untouched.
	contResults := filepath.Join(repoRoot, "results", "benchmark", "continuation")
	_, beforeStatErr := os.Stat(contResults)
	emptyRep := benchExec(t, repoRoot, 30*time.Second, goBin, "continuation", "--report")
	if emptyRep.code != 0 || strings.TrimSpace(emptyRep.stdout) != "No real continuation results recorded." {
		t.Fatalf("unexpected empty continuation --report: code=%d stdout=%q stderr=%q", emptyRep.code, emptyRep.stdout, emptyRep.stderr)
	}
	dryRep := benchExec(t, repoRoot, 4*time.Minute, goBin, "continuation", "--dry-run")
	if dryRep.code != 0 {
		t.Fatalf("continuation --dry-run failed (%d): %s", dryRep.code, dryRep.stderr)
	}
	for _, want := range []string{
		"# Fake rehearsal only — no agent results",
		"48/48 slots reserved, 0 pending, 0 interrupted.",
	} {
		if !strings.Contains(dryRep.stdout, want) {
			t.Fatalf("continuation --dry-run missing %q:\n%s", want, dryRep.stdout)
		}
	}
	_, afterStatErr := os.Stat(contResults)
	if errors.Is(beforeStatErr, os.ErrNotExist) != errors.Is(afterStatErr, os.ErrNotExist) {
		t.Fatalf("continuation commands unexpectedly changed %s existence", contResults)
	}
}

func TestBenchContextReplayParity(t *testing.T) {
	repoRoot := benchRepoRoot(t)
	goBin := benchGoBinary(t, repoRoot)

	goRes := benchExec(t, repoRoot, 2*time.Minute, goBin, "context")
	if goRes.code != 0 {
		t.Fatalf("go proofmemory-bench context failed (%d): %s", goRes.code, goRes.stderr)
	}
	head := strings.TrimSpace(gitFixture(t, repoRoot, "rev-parse", "HEAD"))
	output := strings.Replace(goRes.stdout, head, "<HEAD>", 1)
	compareRecordedText(t, output, recordedText(t, "context-replay"))
}
