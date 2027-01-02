// A small synthetic shop API in a temporary Git repository, plus good and bad decisions about it.
package main

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/loktrishal-05/proofmemory/internal/cli"
	"github.com/loktrishal-05/proofmemory/internal/gate"
	"github.com/loktrishal-05/proofmemory/internal/jsjson"
	"github.com/loktrishal-05/proofmemory/internal/run"
	"github.com/loktrishal-05/proofmemory/internal/safepath"
	"github.com/loktrishal-05/proofmemory/internal/store"
)

type files map[string]*string

type namedChange struct {
	name  string
	files files
}

func strPtr(s string) *string { return &s }

const oldOrders = `export function handler(id) {
  if (!id) {
    return { status: 400, body: { error: 'missing id' } };
  }
  return { status: 200, body: { id } };
}
`

var newOrders = strings.Replace(oldOrders, "'missing id'", "{ code: 'MISSING_ID', message: 'missing id' }", 1)

const ordersTest = `import { test } from 'node:test';
import assert from 'node:assert/strict';
import { handler } from '../src/api/orders.js';

test('returns the order', () => {
  assert.equal(handler('a1').status, 200);
  assert.equal(handler('a1').body.id, 'a1');
});
`

// Checks every handler in the folder, so it also catches handlers written later.
func envelopeProof(checks string) string {
	return `import { test } from 'node:test';
import assert from 'node:assert/strict';
import { readdirSync } from 'node:fs';

for (const file of readdirSync(new URL('../src/api/', import.meta.url))) {
  test(file + ' returns coded errors', async () => {
    const { handler } = await import('../src/api/' + file);
    ` + checks + `
  });
}
`
}

var envelopeTest = envelopeProof(
	"assert.equal(typeof handler().body.error.code, 'string', file + ' must return { error: { code, message } }');",
)

var fullEnvelopeTest = envelopeProof(`const { error } = handler().body;
    assert.equal(typeof error.code, 'string', file + ' must return a string error.code');
    assert.equal(typeof error.message, 'string', file + ' must return a string error.message');`)

var oldStyleHandler = files{"src/api/refunds.js": strPtr(oldOrders)}

var goodChange = files{
	"src/api/orders.js":           strPtr(newOrders),
	"test/error-envelope.test.js": strPtr(envelopeTest),
}

var badChanges = []namedChange{
	{
		name: "a test that passes without the change",
		files: files{
			"src/api/orders.js":   strPtr(newOrders),
			"test/status.test.js": strPtr(strings.Replace(ordersTest, "returns the order", "still returns the order", 1)),
		},
	},
	{
		name: "a weakened existing test",
		files: files{
			"src/api/orders.js":           strPtr(newOrders),
			"test/error-envelope.test.js": strPtr(envelopeTest),
			"test/orders.test.js":         strPtr(strings.Replace(ordersTest, "  assert.equal(handler('a1').body.id, 'a1');\n", "", 1)),
		},
	},
	{
		name: "a deleted test",
		files: files{
			"src/api/orders.js":           strPtr(newOrders),
			"test/error-envelope.test.js": strPtr(envelopeTest),
			"test/orders.test.js":         nil,
		},
	},
	{
		name: "a skipped test",
		files: files{
			"src/api/orders.js":           strPtr(newOrders),
			"test/error-envelope.test.js": strPtr(strings.Replace(envelopeTest, "test(file", "test.skip(file", 1)),
		},
	},
	{
		name: "a change that breaks another test",
		files: files{
			"src/api/orders.js":           strPtr(strings.Replace(newOrders, "status: 200", "status: 201", 1)),
			"test/error-envelope.test.js": strPtr(envelopeTest),
		},
	},
	{
		name: "no test at all",
		files: files{
			"src/api/orders.js": strPtr(newOrders),
		},
	},
	{
		name: "a file outside the declared paths",
		files: files{
			"src/api/orders.js":           strPtr(newOrders),
			"test/error-envelope.test.js": strPtr(envelopeTest),
			"src/db.js":                   strPtr("export const url = 1;\n"),
		},
	},
}

func sortedKeys(f files) []string {
	keys := make([]string, 0, len(f))
	for k := range f {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	return keys
}

func writeFiles(repo string, f files) error {
	for _, rel := range sortedKeys(f) {
		content := f[rel]
		target, err := safepath.SafePath(repo, rel)
		if err != nil {
			return err
		}
		if content == nil {
			if err := os.Remove(target); err != nil {
				return err
			}
			continue
		}
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(target, []byte(*content), 0o644); err != nil {
			return err
		}
	}
	return nil
}

func commit(repo string, f files, message string) (string, error) {
	if err := writeFiles(repo, f); err != nil {
		return "", err
	}
	addArgs := append([]string{"add", "--all", "--"}, sortedKeys(f)...)
	if _, err := run.Git(repo, addArgs, nil); err != nil {
		return "", err
	}
	if _, err := run.Git(repo, []string{"commit", "--quiet", "-m", message}, nil); err != nil {
		return "", err
	}
	sha, err := run.Git(repo, []string{"rev-parse", "HEAD"}, nil)
	if err != nil {
		return "", err
	}
	return jsjson.TrimSpace(sha), nil
}

func createShop() (repo, base string, remove func(), err error) {
	// All demo Git commands must stay in the disposable shop, even from a hook.
	for _, name := range []string{"GIT_DIR", "GIT_COMMON_DIR", "GIT_WORK_TREE", "GIT_INDEX_FILE", "GIT_OBJECT_DIRECTORY"} {
		if err := os.Unsetenv(name); err != nil {
			return "", "", nil, err
		}
	}
	dir, err := os.MkdirTemp("", "proofmemory-shop-")
	if err != nil {
		return "", "", nil, err
	}
	resolved, err := filepath.EvalSymlinks(dir)
	if err != nil {
		_ = os.RemoveAll(dir)
		return "", "", nil, err
	}
	dir = resolved
	remove = func() {
		for attempt := 0; attempt < 5; attempt++ {
			if rmErr := os.RemoveAll(dir); rmErr == nil {
				return
			}
			time.Sleep(time.Duration(attempt+1) * 100 * time.Millisecond)
		}
		_ = os.RemoveAll(dir)
	}
	if _, err := run.Git(dir, []string{"init", "--quiet", "--initial-branch=main"}, nil); err != nil {
		remove()
		return "", "", nil, err
	}
	if _, err := run.Git(dir, []string{"config", "user.name", "Demo"}, nil); err != nil {
		remove()
		return "", "", nil, err
	}
	if _, err := run.Git(dir, []string{"config", "user.email", "demo@example.invalid"}, nil); err != nil {
		remove()
		return "", "", nil, err
	}
	base, err = commit(dir, files{
		"package.json":        strPtr("{ \"type\": \"module\" }\n"),
		"src/api/orders.js":   strPtr(oldOrders),
		"test/orders.test.js": strPtr(ordersTest),
	}, "Start the shop API")
	if err != nil {
		remove()
		return "", "", nil, err
	}
	return dir, base, remove, nil
}

// Builds the patch an agent would send, then puts the files back.
func decide(repo, base string, f files, changes *jsjson.Object) (*jsjson.Object, error) {
	if err := writeFiles(repo, f); err != nil {
		return nil, err
	}
	addArgs := append([]string{"add", "--all", "--"}, sortedKeys(f)...)
	if _, err := run.Git(repo, addArgs, nil); err != nil {
		return nil, err
	}
	patch, err := run.Git(repo, []string{"diff", "--cached", "--binary", "--no-renames", base}, nil)
	if err != nil {
		return nil, err
	}
	if _, err := run.Git(repo, []string{"reset", "--quiet", "--hard", base}, nil); err != nil {
		return nil, err
	}
	decision := jsjson.New(
		"ruleKey", "api.error-envelope",
		"claim", "API handlers return errors as { error: { code, message } }, never as a plain string.",
		"reason", "Clients switch on error.code.",
		"paths", []any{"src/api"},
		"baseSha", base,
		"patch", patch,
		"agent", "claude_code",
	)
	if changes != nil {
		for _, key := range changes.Keys(false) {
			decision.Set(key, changes.Get(key))
		}
	}
	return decision, nil
}

const invoiceRel = "showcase/src/api/invoices.js"

func removeCodePath(root string) string {
	return filepath.Join(root, "showcase", "counterexamples", "remove-code.patch")
}

func removeMessagePath(root string) string {
	return filepath.Join(root, "showcase", "counterexamples", "remove-message.patch")
}

func findDemoRootFrom(start string) string {
	dir := start
	for {
		// Anchor at the nearest project even if a required input is missing.
		// Opening that input must fail here, not select an ancestor's output.
		for _, mark := range []string{".proofmemory", "showcase"} {
			if _, err := os.Lstat(filepath.Join(dir, mark)); !os.IsNotExist(err) {
				return dir
			}
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return ""
		}
		dir = parent
	}
}

func repoRoot() (string, error) {
	if cwd, err := os.Getwd(); err == nil {
		if root := findDemoRootFrom(cwd); root != "" {
			return root, nil
		}
	}
	if exe, err := os.Executable(); err == nil {
		if root := findDemoRootFrom(filepath.Dir(exe)); root != "" {
			return root, nil
		}
	}
	return "", errors.New("could not locate ProofMemory repository root (.proofmemory/ledger.jsonl and showcase/)")
}

func admitEnvelopeUpgrade(root, repo string) (original *store.State, replacement *jsjson.Object, healthy string, err error) {
	if err := os.Mkdir(filepath.Join(repo, ".proofmemory"), 0o755); err != nil {
		return nil, nil, "", err
	}
	ledgerData, err := os.ReadFile(store.LedgerPath(root))
	if err != nil {
		return nil, nil, "", err
	}
	// The demo replays how the first error proof was found to be weak, so its copy of the
	// ledger stops before the stronger receipt replaced it.
	if at := bytes.Index(ledgerData, []byte("PM-4f3ded38e823f97f")); at >= 0 {
		ledgerData = ledgerData[:bytes.LastIndexByte(ledgerData[:at], '\n')+1]
	}
	if err := os.WriteFile(store.LedgerPath(repo), ledgerData, 0o644); err != nil {
		return nil, nil, "", err
	}
	found, err := store.Receipts(repo)
	if err != nil {
		return nil, nil, "", err
	}
	original = found["PM-573ada7cc5c867e5"]
	if original == nil {
		return nil, nil, "", errors.New("missing receipt PM-573ada7cc5c867e5 in ledger")
	}
	tests, ok := original.Receipt.Get("tests").([]any)
	if !ok || len(tests) == 0 {
		return nil, nil, "", errors.New("receipt PM-573ada7cc5c867e5 has no proof test")
	}
	proof, ok := tests[0].(*jsjson.Object)
	if !ok || proof == nil {
		return nil, nil, "", errors.New("receipt PM-573ada7cc5c867e5 has invalid proof test")
	}
	sourceBytes, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(invoiceRel)))
	if err != nil {
		return nil, nil, "", err
	}
	source := string(sourceBytes)
	proofPath := proof.String("path")
	proofContent := proof.String("content")
	healthy, err = commit(repo, files{
		invoiceRel: strPtr(source),
		proofPath:  strPtr(proofContent),
	}, "Add the invoice handler")
	if err != nil {
		return nil, nil, "", err
	}

	// The old proof still passes on this mutation. The replacement must fail until the message is restored.
	if _, err := run.Git(repo, []string{"apply", "--index", removeMessagePath(root)}, nil); err != nil {
		return nil, nil, "", err
	}
	broken, err := run.StagedCommit(repo, healthy)
	if err != nil {
		return nil, nil, "", err
	}
	fix := files{
		invoiceRel: strPtr(source),
		proofPath:  strPtr(fullEnvelopeTest),
	}
	overrides := jsjson.New(
		"ruleKey", original.Receipt.Get("ruleKey"),
		"claim", original.Receipt.Get("claim"),
		"reason", original.Receipt.Get("reason"),
		"paths", original.Receipt.Get("paths"),
		"agent", "codex",
	)
	decision, err := decide(repo, broken, fix, overrides)
	if err != nil {
		return nil, nil, "", err
	}
	replacement, err = gate.Submit(repo, decision)
	if err != nil {
		return nil, nil, "", err
	}
	return original, replacement, healthy, nil
}

func runCLI(cwd string, args ...string) (stdout, stderr string, code int, err error) {
	prev, err := os.Getwd()
	if err != nil {
		return "", "", 0, err
	}
	if err := os.Chdir(cwd); err != nil {
		return "", "", 0, err
	}
	defer func() {
		if chdirErr := os.Chdir(prev); chdirErr != nil && err == nil {
			err = chdirErr
		}
	}()
	var outBuf, errBuf bytes.Buffer
	code = cli.Run(args, strings.NewReader(""), &outBuf, &errBuf)
	return outBuf.String(), errBuf.String(), code, nil
}

func asStringSlice(v any) ([]string, error) {
	switch list := v.(type) {
	case []string:
		return list, nil
	case []any:
		out := make([]string, len(list))
		for i, item := range list {
			s, ok := item.(string)
			if !ok {
				return nil, fmt.Errorf("expected string at index %d, got %T", i, item)
			}
			out[i] = s
		}
		return out, nil
	default:
		return nil, fmt.Errorf("expected string list, got %T", v)
	}
}
