package parity

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/loktrishal-05/proofmemory/internal/jsjson"
	"github.com/loktrishal-05/proofmemory/internal/memory"
	"github.com/loktrishal-05/proofmemory/internal/run"
)

func TestReviewUsesSavedProofAfterBranchDeletesTest(t *testing.T) {
	repo, base, id := publicationFixture(t)
	recordEvent(t, repo, "type", "shared", "receiptId", id, "memoryId", "m1", "confirmedBy", "reported")
	early, err := memory.Review(repo, base, base, false)
	check(t, err)
	compareJSON(t, fieldValues(early, "notTrueAtBase", "id"), []any{id})
	writeValueChange(t, repo)
	healthy := commitFixture(t, repo, "src/value.mjs", proofPath)
	writeFixture(t, repo, "src/addition.mjs", "export const addition = 2;\n")
	goodHead := commitFixture(t, repo, "src/addition.mjs")
	good, err := memory.Review(repo, healthy, goodHead, false)
	check(t, err)
	compareJSON(t, good.Get("findings"), []any{})
	compareJSON(t, good.Get("coverageReduced"), []any{})
	if good.Get("elapsedMs").(float64) <= 0 {
		t.Fatal("missing elapsed time for the successful replay")
	}
	gitFixture(t, repo, "switch", "--quiet", "--detach", healthy)
	check(t, os.Remove(filepath.Join(repo, proofPath)))
	writeFixture(t, repo, "src/value.mjs", "export const value = 1;\n")
	broken := commitFixture(t, repo, "src/value.mjs", proofPath)
	report, err := memory.Review(repo, healthy, broken, false)
	check(t, err)
	compareJSON(t, report.Get("coverageReduced"), []any{})
	compareJSON(t, fieldValues(report, "findings", "id"), []any{id})
	compareJSON(t, fieldValues(report, "findings", "confirmedBy"), []any{"reported"})
	compareJSON(t, fieldValues(report, "findings", "sharedInMeko"), []any{false})
	if problem := fieldValues(report, "findings", "problem")[0].(string); !strings.Contains(problem, "requires the fix") {
		t.Fatalf("finding lacks the saved assertion: %q", problem)
	}
}

func TestReviewCountsDuplicatePassingNamesAtEqualTotals(t *testing.T) {
	repo, base := newFixture(t)
	const content = `import { describe, test } from 'node:test';
import { existsSync } from 'node:fs';
const changed = existsSync('changed') && process.env.FLAKE_SEED === '1';
describe('api', () => {
  for (const name of changed ? ['new', 'same', 'extra'] : ['same', 'old', 'same']) {
    test(name, () => {});
  }
});
`
	recordEvent(t, repo, "type", "receipt", "id", "proof", "ruleKey", "shop.api", "verdict", "verified", "flaky", true,
		"evidence", jsjson.New("withChange", []any{jsjson.New("seed", 1), jsjson.New("seed", 37)}),
		"tests", []any{jsjson.New("path", proofPath, "content", content)})
	writeFixture(t, repo, "changed", "")
	head := commitFixture(t, repo, "changed")
	report, err := memory.Review(repo, base, head, false)
	check(t, err)
	compareJSON(t, report.Get("findings"), []any{})
	compareJSON(t, report.Get("coverageReduced"), []any{jsjson.New("id", "proof", "ruleKey", "shop.api",
		"missing", []any{"api > old", "api > same"})})
}

func seededReviewProof(t *testing.T, repo, base, key, path, content string) string {
	t.Helper()
	return cliSeedVerified(t, repo, key, "Fixture claim", "Fixture reason", []string{"src"}, base, "fixture",
		"patch for "+key, nil, []map[string]any{{"path": path, "content": content}}, "fixture assertion")
}

func TestStrictReviewCountsDuplicateLossSkipsAndTimeouts(t *testing.T) {
	repo, base, _ := publicationFixture(t)
	const content = `import { test } from 'node:test';
import { existsSync } from 'node:fs';
const changed = existsSync('changed');
const seed = process.env.FLAKE_SEED;
test('same', () => {});
test(changed && seed === '1' ? 'other' : 'same', () => {});
test('late', { timeout: 100 }, async t => {
  if (changed && seed === '2') {
    t.skip();
  }
  if (changed && seed === '3') {
    await new Promise(resolve => setTimeout(resolve, 300));
  }
});
`
	mixed := seededReviewProof(t, repo, base, "mixed", "test/extra.test.mjs", content)
	broken := seededReviewProof(t, repo, base, "broken", "test/extra.test.mjs", "import './missing.mjs';")
	writeValueChange(t, repo)
	healthy := commitFixture(t, repo, "src/value.mjs", proofPath)
	writeFixture(t, repo, "changed", "")
	head := commitFixture(t, repo, "changed")
	report, err := memory.Review(repo, healthy, head, true)
	check(t, err)
	totals := report.Get("totals").(*jsjson.Object)
	compareJSON(t, report.Get("inconclusive"), true)
	compareJSON(t, totals.Get("active"), 3)
	compareJSON(t, totals.Get("eligible"), 2)
	compareJSON(t, totals.Get("base").(*jsjson.Object).Get("errors"), 3)
	compareJSON(t, totals.Get("head").(*jsjson.Object).Get("errors"), 1)
	compareJSON(t, totals.Get("head").(*jsjson.Object).Get("skipped"), 1)
	compareJSON(t, report.Get("findings"), []any{})
	compareJSON(t, report.Get("coverageReduced"), []any{jsjson.New("id", mixed, "ruleKey", "mixed", "seed", 1, "missing", []any{"same"})})
	compareJSON(t, fieldValues(report, "couldNotCheck", "id"), []any{mixed, mixed, broken, broken, broken})
	compareJSON(t, fieldValues(report, "couldNotCheck", "seed"), []any{2, 3, 1, 2, 3})
}

func TestStrictReviewCannotDetectWeakerImportedAssertion(t *testing.T) {
	repo, base, original := publicationFixture(t)
	const helper = "src/check.mjs"
	const source = "import assert from 'node:assert/strict';\nexport const check = n => assert.equal(n, 1);\n"
	const proof = "import { test } from 'node:test';\nimport { check } from '../src/check.mjs';\ntest('same', () => check(1));\n"
	seededReviewProof(t, repo, base, "helper", "test/helper.test.mjs", proof)
	_, err := memory.Revoke(repo, original, "Focus on the helper")
	check(t, err)
	writeValueChange(t, repo)
	writeFixture(t, repo, helper, source)
	writeFixture(t, repo, "test/helper.test.mjs", proof)
	healthy := commitFixture(t, repo, "src/value.mjs", proofPath, helper, "test/helper.test.mjs")
	writeFixture(t, repo, helper, strings.Replace(source, "equal(n, 1)", "ok(n)", 1))
	head := commitFixture(t, repo, helper)
	report, err := memory.Review(repo, healthy, head, true)
	check(t, err)
	compareJSON(t, report.Get("coverageReduced"), []any{})
	compareJSON(t, report.Get("findings"), []any{})
	compareJSON(t, report.Get("inconclusive"), false)
}

func TestRecallAndReviewCheckLaterRecordedSeed(t *testing.T) {
	for _, marker := range []string{"fail", "skip"} {
		t.Run(marker, func(t *testing.T) {
			repo, base := newFixture(t)
			const id = "PM-0123456789abcdef"
			content := testHeader + `import { existsSync } from 'node:fs';
test('seeded', t => {
  if (process.env.FLAKE_SEED === '37') {
    if (existsSync('skip')) {
      return t.skip();
    }
    assert.ok(!existsSync('fail'), 'seed failed');
  }
});
`
			recordEvent(t, repo, "type", "receipt", "id", id, "verdict", "verified", "flaky", true,
				"evidence", jsjson.New("withChange", []any{jsjson.New("seed", 1), jsjson.New("seed", 37)}),
				"tests", []any{jsjson.New("path", proofPath, "content", content)})
			recordEvent(t, repo, "type", "shared", "receiptId", id, "memoryId", "m1")
			writeFixture(t, repo, marker, "")
			head := commitFixture(t, repo, marker)
			got, err := memory.Recall(repo, recallAnswer(id), head, memory.RecallOpts{})
			check(t, err)
			compareJSON(t, got.Get("rules"), []any{})
			if marker == "skip" {
				compareJSON(t, got.Get("notTrueHere"), []any{})
				compareJSON(t, fieldValues(got, "couldNotCheck", "id"), []any{id})
				compareJSON(t, fieldValues(got, "couldNotCheck", "why"), []any{"Proof test skipped cases"})
				skipped, err := memory.Review(repo, head, base, false)
				check(t, err)
				compareJSON(t, skipped.Get("inconclusive"), true)
				compareJSON(t, fieldValues(skipped, "couldNotCheck", "id"), []any{id})
				compareJSON(t, skipped.Get("notTrueAtBase"), []any{})
			} else {
				compareJSON(t, got.Get("couldNotCheck"), []any{})
				compareJSON(t, fieldValues(got, "notTrueHere", "id"), []any{id})
				compareJSON(t, fieldValues(got, "notTrueHere", "why"), []any{"Assertion failed"})
			}
			report, err := memory.Review(repo, base, head, false)
			check(t, err)
			compareJSON(t, fieldValues(report, "findings", "id"), []any{id})
		})
	}
}

func TestRecallLeavesAssertionWithSkipUnchecked(t *testing.T) {
	repo, base := newFixture(t)
	const id = "PM-0123456789abcdef"
	recordProof(t, repo, id, "partial", "Claim", "Reason", []any{"src"},
		testHeader+"test.skip('skipped', () => {});\ntest('failed', () => assert.fail());\n")
	recordEvent(t, repo, "type", "shared", "receiptId", id, "memoryId", "m1")
	got, err := memory.Recall(repo, recallAnswer(id), base, memory.RecallOpts{})
	check(t, err)
	compareJSON(t, got.Get("notTrueHere"), []any{})
	compareJSON(t, fieldValues(got, "couldNotCheck", "why"), []any{"Proof test skipped cases"})
}

const waitingProof = testHeader + `import { existsSync } from 'node:fs';
test('wait for fixture update', async () => {
  const deadline = Date.now() + 8000;
  while (!existsSync('release') && Date.now() < deadline) {
    await new Promise(resolve => setTimeout(resolve, 25));
  }
  assert.ok(existsSync('release'), 'fixture did not release the proof');
});
`

func changeDuringReplay(t *testing.T, repo string, replay func() (*jsjson.Object, error), change func()) *jsjson.Object {
	t.Helper()
	type outcome struct {
		report *jsjson.Object
		err    error
	}
	const savedProof = "test/waiting.test.mjs"
	done := make(chan outcome, 1)
	go func() {
		report, err := replay()
		done <- outcome{report, err}
	}()
	deadline := time.After(20 * time.Second)
	tick := time.NewTicker(35 * time.Millisecond)
	defer tick.Stop()
	changed := false
	released := map[string]bool{}
	for {
		select {
		case got := <-done:
			check(t, got.err)
			if !changed {
				t.Fatal("replay finished before the fixture could change the ledger")
			}
			return got.report
		case <-deadline:
			t.Fatal("timed out waiting for proof replay")
		case <-tick.C:
			// Listing can fail while a worktree is being added or removed, so try again on the next tick.
			items, err := run.Git(repo, []string{"worktree", "list", "--porcelain", "-z"}, nil)
			if err != nil {
				continue
			}
			for _, row := range strings.Split(items, "\x00") {
				dir, ok := strings.CutPrefix(row, "worktree ")
				if !ok || released[dir] {
					continue
				}
				if _, err := os.Stat(filepath.Join(dir, savedProof)); err != nil {
					continue
				}
				if !changed {
					change()
					changed = true
				}
				check(t, os.WriteFile(filepath.Join(dir, "release"), nil, 0600))
				released[dir] = true
			}
		}
	}
}

func TestStrictReviewRechecksMovedRefAndRevokedProof(t *testing.T) {
	repo, base := newFixture(t)
	id := seededReviewProof(t, repo, base, "waiting", "test/waiting.test.mjs", waitingProof)
	writeFixture(t, repo, "src/value.mjs", fixedValueSource)
	healthy := commitFixture(t, repo, "src/value.mjs")
	gitFixture(t, repo, "branch", "candidate", healthy)
	report := changeDuringReplay(t, repo, func() (*jsjson.Object, error) {
		return memory.Review(repo, healthy, "candidate", true)
	}, func() {
		gitFixture(t, repo, "update-ref", "refs/heads/candidate", base)
		_, err := memory.Revoke(repo, id, "Withdraw during review")
		check(t, err)
	})
	compareJSON(t, report.Get("head"), healthy)
	compareJSON(t, report.Get("findings"), []any{})
	compareJSON(t, report.Get("incomplete"), []any{"Head ref changed or became unavailable", "Active proofs changed"})
	compareJSON(t, report.Get("inconclusive"), true)
}

func TestRecallRechecksRevocationDuringReplay(t *testing.T) {
	repo, base := newFixture(t)
	id := seededReviewProof(t, repo, base, "waiting", "test/waiting.test.mjs", waitingProof)
	recordEvent(t, repo, "type", "shared", "receiptId", id, "memoryId", "m1", "confirmedBy", "reported")
	got := changeDuringReplay(t, repo, func() (*jsjson.Object, error) {
		return memory.Recall(repo, recallAnswer(id), base, memory.RecallOpts{Explain: s3BoolPtr(true)})
	}, func() {
		_, err := memory.Revoke(repo, id, "Withdraw during replay")
		check(t, err)
	})
	compareJSON(t, fieldValues(got, "events", "status"), []any{"revoked"})
	compareJSON(t, got.Get("rules"), []any{})
	compareJSON(t, got.Get("omitted"), []any{})
}

func TestRecallExplainCurrentShareAfterRevokingSuccessor(t *testing.T) {
	repo, base := newFixture(t)
	a := recallProof(t, repo, 1, "key", []any{"src"}, "assert.ok(true)")
	b := recallProof(t, repo, 2, "key", []any{"src"}, "assert.ok(true)")
	c := recallProof(t, repo, 3, "key", []any{"src"}, "assert.ok(true)")
	const draft = "PM-0000000000000004"
	recordProof(t, repo, draft, "key", "draft", "why", []any{"src"}, testHeader+"test('proof', () => {});")
	explain := func(ids ...string) *jsjson.Object {
		t.Helper()
		got, err := memory.Recall(repo, jsjson.New("results", []any{jsjson.New("chunk_text", strings.Join(append([]string{a, a}, ids...), " "),
			"metadata_filters", jsjson.New("successor", draft))}), "HEAD", memory.RecallOpts{Explain: s3BoolPtr(true)})
		check(t, err)
		return got
	}
	stale := explain()
	compareJSON(t, stale.Get("commit"), base)
	compareJSON(t, stale.Get("events"), []any{jsjson.New("id", a, "status", "superseded", "successor", b, "current", c, "currentCheck", "untested")})
	compareJSON(t, stale.Get("rules"), []any{})
	for _, text := range []string{"é1", "why1", "draft", draft} {
		if strings.Contains(jsjson.Stringify(stale, 0), text) {
			t.Errorf("superseded hit returned %q", text)
		}
	}
	both := explain(c, c)
	compareJSON(t, both.Get("events"), []any{
		jsjson.New("id", a, "status", "superseded", "successor", b, "current", c, "currentCheck", "passed"),
		jsjson.New("id", c, "status", "passed"),
	})
	compareJSON(t, fieldValues(both, "rules", "id"), []any{c})
	_, err := memory.Revoke(repo, c, "obsolete")
	check(t, err)
	compareJSON(t, fieldValues(explain(), "events", "current"), []any{nil})
	recordEvent(t, repo, "type", "shared", "receiptId", draft, "memoryId", "later")
	later := explain()
	compareJSON(t, later.Get("events"), []any{jsjson.New("id", a, "status", "superseded", "successor", b, "current", draft, "currentCheck", "untested")})
	compareJSON(t, later.Get("rules"), []any{})
}
