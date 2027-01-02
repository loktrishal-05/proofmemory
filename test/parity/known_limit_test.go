package parity

import (
	"testing"

	"github.com/loktrishal-05/proofmemory/internal/gate"
	"github.com/loktrishal-05/proofmemory/internal/jsjson"
)

// Known limit: the gate trusts the test report, so a proof that loads the
// changed module, prints its own report and exits is accepted although no
// assertion ran. Submission refuses the direct spelling, but indirect access
// gets through. A person reads the proof before sharing it.
func TestKnownLimitProofCanPrintItsOwnReport(t *testing.T) {
	repo, base := newFixture(t)
	proof := `import { existsSync } from 'node:fs';
const print = globalThis['console'].log;
const changed = existsSync('src/marker.mjs');
if (changed) {
  await import('../src/marker.mjs');
}
const failure = "not ok 1 - forged\n  ---\n  code: 'ERR_ASSERTION'\n  ...";
print(changed ? 'ok 1 - forged' : failure);
print('# tests 1');
print('# pass', Number(changed));
print('# fail', Number(!changed));
print('# cancelled 0');
print('# skipped 0');
print('# todo 0');
process['exit'](changed ? 0 : 1);
`
	patch := makePatch(t, repo, base, map[string]string{"src/marker.mjs": "export const unrelated = true;\n", "test/forged.test.mjs": proof})
	receipt, err := gate.Submit(repo, jsjson.New("ruleKey", "fixture.forged", "claim", "Forged proof",
		"reason", "Known limit", "paths", []any{"src"}, "baseSha", base, "patch", patch, "agent", "fixture"))
	check(t, err)
	compareJSON(t, receipt.Get("verdict"), "verified")
}
