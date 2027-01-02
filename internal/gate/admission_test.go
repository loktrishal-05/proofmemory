package gate

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/loktrishal-05/proofmemory/internal/jsjson"
	"github.com/loktrishal-05/proofmemory/internal/run"
)

func TestPassingSeed(t *testing.T) {
	seeds := []int{1, 2, 3}
	runs := []run.TestRun{{Outcome: "fail"}, {Outcome: "pass", Skipped: 1}, {Outcome: "pass"}}
	if seed, ok := passingSeed(seeds, runs); !ok || seed != 3 {
		t.Fatalf("passingSeed = %d, %v, want 3, true", seed, ok)
	}
	if seed, ok := passingSeed(seeds[:2], runs[:2]); ok {
		t.Fatalf("passingSeed = %d, true with no eligible run", seed)
	}
}

func TestAdmissionRequiresSourceExecution(t *testing.T) {
	for _, tc := range []struct {
		name   string
		file   string
		body   string
		want   string
		detail string
	}{
		{"read source", "source.cjs", "assert.match(readFileSync('./source.cjs', 'utf8'), /after/);", "rejected", "did not execute"},
		{"execute commonjs", "source.cjs", "assert.equal(require('./source.cjs'), 'after');", "verified", ""},
		{"execute module", "source.mjs", "assert.equal((await import('./source.mjs')).default, 'after');", "verified", ""},
		{"non-JavaScript", "source.txt", "assert.match(readFileSync('./source.txt', 'utf8'), /after/);", "rejected", "non-JavaScript"},
		{"delete JavaScript", "source.cjs", "assert.equal(existsSync('./source.cjs'), false);", "rejected", "deletions"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir, git := submissionRepo(t)
			write := func(name, content string) {
				t.Helper()
				if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0600); err != nil {
					t.Fatal(err)
				}
			}
			template := "module.exports = '%s';\n"
			if tc.file == "source.mjs" {
				template = "export default '%s';\n"
			}
			write(tc.file, strings.Replace(template, "%s", "before", 1))
			git("add", "--", tc.file)
			git("commit", "-qm", "base source")
			base := git("rev-parse", "HEAD")
			if tc.name == "delete JavaScript" {
				git("rm", "--", tc.file)
			} else {
				write(tc.file, strings.Replace(template, "%s", "after", 1))
			}
			write("proof.test.cjs", "const test = require('node:test');\nconst assert = require('node:assert/strict');\n"+
				"const { readFileSync, existsSync } = require('node:fs');\ntest('proof', async () => { "+tc.body+" });\n")
			git("add", ".")
			patch := git("diff", "--cached", "--binary") + "\n"
			receipt, err := Submit(dir, jsjson.New(
				"ruleKey", "test.source", "claim", "Uses source", "reason", "Check admission",
				"paths", []any{tc.file}, "agent", "test", "baseSha", base, "patch", patch,
			))
			if err != nil {
				t.Fatal(err)
			}
			if receipt.String("verdict") != tc.want || !strings.Contains(receipt.String("detail"), tc.detail) {
				t.Fatalf("got %s: %s", receipt.String("verdict"), receipt.String("detail"))
			}
		})
	}
}

func TestTestEditRejectsAddedConstantAssertions(t *testing.T) {
	for _, after := range []string{
		"assert.ok(true)",
		"assert ( -2.5 )",
		"assert.strictEqual(\n 'value', 'value', 'message')",
		"assert.equal(0xA, 0xA)",
	} {
		err := checkTestEdit("proof.test.js", "assert.ok(actual)", after)
		if err == nil || !strings.Contains(err.Error(), "constant assertion") {
			t.Errorf("%s: got %v", after, err)
		}
	}
	for _, after := range []string{
		"assert.ok ( true ); assert.equal(actual, 1)",
		"assert.ok(true); assert.ok(true && actual)",
	} {
		if err := checkTestEdit("proof.test.js", "assert.ok(true); assert.ok(actual)", after); err != nil {
			t.Errorf("%s: %v", after, err)
		}
	}
}
