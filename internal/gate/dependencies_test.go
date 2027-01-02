package gate

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/loktrishal-05/proofmemory/internal/jsjson"
	"github.com/loktrishal-05/proofmemory/internal/run"
)

func submissionRepo(t *testing.T) (string, func(...string) string) {
	t.Helper()
	dir := t.TempDir()
	git := func(args ...string) string {
		t.Helper()
		out, err := run.Git(dir, args, nil)
		if err != nil {
			t.Fatal(err)
		}
		return strings.TrimSpace(out)
	}
	git("init", "-q")
	git("config", "user.name", "test")
	git("config", "user.email", "test@example.org")
	return dir, git
}

func TestSubmitWarnsOnlyForNewLookalikes(t *testing.T) {
	dir, git := submissionRepo(t)
	write := func(name, content string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content+"\n"), 0644); err != nil {
			t.Fatal(err)
		}
	}
	write("package.json", `{"dependencies":{"jestt":"1"}}`)
	write("dependencies.cjs", `module.exports = {}`)
	git("add", "package.json", "dependencies.cjs")
	git("commit", "-qm", "base")
	write("package.json", `{"dependencies":{"jestt":"2","react":"1","recat":"1","axio":"1"},"devDependencies":{"exprexs":"1","lodassh":"1"}}`)
	write("dependencies.cjs", `module.exports = require('./package.json').dependencies`)
	write("manifest.test.cjs", `const { test } = require('node:test')
const assert = require('node:assert/strict')
test('requires React', () => {
  assert.equal(require('./dependencies.cjs').react, '1')
})`)
	git("add", ".")
	receipt, err := Submit(dir, jsjson.New(
		"ruleKey", "app.react", "claim", "Declare React", "reason", "Required by the app",
		"paths", []any{"package.json", "dependencies.cjs"}, "agent", "test", "baseSha", git("rev-parse", "HEAD"),
		"patch", git("diff", "--cached", "--binary")+"\n",
	))
	if err != nil {
		t.Fatal(err)
	}
	detail := receipt.String("detail")
	if receipt.String("verdict") != "verified" || strings.Count(detail, "Warning") != 4 || strings.Contains(detail, "jestt") {
		t.Fatalf("%s: %s", receipt.String("verdict"), detail)
	}
	for _, name := range []string{"recat", "axio", "exprexs", "lodassh"} {
		if !strings.Contains(detail, name) {
			t.Errorf("missing %s in %s", name, detail)
		}
	}
}

func TestDependencyWarningsResolveAliases(t *testing.T) {
	dir, git := submissionRepo(t)
	writeManifest := func(content string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, "package.json"), []byte(content), 0644); err != nil {
			t.Fatal(err)
		}
		git("add", "package.json")
	}
	writeManifest(`{"dependencies":{"existing":"npm:jestt@1","client":"npm:react@1"}}`)
	git("commit", "-qm", "base")
	writeManifest("\ufeff" + `{"dependencies":{"client":"npm:recat@1","reactt":"npm:react@1","server":"NPM:exprexs","scoped":"npm:@fixture/lodassh@1"},"devDependencies":{"renamed":"npm:jestt@2"}}`)
	warnings := dependencyWarnings(dir, []Change{{Path: "package.json", Status: "M"}})
	want := "Warning: package.json adds dependency \"exprexs\" one edit from \"express\"\n" +
		"Warning: package.json adds dependency \"recat\" one edit from \"react\""
	if warnings != want {
		t.Fatalf("warnings = %q, want %q", warnings, want)
	}
}
