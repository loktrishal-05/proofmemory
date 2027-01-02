package parity

import (
	"strings"
	"testing"

	"github.com/loktrishal-05/proofmemory/internal/gate"
	"github.com/loktrishal-05/proofmemory/internal/jsjson"
)

// A linked file could let a proof read outside its checkout, so nothing runs.
func TestSubmitWithATrackedSymlinkIsInconclusive(t *testing.T) {
	repo, start := newFixture(t)
	patch := makePatch(t, repo, start, map[string]string{"src/marker": "x", "test/m.test.mjs": "import 'node:test';\n"})
	writeFixture(t, repo, "src/target", "outside")
	blob := gitFixture(t, repo, "hash-object", "-w", "src/target")
	gitFixture(t, repo, "update-index", "--add", "--cacheinfo", "120000,"+strings.TrimSpace(blob)+",src/link")
	gitFixture(t, repo, "-c", "user.name=t", "-c", "user.email=t@example.invalid", "commit", "-qm", "link")
	base := strings.TrimSpace(gitFixture(t, repo, "rev-parse", "HEAD"))
	receipt, err := gate.Submit(repo, jsjson.New("ruleKey", "fixture.link", "claim", "Linked file",
		"reason", "Hardening", "paths", []any{"src"}, "baseSha", base, "patch", patch, "agent", "fixture"))
	check(t, err)
	compareJSON(t, receipt.Get("verdict"), "inconclusive")
}
