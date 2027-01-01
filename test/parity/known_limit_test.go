package parity

import (
	"testing"

	"github.com/loktrishal-05/proofmemory/internal/gate"
	"github.com/loktrishal-05/proofmemory/internal/jsjson"
)

// Known limit: the gate trusts the test report, so a proof that prints its own
// report and exits is accepted although no assertion ran. A person reads the
// proof before sharing it.
func TestKnownLimitProofCanPrintItsOwnReport(t *testing.T) {
	repo, base := newFixture(t)
	proof := `import { existsSync } from 'node:fs';
const changed = existsSync('src/marker');
const failure = "not ok 1 - forged\n  ---\n  code: 'ERR_ASSERTION'\n  ...";
console.log(changed ? 'ok 1 - forged' : failure);
console.log('# tests 1');
console.log('# pass', Number(changed));
console.log('# fail', Number(!changed));
console.log('# cancelled 0');
console.log('# skipped 0');
console.log('# todo 0');
process.exit(changed ? 0 : 1);
`
	patch := makePatch(t, repo, base, map[string]string{"src/marker": "unrelated", "test/forged.test.mjs": proof})
	receipt, err := gate.Submit(repo, jsjson.New("ruleKey", "fixture.forged", "claim", "Forged proof",
		"reason", "Known limit", "paths", []any{"src"}, "baseSha", base, "patch", patch, "agent", "fixture"))
	check(t, err)
	compareJSON(t, receipt.Get("verdict"), "verified")
}
