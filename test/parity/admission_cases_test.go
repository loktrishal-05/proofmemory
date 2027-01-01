package parity

import (
	"os"
	"strings"
	"testing"

	"github.com/loktrishal-05/proofmemory/internal/gate"
	"github.com/loktrishal-05/proofmemory/internal/jsjson"
	"github.com/loktrishal-05/proofmemory/internal/memory"
	"github.com/loktrishal-05/proofmemory/internal/store"
)

const fixedValueSource = "export const value = 2;\n"
const fixedValueProof = testHeader + valueImport + "import { readdirSync } from 'node:fs';\n" +
	"test('value', () => { assert.ok(readdirSync('src').includes('value.mjs')); assert.equal(value, 2, 'requires the fix'); });\n"

func valueDecision(t *testing.T, repo, base, key, claim string) *jsjson.Object {
	t.Helper()
	patch := makePatch(t, repo, base, map[string]string{"src/value.mjs": fixedValueSource, proofPath: fixedValueProof})
	return jsjson.New("ruleKey", key, "claim", claim, "reason", "A focused proof",
		"paths", []any{"src"}, "baseSha", base, "patch", patch, "agent", "fixture")
}

func writeValueChange(t *testing.T, repo string) {
	t.Helper()
	writeFixture(t, repo, "src/value.mjs", fixedValueSource)
	writeFixture(t, repo, proofPath, fixedValueProof)
}

func TestConcurrentSubmissionsReuseReceipt(t *testing.T) {
	repo, base := newFixture(t)
	decision := valueDecision(t, repo, base, "fixture.value", "Use the proven value")
	type submission struct {
		receipt *jsjson.Object
		err     error
	}
	start := make(chan struct{})
	done := make(chan submission, 2)
	for range 2 {
		go func() {
			<-start
			receipt, err := gate.Submit(repo, decision)
			done <- submission{receipt, err}
		}()
	}
	close(start)
	first, second := <-done, <-done
	check(t, first.err)
	check(t, second.err)
	if first.receipt.String("verdict") != "verified" || first.receipt.String("hash") == "" ||
		first.receipt.String("hash") != second.receipt.String("hash") {
		t.Fatalf("submissions returned different receipts: %s and %s", jsjson.Stringify(first.receipt, 0), jsjson.Stringify(second.receipt, 0))
	}
	audit, err := store.Audit(repo, nil)
	check(t, err)
	if !audit.OK || len(audit.Records) != 1 {
		t.Fatalf("expected one valid ledger entry: %+v", audit)
	}
}

func TestReplacementAdmissionAndPublicationPreview(t *testing.T) {
	clearEnvironmentSecrets(t)
	repo, base := newFixture(t)
	old, err := gate.Submit(repo, valueDecision(t, repo, base, "fixture.value", "Use the proven value"))
	check(t, err)
	compareJSON(t, old.Get("verdict"), "verified")
	oldID := old.String("id")
	recordEvent(t, repo, "type", "shared", "receiptId", oldID)
	cliSeedVerified(t, repo, "fixture.value", "Draft", "Fixture reason", []string{"src"}, base, "fixture",
		"draft patch", nil, []map[string]any{{"path": proofPath, "content": fixedValueProof}}, "requires the fix")
	writeValueChange(t, repo)
	nextBase := commitFixture(t, repo, "src/value.mjs", proofPath)
	patch := makePatch(t, repo, nextBase, map[string]string{
		"src/value.mjs": "export const value = 3;\n",
		proofPath:       strings.Replace(fixedValueProof, "equal(value, 2", "equal(value, 3", 1),
	})
	next, err := gate.Submit(repo, jsjson.New("ruleKey", "fixture.value", "claim", "Raise the proven value",
		"reason", "A focused proof", "paths", []any{"src"}, "baseSha", nextBase, "patch", patch, "agent", "fixture"))
	check(t, err)
	compareJSON(t, next.Get("verdict"), "verified")
	path := store.LedgerPath(repo)
	before, err := os.ReadFile(path)
	check(t, err)
	preview, err := memory.Publication(repo, next.String("id"), nil, nil)
	check(t, err)
	receipt := preview.Get("receipt").(*jsjson.Object)
	compareJSON(t, receipt.Get("evidence").(*jsjson.Object).Get("replacement"), jsjson.New(
		"old", jsjson.New("id", oldID, "base", "pass", "changed", "fail"),
		"new", jsjson.New("id", next.String("id"), "base", "fail", "changed", "pass"),
	))
	after, err := os.ReadFile(path)
	check(t, err)
	if string(after) != string(before) {
		t.Fatal("publication preview changed the ledger")
	}
	history, err := store.Receipts(repo)
	check(t, err)
	if history[oldID].Status != "shared" {
		t.Fatal("the draft superseded a shared receipt")
	}
}

func TestReplacementAllowsAnOldProofWithErrorsAndSkips(t *testing.T) {
	repo, base := newFixture(t)
	decision := valueDecision(t, repo, base, "fixture.value", "Use the proven value")
	content := testHeader + valueImport + `
test('old proof', t => {
  if (value === 1) {
    return t.skip();
  }
  if (process.env.FLAKE_SEED === '1') {
    assert.fail('first seed failed');
  }
  throw new Error('cannot check');
});
`
	recordEvent(t, repo, "type", "receipt", "id", "old", "ruleKey", decision.Get("ruleKey"), "verdict", "verified",
		"flaky", true, "evidence", jsjson.New("withChange", []any{jsjson.New("seed", 1), jsjson.New("seed", 37)}),
		"tests", []any{jsjson.New("path", proofPath, "content", content)})
	recordEvent(t, repo, "type", "receipt", "id", "withdrawn", "ruleKey", decision.Get("ruleKey"), "verdict", "verified")
	recordEvent(t, repo, "type", "revoked", "receiptId", "withdrawn")
	receipt, err := gate.Submit(repo, decision)
	check(t, err)
	compareJSON(t, receipt.Get("verdict"), "verified")
	compareJSON(t, receipt.Get("evidence").(*jsjson.Object).Get("replacement"), jsjson.New(
		"old", jsjson.New("id", "old", "base", "error", "changed", "error"),
		"new", jsjson.New("id", receipt.String("id"), "base", "fail", "changed", "pass"),
	))
}
