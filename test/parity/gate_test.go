package parity

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/loktrishal-05/proofmemory/internal/codemap"
	"github.com/loktrishal-05/proofmemory/internal/counter"
	"github.com/loktrishal-05/proofmemory/internal/gate"
	"github.com/loktrishal-05/proofmemory/internal/jsjson"
	"github.com/loktrishal-05/proofmemory/internal/ledger"
	"github.com/loktrishal-05/proofmemory/internal/run"
	"github.com/loktrishal-05/proofmemory/internal/store"
)

const testHeader = "import { test } from 'node:test';\nimport assert from 'node:assert/strict';\n"
const valueImport = "import { value } from '../src/value.mjs';\n"
const proofPath = "test/proof.test.mjs"

func tsGate(t *testing.T, command, repo string, fields ...any) *jsjson.Object {
	t.Helper()
	request := jsjson.New(fields...)
	request.Set("command", command)
	request.Set("repo", repo)
	file := filepath.Join(t.TempDir(), "request.json")
	check(t, os.WriteFile(file, []byte(jsjson.Stringify(request, 0)), 0600))
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "node", "gate_bridge.mjs", file)
	cmd.Env = append(os.Environ(), "NODE_OPTIONS=")
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("TypeScript %s: %v\n%s", command, err, stderr.String())
	}
	return parse(t, string(out)).(*jsjson.Object)
}

func compareJSON(t *testing.T, goResult, tsResult any) {
	t.Helper()
	goJSON, tsJSON := jsjson.CanonicalJSON(goResult), jsjson.CanonicalJSON(tsResult)
	if goJSON != tsJSON {
		t.Fatalf("Go: %s\nTS: %s", goJSON, tsJSON)
	}
}

var worktreeTempDir = regexp.MustCompile(`([/\\]{1,2})proofmemory-([A-Za-z0-9_-]+)([/\\]{1,2}tree(?:[/\\]{1,2}|$))`)

func normalizeTempDir(detail string) (string, string) {
	suffix := ""
	normalized := worktreeTempDir.ReplaceAllStringFunc(detail, func(match string) string {
		parts := worktreeTempDir.FindStringSubmatch(match)
		if suffix == "" {
			suffix = parts[2]
		} else if parts[2] != suffix {
			return match
		}
		return parts[1] + "proofmemory-<TMP>" + parts[3]
	})
	return normalized, suffix
}

func verifyReceiptHash(t *testing.T, label string, receipt *jsjson.Object) {
	t.Helper()
	want := ledger.SHA256(receipt.String("prevHash") + jsjson.CanonicalJSON(receipt.Without("hash")))
	if got := receipt.String("hash"); got == "" || got != want {
		t.Fatalf("%s receipt hash %q does not match expected %q", label, got, want)
	}
}

func compareReceiptJSON(t *testing.T, goReceipt, tsReceipt *jsjson.Object) {
	t.Helper()
	goDetail, tsDetail := goReceipt.String("detail"), tsReceipt.String("detail")
	if goDetail == tsDetail {
		compareJSON(t, goReceipt, tsReceipt)
		return
	}
	if strings.Contains(goDetail, "proofmemory-<TMP>") || strings.Contains(tsDetail, "proofmemory-<TMP>") {
		compareJSON(t, goReceipt, tsReceipt)
		return
	}
	goNormDetail, goSuffix := normalizeTempDir(goDetail)
	tsNormDetail, tsSuffix := normalizeTempDir(tsDetail)
	if goSuffix == "" || tsSuffix == "" {
		compareJSON(t, goReceipt, tsReceipt)
		return
	}
	verifyReceiptHash(t, "Go", goReceipt)
	verifyReceiptHash(t, "TS", tsReceipt)
	goNorm := goReceipt.Without("hash")
	goNorm.Set("detail", goNormDetail)
	tsNorm := tsReceipt.Without("hash")
	tsNorm.Set("detail", tsNormDetail)
	compareJSON(t, goNorm, tsNorm)
}

func goJSON(t *testing.T, value any) any {
	t.Helper()
	data, err := json.Marshal(value)
	check(t, err)
	return parse(t, string(data))
}

func gitFixture(t *testing.T, dir string, args ...string) string {
	t.Helper()
	out, err := run.Git(dir, args, nil)
	check(t, err)
	return out
}

func writeFixture(t *testing.T, dir, path, content string) {
	t.Helper()
	target := filepath.Join(dir, filepath.FromSlash(path))
	check(t, os.MkdirAll(filepath.Dir(target), 0777))
	check(t, os.WriteFile(target, []byte(content), 0666))
}

func commitFixture(t *testing.T, dir string) string {
	t.Helper()
	gitFixture(t, dir, "add", "--all")
	gitFixture(t, dir, "-c", "user.name=Fixture", "-c", "user.email=fixture@example.invalid", "commit", "-qm", "fixture")
	return strings.TrimSpace(gitFixture(t, dir, "rev-parse", "HEAD"))
}

func withChanges(t *testing.T, repo, base string, changes map[string]string, use func(string) string) string {
	t.Helper()
	value, err := run.WithWorktree(repo, base, func(dir string) (string, error) {
		for path, source := range changes {
			writeFixture(t, dir, path, source)
		}
		return use(dir), nil
	})
	check(t, err)
	return value
}

func makePatch(t *testing.T, repo, base string, changes map[string]string) string {
	t.Helper()
	return withChanges(t, repo, base, changes, func(dir string) string {
		gitFixture(t, dir, "add", "--all")
		return gitFixture(t, dir, "diff", "--binary", "--cached")
	})
}

func newFixture(t *testing.T) (string, string) {
	t.Helper()
	repo := t.TempDir()
	gitFixture(t, repo, "init", "-q")
	writeFixture(t, repo, "src/value.mjs", "export const value = 1;\n")
	writeFixture(t, repo, "src/dep/index.mjs", "export const dep = true;\n")
	writeFixture(t, repo, "test/prior.test.mjs", testHeader+"test('known broken', () => assert.fail('prior failure'));\n")
	writeFixture(t, repo, "test/suite.test.mjs", testHeader+valueImport+"test('positive', () => assert.ok(value > 0, 'expects positive'));\n")
	writeFixture(t, repo, "test/mapping.test.tsx", "export { value } from '../src/value.mjs';\n")
	return repo, commitFixture(t, repo)
}

func TestProofGateParity(t *testing.T) {
	clearEnvironmentSecrets(t)
	repo, base := newFixture(t)
	tsRepo := filepath.Join(t.TempDir(), "typescript checkout")
	gitFixture(t, repo, "worktree", "add", "--detach", "--quiet", tsRepo, base)
	t.Cleanup(func() {
		gitFixture(t, repo, "worktree", "remove", "--force", tsRepo)
	})

	fixedSource := "import './dep/index.mjs';\nexport const value = 2;\n"
	proof := testHeader + valueImport + "test('value', () => assert.equal(value, 2, 'requires the fix'));\n"
	fixedFiles := map[string]string{"src/value.mjs": fixedSource, proofPath: proof}
	goodPatch := makePatch(t, repo, base, fixedFiles)
	flakyProof := testHeader + valueImport +
		"test('seeded value', () => assert.ok(value === 3 || Number(process.env.FLAKE_SEED) % 2 === 0, 'requires the seeded fix'));\n"
	flaky := makePatch(t, repo, base, map[string]string{
		"src/value.mjs":       "export const value = 3;\n",
		"test/flaky.test.mjs": flakyProof,
	})
	makeDecision := func(name, patch string) *jsjson.Object {
		return jsjson.New("ruleKey", name, "claim", "Use the proven value", "reason", "A focused proof",
			"paths", []any{"src/./"}, "baseSha", base, "patch", patch, "agent", "codex")
	}

	submit := func(t *testing.T, input *jsjson.Object, verdict, detail string) *jsjson.Object {
		t.Helper()
		actual, err := gate.Submit(repo, input)
		check(t, err)
		ts := tsGate(t, "submit", tsRepo, "decision", input, "at", actual.String("at"))
		if ts.Get("result") == jsjson.Undefined {
			t.Fatalf("TypeScript submit: %s", jsjson.Stringify(ts, 0))
		}
		if tsResult, ok := ts.Get("result").(*jsjson.Object); ok {
			compareReceiptJSON(t, actual, tsResult)
		} else {
			compareJSON(t, actual, ts.Get("result"))
		}
		if actual.Get("verdict") != verdict || !strings.Contains(actual.String("detail"), detail) {
			t.Fatalf("wanted %s / %q, got %s / %q", verdict, detail, actual.String("verdict"), actual.String("detail"))
		}
		if actual.String("id") != store.ReceiptID(actual) {
			t.Fatal("receipt ID does not match its content")
		}
		if _, err := time.Parse("2006-01-02T15:04:05.000Z", actual.String("at")); err != nil {
			t.Fatal(err)
		}
		t.Logf("%s %s", actual.String("verdict"), actual.String("id"))
		return actual
	}

	var first *jsjson.Object
	t.Run("verified and duplicate with CRLF patch", func(t *testing.T) {
		input := makeDecision("value.rule", strings.ReplaceAll(goodPatch, "\n", "\r\n"))
		first = submit(t, input, "verified", "")
		evidence := first.Get("evidence").(*jsjson.Object)
		compareJSON(t, evidence.Get("alreadyFailing"), []any{"test/prior.test.mjs"})
		compareJSON(t, evidence.Get("suiteFiles"), 2)
		if evidence.String("failure") != "requires the fix 1 !== 2" || len(gate.ReplaySeeds(first, true)) != 3 {
			t.Fatal("incorrect failure detail or seeds")
		}
		input.Set("agent", "another")
		duplicate := submit(t, input, "verified", "")
		if duplicate.Get("hash") != first.Get("hash") {
			t.Fatal("duplicate changed the ledger hash")
		}
	})
	if first == nil {
		t.FailNow()
	}
	t.Run("rejected cases", func(t *testing.T) {
		cases := []struct {
			name   string
			patch  string
			detail string
		}{
			{"already-passes", makePatch(t, repo, base, map[string]string{
				"src/value.mjs": fixedSource,
				proofPath:       testHeader + "test('always', () => assert.ok(true));\n",
			}), "passes without the change"},
			{"no-test", makePatch(t, repo, base, map[string]string{"src/value.mjs": fixedSource}), "has no test"},
			{"bad-patch", "invalid patch", "does not apply"},
			{"regression", makePatch(t, repo, base, map[string]string{
				"src/value.mjs": "export const value = -2;\n",
				proofPath:       strings.Replace(proof, "value, 2", "value, -2", 1),
			}), "The change breaks test/suite.test.mjs: 'expects positive'"},
			{"protected", makePatch(t, repo, base, map[string]string{"node_modules/local.txt": "fixture\n"}), "is protected"},
			{"outside-path", makePatch(t, repo, base, map[string]string{"other/file.mjs": "export const x = 1;\n", proofPath: proof}), "other/file.mjs is outside the declared paths"},
			{"only-tests", makePatch(t, repo, base, map[string]string{proofPath: proof}), "The patch changes only tests, so there is no change to prove"},
			{"dash-test", makePatch(t, repo, base, map[string]string{"src/value.mjs": fixedSource, "test/-dash.test.mjs": proof}), "test/-dash.test.mjs has a test path segment starting with a dash"},
			{"deleted-test", withChanges(t, repo, base, map[string]string{"src/value.mjs": fixedSource}, func(dir string) string {
				gitFixture(t, dir, "rm", "-q", "test/prior.test.mjs")
				gitFixture(t, dir, "add", "src/value.mjs")
				return gitFixture(t, dir, "diff", "--binary", "--cached")
			}), "test/prior.test.mjs is deleted"},
			{"disable-test", makePatch(t, repo, base, map[string]string{
				"src/value.mjs":       fixedSource,
				"test/suite.test.mjs": testHeader + valueImport + "test.skip('positive', () => assert.ok(value > 0, 'expects positive'));\n",
			}), "test/suite.test.mjs disables or isolates a test"},
			{"remove-assertion", makePatch(t, repo, base, map[string]string{
				"src/value.mjs":       fixedSource,
				"test/suite.test.mjs": testHeader + valueImport + "test('positive', () => {});\n",
			}), "test/suite.test.mjs removes assertions"},
			{"remove-case", makePatch(t, repo, base, map[string]string{
				"src/value.mjs":       fixedSource,
				"test/suite.test.mjs": testHeader + valueImport + "assert.ok(value > 0, 'expects positive');\n",
			}), "test/suite.test.mjs removes test cases"},
			{"skips-cases", makePatch(t, repo, base, map[string]string{
				"src/value.mjs": fixedSource,
				proofPath:       testHeader + "test('s', (t) => { const k = 'sk' + 'ip'; t[k]('reason'); assert.equal(1, 1); });\n",
			}), "The proof test skips cases"},
			{"fails-with-change", makePatch(t, repo, base, map[string]string{
				"src/value.mjs": fixedSource,
				proofPath:       testHeader + valueImport + "test('value', () => assert.equal(value, 99, 'never matches'));\n",
			}), "The test fails with the change in 3 of 3 runs"},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				submit(t, makeDecision("value."+tc.name, tc.patch), "rejected", tc.detail)
			})
		}
	})
	t.Run("unverified and retry", func(t *testing.T) {
		patch := makePatch(t, repo, base, map[string]string{
			"src/value.mjs": fixedSource,
			proofPath:       testHeader + "test('broken proof', () => { throw new Error('fixture could not run'); });\n",
		})
		input := makeDecision("value.broken", patch)
		a := submit(t, input, "inconclusive", "The test did not run properly: 'fixture could not run'")
		b := submit(t, input, "inconclusive", "The test did not run properly: 'fixture could not run'")
		if a.Get("id") != b.Get("id") || a.Get("hash") == b.Get("hash") {
			t.Fatal("retry did not preserve identity and append new evidence")
		}
	})
	t.Run("flaky and predecessor evidence", func(t *testing.T) {
		input := makeDecision("value.rule", flaky)
		submit(t, input, "rejected", "The test is flaky without the change. Submit it with flaky set to true")
		input.Set("flaky", true)
		receipt := submit(t, input, "verified", "")
		seeds := gate.ReplaySeeds(receipt, true)
		if len(seeds) != 20 {
			t.Fatalf("got %d seeds, want 20", len(seeds))
		}
		evidence := receipt.Get("evidence").(*jsjson.Object)
		replacement := evidence.Get("replacement").(*jsjson.Object)
		compareJSON(t, replacement.Get("old"), jsjson.New("id", first.Get("id"), "base", "fail", "changed", "fail"))
	})
	t.Run("validation", func(t *testing.T) {
		for _, field := range []struct {
			name  string
			value any
		}{
			{"unexpected", true},
			{"claim", strings.Repeat("😀", 251)},
			{"paths", []any{"../outside"}},
			{"baseSha", strings.Repeat("f", 40)},
			{"flaky", "yes"},
			{"patch", strings.Repeat("a", gate.MaxPatchLength+1)},
		} {
			input := makeDecision("value.invalid", goodPatch)
			input.Set(field.name, field.value)
			_, err := gate.Submit(repo, input)
			var invalid *gate.InvalidInput
			if !errors.As(err, &invalid) {
				t.Fatalf("%s: expected InvalidInput, got %v", field.name, err)
			}
			compareJSON(t, jsjson.New("kind", "InvalidInput", "message", err.Error()), tsGate(t, "submit", tsRepo, "decision", input))
		}
		compareJSON(t, gate.DecisionSchema(), tsGate(t, "schema", tsRepo).Get("result"))
	})
	t.Run("patched counterexamples and committed code map", func(t *testing.T) {
		fixed := withChanges(t, repo, base, fixedFiles, func(dir string) string {
			return commitFixture(t, dir)
		})
		dir := t.TempDir()
		cases := []struct {
			name    string
			changes map[string]string
			outcome string
		}{
			{"caught", map[string]string{"src/value.mjs": "export const value = 1;\n"}, "caught"},
			{"survived", map[string]string{"src/value.mjs": fixedSource + "// unchanged value\n"}, "survived"},
			{"missing", nil, "unchecked"},
			{"proof-edit", map[string]string{proofPath: proof + "// edit\n"}, "unchecked"},
			{"protected", map[string]string{"node_modules/local.txt": "fixture\n"}, "unchecked"},
		}
		var patches []string
		for _, tc := range cases {
			name := filepath.Join(dir, tc.name+" file.patch")
			if tc.changes != nil {
				patch := makePatch(t, repo, fixed, tc.changes)
				if tc.name == "caught" {
					patch = strings.ReplaceAll(patch, "\n", "\r\n")
				}
				check(t, os.WriteFile(name, []byte(patch), 0600))
			}
			patches = append(patches, name)
		}
		gitObjects := gitFixture(t, repo, "count-objects", "-v")
		compareCounter := func(ref string) counter.Result {
			t.Helper()
			report, err := counter.Counter(repo, first.String("id"), patches, ref)
			check(t, err)
			ts := tsGate(t, "counter", tsRepo, "id", first.Get("id"), "patches", patches, "ref", ref)
			compareJSON(t, goJSON(t, report), ts.Get("result"))
			return report
		}
		report := compareCounter(fixed)
		for i, result := range report.Results {
			if result.Outcome != cases[i].outcome {
				t.Fatalf("%s: %s (%s)", result.Patch, result.Outcome, result.Why)
			}
		}
		for _, result := range compareCounter(base).Results {
			if result.Outcome != "unchecked" || result.Why != "Unpatched proof did not pass: requires the fix 1 !== 2" {
				t.Fatalf("incorrect unpatched report: %+v", result)
			}
		}
		if gitFixture(t, repo, "count-objects", "-v") != gitObjects {
			t.Fatal("counter wrote objects to the source repository")
		}
		file := ".\\src\\value.mjs"
		mapped, err := codemap.CodeMap(repo, file, fixed)
		check(t, err)
		compareJSON(t, goJSON(t, mapped), tsGate(t, "map", tsRepo, "ref", fixed, "file", file).Get("result"))
		if !reflect.DeepEqual(mapped.Imports, []string{"src/dep/index.mjs"}) ||
			!reflect.DeepEqual(mapped.Tests, []string{"test/mapping.test.tsx", proofPath, "test/suite.test.mjs"}) {
			t.Fatalf("incorrect map: %+v", mapped)
		}
		t.Log("counter verdicts caught, survived, unchecked; matching code map and ledger order")
	})

	report, err := store.Audit(repo, nil)
	check(t, err)
	tsAudit := tsGate(t, "audit", tsRepo).Get("result").(*jsjson.Object)
	if !report.OK || tsAudit.Get("ok") != true {
		t.Fatalf("ledger audit failed: %s, %s", report.Reason, tsAudit.String("reason"))
	}
	a, err := os.ReadFile(store.LedgerPath(repo))
	check(t, err)
	b, err := os.ReadFile(store.LedgerPath(tsRepo))
	check(t, err)
	if !bytes.Equal(a, b) {
		t.Fatal("ledger files differ")
	}
	t.Logf("both implementations wrote %d identical chained receipts", len(report.Records))
	if got := gitFixture(t, repo, "status", "--porcelain", "--untracked-files=no"); got != "" {
		t.Fatalf("gate changed developer files: %s", got)
	}
	if got := strings.Count(gitFixture(t, repo, "worktree", "list", "--porcelain"), "\nworktree "); got != 1 {
		t.Fatalf("wanted only the two comparison checkouts, %d extra entries", got-1)
	}
}

func tapJSON(result run.TestRun) *jsjson.Object {
	value := jsjson.New("outcome", result.Outcome, "tests", result.Tests, "skipped", result.Skipped, "detail", result.Detail)
	if result.Passed != nil {
		value.Set("passed", result.Passed)
	}
	if result.FailedAssertions != nil {
		value.Set("failedAssertions", *result.FailedAssertions)
	}
	return value
}

func TestProofRunnerParity(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("PM_HIDDEN", "must-be-filtered")
	t.Setenv("NODE_OPTIONS", "--definitely-invalid")
	name := "-runner.test.mjs"
	writeFixture(t, dir, name, testHeader+
		"import { describe } from 'node:test';\n"+
		"describe('nested # group', () => test('seed \\\\ #', () => {\n"+
		"  assert.equal(process.env.FLAKE_SEED, '37');\n"+
		"  assert.equal(process.env.NO_COLOR, '1');\n"+
		"  assert.equal(process.env.PM_HIDDEN, undefined);\n"+
		"  assert.equal(process.env.NODE_OPTIONS, undefined);\n"+
		"}));\n")
	cases := []struct {
		name    string
		body    string
		outcome string
	}{
		{name, "", "pass"},
		{"skip.test.mjs", "test('skip', { skip: true }, () => {});\n", "pass"},
		{"failure.test.mjs", "test('assertion', () => assert.deepEqual({a:1}, {a:2}));\n", "fail"},
		{"error.test.mjs", "test('error', () => { throw new Error('cannot run'); });\n", "error"},
		{"stdout.test.mjs", "process.stdout.write('a'.repeat(8*1024*1024+1));\n", "error"},
		{"stderr.test.mjs", "process.stderr.write('a'.repeat(8*1024*1024+1));\n", "error"},
		{"exit-nonzero.test.mjs", "test('passes then fails exit', () => { process.exitCode = 1; assert.ok(true); });\n", "error"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if tc.body != "" {
				writeFixture(t, dir, tc.name, testHeader+tc.body)
			}
			actual := run.RunTests(dir, []string{tc.name}, 37)
			want := tsGate(t, "run", dir, "files", []any{tc.name}, "seed", 37,
				"env", jsjson.New("PM_HIDDEN", "must-be-filtered", "NODE_OPTIONS", "--definitely-invalid"))
			compareJSON(t, tapJSON(actual), want.Get("result"))
			if actual.Outcome != tc.outcome {
				t.Fatalf("wanted %s, got %+v", tc.outcome, actual)
			}
			if strings.HasPrefix(tc.name, "std") && actual.Detail != "The test run gave no summary" {
				t.Fatalf("incorrect output limit result: %+v", actual)
			}
			if tc.name == "exit-nonzero.test.mjs" && actual.Detail != "Tests passed but the process failed" {
				t.Fatalf("incorrect non-zero pass result: %+v", actual)
			}
		})
	}

	summary := "# tests 1\n# fail 1\n# cancelled 0\n# skipped 0\n# todo 0\n"
	block := "not ok 1 - fixture\n  ---\n  code: 'ERR_ASSERTION'\n  error: |-\n    %s\n\n    second line\n  ...\n"
	outputs := []any{"", "# tests 0\n# fail 0\n# cancelled 0\n# skipped 0\n# todo 0\n",
		fmt.Sprintf(block, strings.Repeat("a", 299)+"😀") + summary,
		strings.ReplaceAll(fmt.Sprintf(block, "first line")+summary, "\n", "\r\n"),
		fmt.Sprintf(block, "first line") + summary + strings.Replace(summary, "tests 1", "tests 9", 1),
		"not ok 1 - cr-eof\n  ---\n  code: 'ERR_ASSERTION'\n  error: 'boom'\n  ...\r" + summary,
		"not ok 1 - ls-break\n  ---\n  code: 'ERR_ASSERTION'\u2028  error: 'boom'\n  ...\u2028" + summary,
		"not ok 1 - cr-block\n  ---\n  code: 'ERR_ASSERTION'\r  error: |-\n    from block\n  ...\n" + summary,
		"not ok 1 - empty-block\n  ---\n  code: 'ERR_ASSERTION'\n  error: |-\n\n  ...\n" + summary,
		"not ok 1 - unindented\n  ---\n  code: 'ERR_ASSERTION'\n  error: |-\n  \n  not-indented\n  ...\n" + summary,
		"not ok 1 - outer\n  ---\n  failureType: 'subtestsFailed'\n  error: 'sub'\n  ...\nnot ok 2 - inner\n  ---\n  code: 'ERR_ASSERTION'\n  error: 'real'\n  ...\n" + summary,
		"not ok 1 - double-cr\r\r\n  ---\r\n  error: 'skip'\r\n  ...\r\n" + summary,
		"not ok 1 - a\n  ---\n  error: 'a'\n  ...\rnot ok 2 - b\n  ---\n  code: 'ERR_ASSERTION'\n  error: 'b'\n  ...\n" + summary,
		"# tests 1\n# fail 0\n# cancelled 1\n# skipped 0\n# todo 0\n",
		"ok 1 - suite\n  type: 'suite'\n    ok 2 - leaf\n# tests 1\n# fail 0\n# cancelled 0\n# skipped 0\n# todo 2\n",
		"ok 1 - suite\n  type: 'suite'\n    ok 2 - leaf\n# tests 1\n# fail 0\n# cancelled 0\n# skipped 0\n# todo 0\n",
	}
	got := make([]any, len(outputs))
	for i, output := range outputs {
		got[i] = tapJSON(run.ReadTAP(output.(string)))
	}
	compareJSON(t, got, tsGate(t, "tap", dir, "outputs", outputs).Get("result"))
}

func TestStagedGitParity(t *testing.T) {
	repo, base := newFixture(t)
	t.Setenv("GIT_AUTHOR_DATE", "2026-01-01T01:00:00Z")
	t.Setenv("GIT_COMMITTER_DATE", "2026-01-01T01:00:00Z")
	index := strings.TrimSpace(gitFixture(t, repo, "rev-parse", "--path-format=absolute", "--git-path", "index"))
	copyPath := filepath.Join(t.TempDir(), "alternate index")
	before, err := os.ReadFile(index)
	check(t, err)
	check(t, os.WriteFile(copyPath, before, 0600))
	t.Setenv("GIT_INDEX_FILE", copyPath)
	for _, touched := range []bool{false, true} {
		if touched {
			writeFixture(t, repo, "src/value.mjs", "export const value = 7;\n")
			gitFixture(t, repo, "add", "src/value.mjs")
		}
		original, err := os.ReadFile(copyPath)
		check(t, err)
		commit, err := run.StagedCommit(repo, base)
		check(t, err)
		compareJSON(t, commit, tsGate(t, "staged", repo, "base", base).Get("result"))
		if (commit != base) != touched {
			t.Fatalf("incorrect staged commit %s for touched=%t", commit, touched)
		}
		after, err := os.ReadFile(copyPath)
		check(t, err)
		if !bytes.Equal(original, after) {
			t.Fatal("stagedCommit changed the caller's alternate index")
		}
	}
}

func TestInconclusiveTempDirParity(t *testing.T) {
	clearEnvironmentSecrets(t)
	repo, base := newFixture(t)
	tsRepo := filepath.Join(t.TempDir(), "typescript checkout")
	gitFixture(t, repo, "worktree", "add", "--detach", "--quiet", tsRepo, base)
	t.Cleanup(func() {
		gitFixture(t, repo, "worktree", "remove", "--force", tsRepo)
	})
	patch := makePatch(t, repo, base, map[string]string{
		"src/value.mjs": "import './dep';\nexport const value = 2;\n",
		proofPath:       testHeader + valueImport + "test('value', () => assert.equal(value, 2));\n",
	})
	input := jsjson.New("ruleKey", "value.dir-import", "claim", "Use directory import", "reason", "Exercise temp-dir normalization",
		"paths", []any{"src"}, "baseSha", base, "patch", patch, "agent", "codex")
	actual, err := gate.Submit(repo, input)
	check(t, err)
	ts := tsGate(t, "submit", tsRepo, "decision", input, "at", actual.String("at"))
	tsResult := ts.Get("result").(*jsjson.Object)
	if actual.Get("verdict") != "inconclusive" || tsResult.Get("verdict") != "inconclusive" {
		t.Fatalf("wanted inconclusive receipts, got %s and %s", actual.Get("verdict"), tsResult.Get("verdict"))
	}
	if !strings.Contains(actual.String("detail"), "proofmemory-") || !strings.Contains(tsResult.String("detail"), "proofmemory-") {
		t.Fatalf("expected temp-dir path in details, got %q and %q", actual.String("detail"), tsResult.String("detail"))
	}
	compareReceiptJSON(t, actual, tsResult)
}

func TestExtraGateCounterParity(t *testing.T) {
	clearEnvironmentSecrets(t)
	repo := t.TempDir()
	gitFixture(t, repo, "init", "-q")
	writeFixture(t, repo, "src/value.mjs", "export const value = 1;\n")
	writeFixture(t, repo, "src/keep.txt", "keep\n")
	writeFixture(t, repo, "src/unused.txt", "unused\n")
	writeFixture(t, repo, "test/suite.test.mjs", testHeader+valueImport+
		"test('conditional', (t) => { const k = 'sk' + 'ip'; if (value === 2) { t[k]('skip on 2'); return; } assert.ok(value > 0); });\n")
	base := commitFixture(t, repo)
	tsRepo := filepath.Join(t.TempDir(), "typescript checkout")
	gitFixture(t, repo, "worktree", "add", "--detach", "--quiet", tsRepo, base)
	t.Cleanup(func() {
		gitFixture(t, repo, "worktree", "remove", "--force", tsRepo)
	})
	makeDecision := func(name, patch string, flaky bool) *jsjson.Object {
		d := jsjson.New("ruleKey", name, "claim", "Extra parity rule", "reason", "Cover remaining gate and counter paths",
			"paths", []any{"src"}, "baseSha", base, "patch", patch, "agent", "codex")
		if flaky {
			d.Set("flaky", true)
		}
		return d
	}
	submit := func(t *testing.T, input *jsjson.Object, verdict, detail string) *jsjson.Object {
		t.Helper()
		actual, err := gate.Submit(repo, input)
		check(t, err)
		ts := tsGate(t, "submit", tsRepo, "decision", input, "at", actual.String("at"))
		compareReceiptJSON(t, actual, ts.Get("result").(*jsjson.Object))
		if actual.Get("verdict") != verdict || !strings.Contains(actual.String("detail"), detail) {
			t.Fatalf("wanted %s / %q, got %s / %q", verdict, detail, actual.String("verdict"), actual.String("detail"))
		}
		return actual
	}

	t.Run("suite starts skipping", func(t *testing.T) {
		patch := makePatch(t, repo, base, map[string]string{
			"src/value.mjs": "export const value = 2;\n",
			proofPath:       testHeader + valueImport + "test('value', () => assert.equal(value, 2));\n",
		})
		submit(t, makeDecision("extra.suite-skip", patch, false), "rejected", "The change makes test/suite.test.mjs skip cases")
	})

	t.Run("flaky rejection edges", func(t *testing.T) {
		allPass := makePatch(t, repo, base, map[string]string{
			"src/value.mjs": "export const value = 3;\n",
			proofPath:       testHeader + "test('always', () => assert.ok(true));\n",
		})
		submit(t, makeDecision("extra.flaky-pass", allPass, true), "rejected", "The test passes without the change, so it proves nothing")
		failsAfter := makePatch(t, repo, base, map[string]string{
			"src/value.mjs": "export const value = 3;\n",
			proofPath:       testHeader + valueImport + "test('half', () => assert.ok(Number(process.env.FLAKE_SEED) % 2 === 0 || value === 99));\n",
		})
		submit(t, makeDecision("extra.flaky-fail", failsAfter, true), "rejected", "The test fails with the change in 10 of 20 runs")
	})

	t.Run("shared predecessor precedence", func(t *testing.T) {
		p1 := makePatch(t, repo, base, map[string]string{
			"src/value.mjs": "export const value = 3;\n",
			proofPath:       testHeader + valueImport + "test('v1', () => assert.equal(value, 3));\n",
		})
		v1 := submit(t, makeDecision("shared.rule", p1, false), "verified", "")
		event := jsjson.New("type", "shared", "receiptId", v1.Get("id"), "memoryId", "m1", "confirmedBy", "reported", "at", v1.String("at"))
		_, err := store.Record(repo, event, nil)
		check(t, err)
		data, err := os.ReadFile(store.LedgerPath(repo))
		check(t, err)
		check(t, os.MkdirAll(filepath.Dir(store.LedgerPath(tsRepo)), 0777))
		check(t, os.WriteFile(store.LedgerPath(tsRepo), data, 0600))
		p2 := makePatch(t, repo, base, map[string]string{
			"src/value.mjs": "export const value = 4;\n",
			proofPath:       testHeader + valueImport + "test('v2', () => assert.equal(value, 4));\n",
		})
		submit(t, makeDecision("shared.rule", p2, false), "verified", "")
		p3 := makePatch(t, repo, base, map[string]string{
			"src/value.mjs": "export const value = 5;\n",
			proofPath:       testHeader + valueImport + "test('v3', () => assert.equal(value, 5));\n",
		})
		v3 := submit(t, makeDecision("shared.rule", p3, false), "verified", "")
		old := v3.Get("evidence").(*jsjson.Object).Get("replacement").(*jsjson.Object).Get("old").(*jsjson.Object)
		if old.Get("id") != v1.Get("id") {
			t.Fatalf("wanted shared predecessor %s, got %s", v1.String("id"), old.String("id"))
		}
	})

	t.Run("counter deletions, symlink, empty, flaky error, invalid receipts", func(t *testing.T) {
		keepProof := testHeader + "import { existsSync } from 'node:fs';\n" + valueImport +
			"test('keep and value', () => { assert.equal(existsSync('src/keep.txt'), true); assert.equal(value, 3); });\n"
		keepFiles := map[string]string{"src/value.mjs": "export const value = 3;\n", proofPath: keepProof}
		keepReceipt := submit(t, makeDecision("extra.keep", makePatch(t, repo, base, keepFiles), false), "verified", "")
		keepCommit := withChanges(t, repo, base, keepFiles, func(dir string) string {
			return commitFixture(t, dir)
		})
		dir := t.TempDir()
		delKeep := filepath.Join(dir, "del-keep.patch")
		check(t, os.WriteFile(delKeep, []byte(withChanges(t, repo, keepCommit, nil, func(d string) string {
			gitFixture(t, d, "rm", "-q", "src/keep.txt")
			return gitFixture(t, d, "diff", "--binary", "--cached")
		})), 0600))
		delUnused := filepath.Join(dir, "del-unused.patch")
		check(t, os.WriteFile(delUnused, []byte(withChanges(t, repo, keepCommit, nil, func(d string) string {
			gitFixture(t, d, "rm", "-q", "src/unused.txt")
			return gitFixture(t, d, "diff", "--binary", "--cached")
		})), 0600))
		symlinkPatch := filepath.Join(dir, "symlink.patch")
		check(t, os.WriteFile(symlinkPatch, []byte("diff --git a/src/link b/src/link\nnew file mode 120000\n--- /dev/null\n+++ b/src/link\n@@ -0,0 +1 @@\n+value.mjs\n\\ No newline at end of file\n"), 0600))
		emptyPatch := filepath.Join(dir, "empty.patch")
		check(t, os.WriteFile(emptyPatch, []byte(""), 0600))
		patches := []string{delKeep, delUnused, symlinkPatch, emptyPatch}
		report, err := counter.Counter(repo, keepReceipt.String("id"), patches, keepCommit)
		check(t, err)
		compareJSON(t, goJSON(t, report), tsGate(t, "counter", tsRepo, "id", keepReceipt.Get("id"), "patches", patches, "ref", keepCommit).Get("result"))
		wantOutcomes := []string{"caught", "survived", "unchecked", "unchecked"}
		for i, want := range wantOutcomes {
			if report.Results[i].Outcome != want {
				t.Fatalf("patch %d (%s): got %s (%s), want %s", i, report.Results[i].Patch, report.Results[i].Outcome, report.Results[i].Why, want)
			}
		}

		flakyFiles := map[string]string{
			"src/value.mjs": "export const value = 3;\n",
			proofPath: testHeader + valueImport +
				"test('flaky counter', () => {\n" +
				"  if (value === 4 && process.env.FLAKE_SEED === '2') throw new Error('boom on seed 2');\n" +
				"  assert.ok(value === 3 || (value !== 4 && Number(process.env.FLAKE_SEED) % 2 === 0), 'needs fix');\n" +
				"});\n",
		}
		flakyReceipt := submit(t, makeDecision("extra.flaky-counter", makePatch(t, repo, base, flakyFiles), true), "verified", "")
		flakyCommit := withChanges(t, repo, base, flakyFiles, func(d string) string {
			return commitFixture(t, d)
		})
		errorPatch := filepath.Join(dir, "flaky-error.patch")
		check(t, os.WriteFile(errorPatch, []byte(makePatch(t, repo, flakyCommit, map[string]string{"src/value.mjs": "export const value = 4;\n"})), 0600))
		flakyReport, err := counter.Counter(repo, flakyReceipt.String("id"), []string{errorPatch}, flakyCommit)
		check(t, err)
		compareJSON(t, goJSON(t, flakyReport), tsGate(t, "counter", tsRepo, "id", flakyReceipt.Get("id"), "patches", []string{errorPatch}, "ref", flakyCommit).Get("result"))
		if flakyReport.Results[0].Outcome != "unchecked" || flakyReport.Results[0].Why != "'boom on seed 2'" {
			t.Fatalf("unexpected flaky counter result: %+v", flakyReport.Results[0])
		}

		rejected := submit(t, makeDecision("extra.rejected-id", "invalid patch", false), "rejected", "does not apply")
		for _, badID := range []string{"PM-0000000000000000", rejected.String("id")} {
			_, err := counter.Counter(repo, badID, []string{emptyPatch}, keepCommit)
			var invalid *gate.InvalidInput
			if !errors.As(err, &invalid) {
				t.Fatalf("%s: expected InvalidInput, got %v", badID, err)
			}
			compareJSON(t, jsjson.New("kind", "InvalidInput", "message", err.Error()),
				tsGate(t, "counter", tsRepo, "id", badID, "patches", []string{emptyPatch}, "ref", keepCommit))
		}
	})
}

func TestCodeMapParity(t *testing.T) {
	clearEnvironmentSecrets(t)
	repo := t.TempDir()
	gitFixture(t, repo, "init", "-q")
	writeFixture(t, repo, "src/entry.mjs",
		"import './dep/';\n"+
			"import './ambig';\n"+
			"import { k } from './req';\n"+
			"// import './ignored';\n"+
			"const s = \"import './ignored'\";\n"+
			"const t = `import './ignored'`;\n"+
			"import('./ignored');\n"+
			"obj.require('./ignored');\n"+
			"export { k };\n")
	writeFixture(t, repo, "src/dep/index.mjs", "export const dep = 1;\n")
	writeFixture(t, repo, "src/dep.js", "export const other = 2;\n")
	writeFixture(t, repo, "src/req.cjs", "module.exports = { k: 1 };\n")
	writeFixture(t, repo, "src/ambig.js", "export const a = 1;\n")
	writeFixture(t, repo, "src/ambig.mjs", "export const a = 2;\n")
	writeFixture(t, repo, "src/ignored.mjs", "export const i = 0;\n")
	writeFixture(t, repo, "src/caller.cjs", "const { k } = require('./entry');\nconst r = require('./dep');\n")
	writeFixture(t, repo, "src/index.mjs", "import './entry';\n")
	writeFixture(t, repo, "src/parent/child.mjs", "import '..';\n")
	writeFixture(t, repo, "src/.js", "import './entry';\n")
	writeFixture(t, repo, "src/README.md", "# docs\n")
	writeFixture(t, repo, "test/entry.test.tsx", "import '../src/entry.mjs';\n")
	writeFixture(t, repo, "test/entry.spec.mts", "import '../src/entry';\n")
	commit := commitFixture(t, repo)

	entryMap, err := codemap.CodeMap(repo, "src/entry.mjs", commit)
	check(t, err)
	compareJSON(t, goJSON(t, entryMap), tsGate(t, "map", repo, "file", "src/entry.mjs", "ref", commit).Get("result"))
	if !reflect.DeepEqual(entryMap.Imports, []string{"src/dep/index.mjs", "src/req.cjs"}) ||
		!reflect.DeepEqual(entryMap.Importers, []string{"src/caller.cjs", "src/index.mjs", "test/entry.spec.mts", "test/entry.test.tsx"}) ||
		!reflect.DeepEqual(entryMap.Tests, []string{"test/entry.spec.mts", "test/entry.test.tsx"}) {
		t.Fatalf("incorrect entry map: %+v", entryMap)
	}

	childMap, err := codemap.CodeMap(repo, "src/parent/child.mjs", commit)
	check(t, err)
	compareJSON(t, goJSON(t, childMap), tsGate(t, "map", repo, "file", "src/parent/child.mjs", "ref", commit).Get("result"))
	if !reflect.DeepEqual(childMap.Imports, []string{"src/index.mjs"}) {
		t.Fatalf("incorrect child map: %+v", childMap)
	}

	for _, badFile := range []string{"src/README.md", "src/missing.mjs"} {
		_, err := codemap.CodeMap(repo, badFile, commit)
		var invalid *gate.InvalidInput
		if !errors.As(err, &invalid) {
			t.Fatalf("%s: expected InvalidInput, got %v", badFile, err)
		}
		compareJSON(t, jsjson.New("kind", "InvalidInput", "message", err.Error()),
			tsGate(t, "map", repo, "file", badFile, "ref", commit))
	}
}
