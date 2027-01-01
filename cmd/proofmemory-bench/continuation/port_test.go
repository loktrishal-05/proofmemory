package continuation

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/loktrishal-05/proofmemory/cmd/proofmemory-bench/agents"
)

func TestGoPlanAndLegacyReport(t *testing.T) {
	root := t.TempDir()
	files := []string{
		"AGENTS.md",
		"go.mod",
		"cmd/proofmemory/main.go",
		"cmd/proofmemory-bench/agents/agents.go",
		"cmd/proofmemory-bench/continuation/plan.go",
		"internal/cli/cli.go",
		"benchmark/continuation/PROTOCOL.md",
		"benchmark/continuation/isolate.sh",
	}
	for _, rel := range files {
		testWrite(t, root, rel, rel)
	}
	plan, err := Plan(root, false)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(plan.Fingerprint, "go-v1:") || plan.Slots != 48 {
		t.Fatalf("unexpected Go plan: slots %d, fingerprint %q", plan.Slots, plan.Fingerprint)
	}
	testWrite(t, root, "internal/cli/ignored.ts", "unused file")
	testWrite(t, root, "internal/cli/ignored_test.go", "unused test")
	same, err := Plan(root, false)
	if err != nil || same.Fingerprint != plan.Fingerprint {
		t.Fatalf("unrelated files affected the fingerprint: %q, %v", same.Fingerprint, err)
	}
	testWrite(t, root, "internal/cli/cli.go", "new implementation")
	changed, err := Plan(root, false)
	if err != nil || changed.Fingerprint == plan.Fingerprint {
		t.Fatalf("Go source change did not affect the fingerprint: %q, %v", changed.Fingerprint, err)
	}
	testWrite(t, root, "AGENTS.md", "new instructions")
	withInstructions, err := Plan(root, false)
	if err != nil || withInstructions.Fingerprint == changed.Fingerprint {
		t.Fatalf("AGENTS.md change did not affect the fingerprint: %q, %v", withInstructions.Fingerprint, err)
	}

	saved := t.TempDir()
	file := filepath.Join(saved, "plan.json")
	if err := save(file, plan.ToObject()); err != nil {
		t.Fatal(err)
	}
	want, err := Report(saved)
	if err != nil {
		t.Fatal(err)
	}
	legacy := plan
	legacy.Fingerprint = strings.Repeat("a1", 32)
	if err := save(file, legacy.ToObject()); err != nil {
		t.Fatal(err)
	}
	if got, err := Report(saved); err != nil || got != want {
		t.Fatalf("saved legacy plan changed the report: %v", err)
	}
	if err := runPlan(root, saved, "", plan); err == nil || !strings.Contains(err.Error(), "Refusing to mix experiments") {
		t.Fatalf("unexpected resume result for legacy data: %v", err)
	}
}

func TestGoWorkspaceFakeAndCapture(t *testing.T) {
	root := filepath.Join("..", "..", "..")
	binary, err := buildCLI(root, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	repo, err := Prepare(binary, dir, Starter(Dispatch), true)
	if err != nil {
		t.Fatal(err)
	}
	entries, err := os.ReadDir(repo)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 3 || entries[0].Name() != ".git" || entries[1].Name() != "AGENTS.md" || entries[2].Name() != "work.mjs" {
		t.Fatalf("unexpected starter repository entries: %v", entries)
	}
	instructions, err := os.ReadFile(filepath.Join(repo, "AGENTS.md"))
	if err != nil || !strings.Contains(string(instructions), "`proofmemory brief show`") {
		t.Fatalf("opening instructions: %q, %v", instructions, err)
	}
	prompt, _, err := Opening(root, Dispatch)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := FakeAgent(repo, Dispatch, agents.Claude, prompt, true); err != nil {
		t.Fatal(err)
	}
	captured, err := Capture(root, dir, true)
	if err != nil || captured.Code == nil || *captured.Code != 0 {
		t.Fatalf("capture failed: %+v, %v", captured, err)
	}
	for _, want := range []string{"[unproven]", "depot = value", "next"} {
		if !strings.Contains(captured.Output, want) {
			t.Errorf("capture missing %q: %s", want, captured.Output)
		}
	}
	takeover := t.TempDir()
	if _, err := Prepare("", takeover, Starter(Dispatch), false); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(cliPath(takeover)); !os.IsNotExist(err) {
		t.Fatalf("takeover unexpectedly received the brief CLI: %v", err)
	}

	t.Run("offline-jail", func(t *testing.T) {
		if runtime.GOOS != "linux" || os.Getuid() == 0 {
			t.Skip("the continuation jail requires unprivileged Linux namespaces")
		}
		probe := agents.Start([]string{"unshare", "--user", "--map-root-user", "--mount", "--pid", "--fork", "--net", "/bin/true"},
			dir, "", cleanEnv, 15*time.Second)
		if probe.Code == nil || *probe.Code != 0 {
			t.Skipf("unprivileged namespaces unavailable: %s", probe.Stderr)
		}
		absRoot, err := filepath.Abs(root)
		if err != nil {
			t.Fatal(err)
		}
		command := []string{"/bin/sh", "-eu", "-c", `
test "$(command -v proofmemory)" = /cli/proofmemory
test ! -w /cli/proofmemory
proofmemory brief show
`}
		result := agents.Start(Jail(isolateScript(absRoot), command, true), dir, "", cleanEnv, 15*time.Second)
		if result.Code == nil || *result.Code != 0 || result.Output != captured.Output {
			t.Fatalf("isolated brief differs from local capture: %+v", result)
		}
	})
}

func testWrite(t *testing.T, root, rel, body string) {
	t.Helper()
	name := filepath.Join(root, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(name), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(name, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}
