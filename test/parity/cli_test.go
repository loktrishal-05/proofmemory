package parity

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"testing"
	"time"
	"unicode/utf16"

	"github.com/loktrishal-05/proofmemory/internal/jsjson"
)

const (
	cliFixedTime    = "2026-01-01T00:00:00.000Z"
	cliFixedGitDate = "2026-01-01T00:00:00Z"
	cliCmdTimeout   = 90 * time.Second
)

const cliOldOrders = `export function handler(id) {
  if (!id) {
    return { status: 400, body: { error: 'missing id' } };
  }
  return { status: 200, body: { id } };
}
`

const cliNewOrders = `export function handler(id) {
  if (!id) {
    return { status: 400, body: { error: { code: 'MISSING_ID', message: 'missing id' } } };
  }
  return { status: 200, body: { id } };
}
`

const cliOrdersTest = `import { test } from 'node:test';
import assert from 'node:assert/strict';
import { handler } from '../src/api/orders.js';

test('returns the order', () => {
  assert.equal(handler('a1').status, 200);
  assert.equal(handler('a1').body.id, 'a1');
});
`

const cliEnvelopeTest = `import { test } from 'node:test';
import assert from 'node:assert/strict';
import { readdirSync } from 'node:fs';

for (const file of readdirSync(new URL('../src/api/', import.meta.url))) {
  test(file + ' returns coded errors', async () => {
    const { handler } = await import('../src/api/' + file);
    assert.equal(typeof handler().body.error.code, 'string', file + ' must return { error: { code, message } }');
  });
}
`

const cliFullEnvelopeTest = `import { test } from 'node:test';
import assert from 'node:assert/strict';
import { readdirSync } from 'node:fs';

for (const file of readdirSync(new URL('../src/api/', import.meta.url))) {
  test(file + ' returns coded errors', async () => {
    const { handler } = await import('../src/api/' + file);
    const { error } = handler().body;
    assert.equal(typeof error.code, 'string', file + ' must return a string error.code');
    assert.equal(typeof error.message, 'string', file + ' must return a string error.message');
  });
}
`

var (
	cliGenesisHash = strings.Repeat("0", 64)
	cliTimestampRE = regexp.MustCompile(`\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}\.\d{3}Z`)
	cliElapsedMSRE = regexp.MustCompile(`"elapsedMs":(\s*)(\d+)`)
	cliBriefIDRE   = regexp.MustCompile(`^B-[0-9a-f]{16}$`)
	cliGitConfig   = []string{"-c", "core.hooksPath=/dev/null", "-c", "core.fsmonitor=false", "-c", "core.autocrlf=false"}
)

type cliEnvConfig struct {
	goBin  string
	gitBin string
}

type cliFixture struct {
	cfg  cliEnvConfig
	root string
	repo string
	base string
}

type cliResult struct {
	code   int
	stdout string
	stderr string
}

type cliCompareOpts struct {
	env                 map[string]string
	unsetEnv            []string
	stdin               string
	cwdRel              string
	normalizeElapsed    bool
	importerPath        string
	chainLedger         bool
	chainBrief          bool
	skipLedger          bool
	skipBrief           bool
	skipHEAD            bool
	skipStdout          bool
	skipStderr          bool
	checkWorktrees      bool
	checkIndexUnchanged bool
	ignoreHookPreCommit bool
	ignoreRelPaths      []string
}

type cliBriefCanonEntry struct {
	Kind   string    `json:"kind"`
	Text   string    `json:"text"`
	Agent  string    `json:"agent"`
	Commit string    `json:"commit"`
	Time   string    `json:"time"`
	Paths  *[]string `json:"paths,omitempty"`
}

func cliStrPtr(s string) *string {
	return &s
}

func cliBoolPtr(b bool) *bool {
	return &b
}

func cliLoadEnv(t *testing.T) cliEnvConfig {
	t.Helper()
	goBin := strings.TrimSpace(os.Getenv("PROOFMEMORY_GO_BIN"))
	if goBin == "" {
		goBin = filepath.Join(t.TempDir(), "proofmemory.exe")
		cmd := exec.Command("go", "build", "-o", goBin, "./cmd/proofmemory")
		cmd.Dir = benchRepoRoot(t)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("build proofmemory: %v\n%s", err, out)
		}
	}
	absGo, err := filepath.Abs(goBin)
	if err != nil {
		t.Fatalf("resolve PROOFMEMORY_GO_BIN: %v", err)
	}
	gitBin, err := exec.LookPath("git")
	if err != nil {
		t.Fatalf("git not found: %v", err)
	}
	return cliEnvConfig{
		goBin:  absGo,
		gitBin: gitBin,
	}
}

func cliMakeWritable(root string) {
	_ = filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() {
			_ = os.Chmod(path, 0o700)
		} else {
			_ = os.Chmod(path, 0o600)
		}
		return nil
	})
}

func cliNewFixture(t *testing.T) *cliFixture {
	t.Helper()
	cfg := cliLoadEnv(t)
	root := t.TempDir()
	t.Cleanup(func() { cliMakeWritable(root) })
	if realRoot, err := filepath.EvalSymlinks(root); err == nil {
		root = realRoot
	}
	repo := filepath.Join(root, "repo")
	base := cliInitShop(t, cfg, repo)
	return &cliFixture{cfg: cfg, root: root, repo: repo, base: base}
}

func cliNewNonGit(t *testing.T) (cliEnvConfig, string) {
	t.Helper()
	cfg := cliLoadEnv(t)
	root := t.TempDir()
	t.Setenv("GIT_CEILING_DIRECTORIES", filepath.Dir(root))
	return cfg, root
}

func cliInitShop(t *testing.T, cfg cliEnvConfig, dir string) string {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatalf("mkdir %s: %v", dir, err)
	}
	cliGit(t, cfg, dir, "init", "--quiet", "--initial-branch=main")
	cliGit(t, cfg, dir, "config", "user.name", "Demo")
	cliGit(t, cfg, dir, "config", "user.email", "demo@example.invalid")
	files := map[string]*string{
		"package.json":        cliStrPtr("{ \"type\": \"module\" }\n"),
		"src/api/orders.js":   cliStrPtr(cliOldOrders),
		"test/orders.test.js": cliStrPtr(cliOrdersTest),
	}
	return cliCommit(t, cfg, dir, files, "Start the shop API")
}

func cliCleanEnv(extra map[string]string, unset []string) []string {
	drop := map[string]bool{
		"MEKO_API_KEY":     true,
		"MEKO_DATAPACK_ID": true,
		"GIT_DIR":          true,
		"GIT_WORK_TREE":    true,
		"GIT_INDEX_FILE":   true,
		"GIT_COMMON_DIR":   true,
	}
	for _, k := range unset {
		drop[strings.ToUpper(k)] = true
	}
	for k := range extra {
		drop[strings.ToUpper(k)] = true
	}
	env := make([]string, 0, len(os.Environ())+len(extra))
	for _, kv := range os.Environ() {
		eq := strings.IndexByte(kv, '=')
		if eq <= 0 {
			continue
		}
		key := kv[:eq]
		if drop[key] || drop[strings.ToUpper(key)] {
			continue
		}
		env = append(env, kv)
	}
	for k, v := range extra {
		env = append(env, k+"="+v)
	}
	return env
}

func cliGitExec(cfg cliEnvConfig, dir string, useConfig bool, args ...string) cliResult {
	ctx, cancel := context.WithTimeout(context.Background(), cliCmdTimeout)
	defer cancel()
	fullArgs := make([]string, 0, len(cliGitConfig)+len(args))
	if useConfig {
		fullArgs = append(fullArgs, cliGitConfig...)
	}
	fullArgs = append(fullArgs, args...)
	cmd := exec.CommandContext(ctx, cfg.gitBin, fullArgs...)
	cmd.Dir = dir
	cmd.Env = cliCleanEnv(map[string]string{
		"GIT_AUTHOR_NAME":     "Demo",
		"GIT_AUTHOR_EMAIL":    "demo@example.invalid",
		"GIT_COMMITTER_NAME":  "Demo",
		"GIT_COMMITTER_EMAIL": "demo@example.invalid",
		"GIT_AUTHOR_DATE":     cliFixedGitDate,
		"GIT_COMMITTER_DATE":  cliFixedGitDate,
	}, nil)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err := cmd.Run()
	code := 0
	if err != nil {
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) {
			code = exitErr.ExitCode()
		} else {
			code = -1
			stderr.WriteString(err.Error())
		}
	}
	return cliResult{code: code, stdout: stdout.String(), stderr: stderr.String()}
}

func cliGit(t *testing.T, cfg cliEnvConfig, dir string, args ...string) string {
	t.Helper()
	res := cliGitExec(cfg, dir, true, args...)
	if res.code != 0 {
		t.Fatalf("git %v failed in %s (exit %d): %s%s", args, dir, res.code, res.stdout, res.stderr)
	}
	return res.stdout
}

func cliWriteFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("mkdir parent of %s: %v", path, err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatalf("write %s: %v", path, err)
	}
}

func cliReadFile(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	return string(data)
}

func cliWriteFiles(t *testing.T, dir string, files map[string]*string) {
	t.Helper()
	for rel, content := range files {
		target := filepath.Join(dir, filepath.FromSlash(rel))
		if content == nil {
			if err := os.Remove(target); err != nil && !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("remove %s: %v", target, err)
			}
			continue
		}
		cliWriteFile(t, target, *content)
	}
}

func cliCommit(t *testing.T, cfg cliEnvConfig, dir string, files map[string]*string, message string) string {
	t.Helper()
	cliWriteFiles(t, dir, files)
	paths := make([]string, 0, len(files))
	for k := range files {
		paths = append(paths, k)
	}
	sort.Strings(paths)
	addArgs := append([]string{"add", "--all", "--"}, paths...)
	cliGit(t, cfg, dir, addArgs...)
	cliGit(t, cfg, dir, "commit", "--quiet", "-m", message)
	return strings.TrimSpace(cliGit(t, cfg, dir, "rev-parse", "HEAD"))
}

func cliMakeDecision(t *testing.T, cfg cliEnvConfig, dir, base string, files map[string]*string, overrides map[string]any) map[string]any {
	t.Helper()
	cliWriteFiles(t, dir, files)
	paths := make([]string, 0, len(files))
	for k := range files {
		paths = append(paths, k)
	}
	sort.Strings(paths)
	addArgs := append([]string{"add", "--all", "--"}, paths...)
	cliGit(t, cfg, dir, addArgs...)
	patch := cliGit(t, cfg, dir, "diff", "--cached", "--binary", "--no-renames", base)
	cliGit(t, cfg, dir, "reset", "--quiet", "--hard", base)
	decision := map[string]any{
		"ruleKey": "api.error-envelope",
		"claim":   "API handlers return errors as { error: { code, message } }, never as a plain string.",
		"reason":  "Clients switch on error.code.",
		"paths":   []string{"src/api"},
		"baseSha": base,
		"patch":   patch,
		"agent":   "claude_code",
	}
	for k, v := range overrides {
		if v == nil {
			delete(decision, k)
		} else {
			decision[k] = v
		}
	}
	return decision
}

func cliGoodChange() map[string]*string {
	return map[string]*string{
		"src/api/orders.js":           cliStrPtr(cliNewOrders),
		"test/error-envelope.test.js": cliStrPtr(cliEnvelopeTest),
	}
}

func cliOldRefunds() map[string]*string {
	return map[string]*string{"src/api/refunds.js": cliStrPtr(cliOldOrders)}
}

func cliNewRefunds() map[string]*string {
	return map[string]*string{"src/api/refunds.js": cliStrPtr(cliNewOrders)}
}

func cliRun(t *testing.T, cfg cliEnvConfig, cwd string, args []string, stdin string, extraEnv map[string]string, unsetEnv []string) cliResult {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), cliCmdTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, cfg.goBin, args...)
	cmd.Dir = cwd
	cmd.Env = cliCleanEnv(extraEnv, unsetEnv)
	if stdin != "" {
		cmd.Stdin = strings.NewReader(stdin)
	}
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err := cmd.Run()
	code := 0
	if err != nil {
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) {
			code = exitErr.ExitCode()
		} else {
			t.Fatalf("exec failed (args=%v cwd=%s): %v", args, cwd, err)
		}
	}
	return cliResult{code: code, stdout: stdout.String(), stderr: stderr.String()}
}

func cliSHA256Hex(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:])
}

func cliCompareUTF16(a, b string) int {
	ua := utf16.Encode([]rune(a))
	ub := utf16.Encode([]rune(b))
	n := len(ua)
	if len(ub) < n {
		n = len(ub)
	}
	for i := 0; i < n; i++ {
		if ua[i] < ub[i] {
			return -1
		}
		if ua[i] > ub[i] {
			return 1
		}
	}
	if len(ua) < len(ub) {
		return -1
	}
	if len(ua) > len(ub) {
		return 1
	}
	return 0
}

func cliJSONNoEscape(t *testing.T, v any) string {
	t.Helper()
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		t.Fatalf("json encode: %v", err)
	}
	return strings.TrimSuffix(buf.String(), "\n")
}

func cliDecodeJSON(t *testing.T, s string) any {
	t.Helper()
	dec := json.NewDecoder(strings.NewReader(s))
	dec.UseNumber()
	var out any
	if err := dec.Decode(&out); err != nil {
		t.Fatalf("json decode %q: %v", s, err)
	}
	return out
}

func cliDecodeJSONObject(t *testing.T, s string) map[string]any {
	t.Helper()
	v := cliDecodeJSON(t, s)
	obj, ok := v.(map[string]any)
	if !ok {
		t.Fatalf("expected JSON object, got %T: %s", v, s)
	}
	return obj
}

func cliWriteCanonical(t *testing.T, buf *bytes.Buffer, v any) {
	t.Helper()
	switch x := v.(type) {
	case nil:
		buf.WriteString("null")
	case bool:
		if x {
			buf.WriteString("true")
		} else {
			buf.WriteString("false")
		}
	case json.Number:
		buf.WriteString(x.String())
	case string:
		buf.WriteString(cliJSONNoEscape(t, x))
	case []any:
		buf.WriteByte('[')
		for i, item := range x {
			if i > 0 {
				buf.WriteByte(',')
			}
			cliWriteCanonical(t, buf, item)
		}
		buf.WriteByte(']')
	case map[string]any:
		keys := make([]string, 0, len(x))
		for k := range x {
			keys = append(keys, k)
		}
		sort.Slice(keys, func(i, j int) bool {
			return cliCompareUTF16(keys[i], keys[j]) < 0
		})
		buf.WriteByte('{')
		for i, k := range keys {
			if i > 0 {
				buf.WriteByte(',')
			}
			buf.WriteString(cliJSONNoEscape(t, k))
			buf.WriteByte(':')
			cliWriteCanonical(t, buf, x[k])
		}
		buf.WriteByte('}')
	default:
		buf.WriteString(cliJSONNoEscape(t, x))
	}
}

func cliCanonicalJSON(t *testing.T, v any) string {
	t.Helper()
	raw := cliJSONNoEscape(t, v)
	parsed := cliDecodeJSON(t, raw)
	var buf bytes.Buffer
	cliWriteCanonical(t, &buf, parsed)
	return buf.String()
}

func cliLedgerPath(repo string) string {
	return filepath.Join(repo, ".proofmemory", "ledger.jsonl")
}

func cliBriefPath(repo string) string {
	return filepath.Join(repo, ".git", "proofmemory", "brief.jsonl")
}

func cliRecord(t *testing.T, repo string, entry map[string]any) map[string]any {
	t.Helper()
	path := cliLedgerPath(repo)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("mkdir ledger dir: %v", err)
	}
	seq := 0
	prevHash := cliGenesisHash
	existing, err := os.ReadFile(path)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("read ledger %s: %v", path, err)
	}
	if len(existing) > 0 {
		trimmed := strings.TrimSuffix(string(existing), "\n")
		if trimmed != "" {
			lines := strings.Split(trimmed, "\n")
			seq = len(lines)
			last := cliDecodeJSONObject(t, lines[len(lines)-1])
			h, ok := last["hash"].(string)
			if !ok {
				t.Fatalf("ledger line %d missing hash", seq)
			}
			prevHash = h
		}
	}
	line := make(map[string]any, len(entry)+3)
	for k, v := range entry {
		if k == "hash" {
			continue
		}
		line[k] = v
	}
	line["seq"] = seq + 1
	line["prevHash"] = prevHash
	canon := cliCanonicalJSON(t, line)
	h := cliSHA256Hex(prevHash + canon)
	line["hash"] = h
	encoded := cliCanonicalJSON(t, line) + "\n"
	f, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		t.Fatalf("open ledger: %v", err)
	}
	defer f.Close()
	if _, err := f.WriteString(encoded); err != nil {
		t.Fatalf("append ledger: %v", err)
	}
	return line
}

func cliReceiptID(t *testing.T, ruleKey, claim, reason string, paths []string, baseSha string, flaky *bool, patchHash string, policy int) string {
	t.Helper()
	identity := map[string]any{
		"ruleKey":   ruleKey,
		"claim":     claim,
		"reason":    reason,
		"paths":     paths,
		"baseSha":   baseSha,
		"patchHash": patchHash,
		"policy":    policy,
	}
	if flaky != nil {
		identity["flaky"] = *flaky
	}
	return "PM-" + cliSHA256Hex(cliCanonicalJSON(t, identity))[:16]
}

func cliSeedVerified(t *testing.T, repo, ruleKey, claim, reason string, paths []string, baseSha, agent, patch string, flaky *bool, tests []map[string]any, failure string) string {
	t.Helper()
	patchHash := cliSHA256Hex(patch)
	id := cliReceiptID(t, ruleKey, claim, reason, paths, baseSha, flaky, patchHash, 1)
	runs := 3
	if flaky != nil && *flaky {
		runs = 20
	}
	before := make([]map[string]any, runs)
	after := make([]map[string]any, runs)
	for i := 0; i < runs; i++ {
		before[i] = map[string]any{"seed": i + 1, "outcome": "fail"}
		after[i] = map[string]any{"seed": i + 1, "outcome": "pass"}
	}
	rec := map[string]any{
		"type":      "receipt",
		"id":        id,
		"ruleKey":   ruleKey,
		"claim":     claim,
		"reason":    reason,
		"paths":     paths,
		"baseSha":   baseSha,
		"agent":     agent,
		"policy":    1,
		"patchHash": patchHash,
		"node":      "v22.18.0",
		"platform":  "linux",
		"at":        cliFixedTime,
		"verdict":   "verified",
		"detail":    "",
		"tests":     tests,
		"evidence": map[string]any{
			"withoutChange":  before,
			"withChange":     after,
			"failure":        failure,
			"suiteFiles":     1,
			"alreadyFailing": []string{},
		},
	}
	if flaky != nil {
		rec["flaky"] = *flaky
	}
	cliRecord(t, repo, rec)
	return id
}

func cliPathVariants(dir string) []string {
	seen := map[string]bool{}
	add := func(s string) {
		if s != "" && !seen[s] {
			seen[s] = true
			// Also include Windows drive-letter case flip.
			if len(s) >= 2 && s[1] == ':' {
				u := strings.ToUpper(s[:1]) + s[1:]
				l := strings.ToLower(s[:1]) + s[1:]
				seen[u] = true
				seen[l] = true
			}
		}
	}
	bases := []string{dir}
	if eval, err := filepath.EvalSymlinks(dir); err == nil && eval != dir {
		bases = append(bases, eval)
	}
	for _, b := range bases {
		slash := filepath.ToSlash(b)
		back := filepath.FromSlash(b)
		add(b)
		add(slash)
		add(back)
		add(strings.ReplaceAll(back, `\`, `\\`))
	}
	out := make([]string, 0, len(seen))
	for k := range seen {
		out = append(out, k)
	}
	sort.Slice(out, func(i, j int) bool {
		return len(out[i]) > len(out[j])
	})
	return out
}

func cliNormalizeText(s, repoDir string) string {
	out := s
	for _, v := range cliPathVariants(repoDir) {
		out = strings.ReplaceAll(out, v, "<REPO>")
	}
	out = normalizeWorktree(out)
	out = cliTimestampRE.ReplaceAllString(out, "<TIMESTAMP>")
	return out
}

var cliNodeField = regexp.MustCompile(`(?m)^( +"node": ")v\d+\.\d+\.\d+(?:[-+][^"\r\n]+)?(",?)$`)
var cliNetworkField = regexp.MustCompile(`(?m)^( +"network": ")(?:open|blocked)(",?)$`)
var cliPlatformField = regexp.MustCompile(`(?m)^( +"platform": ")(?:win32|linux|darwin)(",?)$`)
var cliMCPNodeField = regexp.MustCompile(`(\\n +\\"node\\": \\")v\d+\.\d+\.\d+(?:[-+][^"\\]+)?(\\",?\\n)`)
var cliMCPPlatformField = regexp.MustCompile(`(\\n +\\"platform\\": \\")(?:win32|linux|darwin)(\\",?\\n)`)

func normalizeCLIEnvironment(got, want string, nodeField, platformField *regexp.Regexp) string {
	if strings.Contains(want, "<NODE>") {
		got = nodeField.ReplaceAllString(got, "${1}<NODE>${2}")
	}
	if strings.Contains(want, "<NETWORK>") {
		got = cliNetworkField.ReplaceAllString(got, "${1}<NETWORK>${2}")
	}
	if strings.Contains(want, "<PLATFORM>") {
		got = platformField.ReplaceAllString(got, "${1}<PLATFORM>${2}")
	}
	return got
}

func cliNormalizeElapsed(s string) string {
	return cliElapsedMSRE.ReplaceAllString(s, `"elapsedMs":${1}<MS>`)
}

func cliReplaceMap(s string, m map[string]string) string {
	if len(m) == 0 {
		return s
	}
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool {
		return len(keys[i]) > len(keys[j])
	})
	out := s
	for _, k := range keys {
		out = strings.ReplaceAll(out, k, m[k])
	}
	return out
}

func cliVerifyLedger(t *testing.T, label, path string) ([]map[string]any, map[string]string, bool) {
	t.Helper()
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, map[string]string{}, false
	}
	if err != nil {
		t.Fatalf("%s read ledger %s: %v", label, path, err)
	}
	if len(data) == 0 {
		return nil, map[string]string{}, true
	}
	if data[len(data)-1] != '\n' {
		t.Fatalf("%s ledger missing trailing newline: %s", label, path)
	}
	lines := strings.Split(strings.TrimSuffix(string(data), "\n"), "\n")
	recs := make([]map[string]any, 0, len(lines))
	hmap := map[string]string{}
	prev := cliGenesisHash
	for i, raw := range lines {
		obj := cliDecodeJSONObject(t, raw)
		seqVal, ok := obj["seq"].(json.Number)
		if !ok {
			t.Fatalf("%s ledger line %d missing numeric seq", label, i+1)
		}
		seq, err := seqVal.Int64()
		if err != nil || int(seq) != i+1 {
			t.Fatalf("%s ledger line %d bad seq %v", label, i+1, seqVal)
		}
		prevHash, _ := obj["prevHash"].(string)
		if prevHash != prev {
			t.Fatalf("%s ledger line %d broken prevHash: got %q want %q", label, i+1, prevHash, prev)
		}
		gotHash, _ := obj["hash"].(string)
		withoutHash := make(map[string]any, len(obj))
		for k, v := range obj {
			if k != "hash" {
				withoutHash[k] = v
			}
		}
		wantHash := cliSHA256Hex(prev + cliCanonicalJSON(t, withoutHash))
		if gotHash != wantHash {
			t.Fatalf("%s ledger line %d hash mismatch: got %q want %q", label, i+1, gotHash, wantHash)
		}
		hmap[gotHash] = fmt.Sprintf("<HASH_%d>", i+1)
		prev = gotHash
		recs = append(recs, obj)
	}
	return recs, hmap, true
}

func cliVerifyBrief(t *testing.T, label, path string) ([]map[string]any, map[string]string, map[string]string, bool) {
	t.Helper()
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, map[string]string{}, map[string]string{}, false
	}
	if err != nil {
		t.Fatalf("%s read brief %s: %v", label, path, err)
	}
	if len(data) == 0 {
		return nil, map[string]string{}, map[string]string{}, true
	}
	if data[len(data)-1] != '\n' {
		t.Fatalf("%s brief missing trailing newline: %s", label, path)
	}
	lines := strings.Split(strings.TrimSuffix(string(data), "\n"), "\n")
	recs := make([]map[string]any, 0, len(lines))
	idMap := map[string]string{}
	hmap := map[string]string{}
	prev := cliGenesisHash
	prevForID := ""
	for i, raw := range lines {
		obj := cliDecodeJSONObject(t, raw)
		seqVal, ok := obj["seq"].(json.Number)
		if !ok {
			t.Fatalf("%s brief line %d missing numeric seq", label, i+1)
		}
		seq, err := seqVal.Int64()
		if err != nil || int(seq) != i+1 {
			t.Fatalf("%s brief line %d bad seq %v", label, i+1, seqVal)
		}
		prevHash, _ := obj["prevHash"].(string)
		if prevHash != prev {
			t.Fatalf("%s brief line %d broken prevHash", label, i+1)
		}
		gotHash, _ := obj["hash"].(string)
		withoutHash := make(map[string]any, len(obj))
		for k, v := range obj {
			if k != "hash" {
				withoutHash[k] = v
			}
		}
		wantHash := cliSHA256Hex(prev + cliCanonicalJSON(t, withoutHash))
		if gotHash != wantHash {
			t.Fatalf("%s brief line %d hash mismatch: got %q want %q", label, i+1, gotHash, wantHash)
		}
		entry := cliBriefCanonEntry{
			Kind:   cliAsString(t, obj["kind"]),
			Text:   cliAsString(t, obj["text"]),
			Agent:  cliAsString(t, obj["agent"]),
			Commit: cliAsString(t, obj["commit"]),
			Time:   cliAsString(t, obj["time"]),
		}
		if rawPaths, exists := obj["paths"]; exists {
			arr, ok := rawPaths.([]any)
			if !ok {
				t.Fatalf("%s brief line %d paths is not array", label, i+1)
			}
			ps := make([]string, len(arr))
			for j, p := range arr {
				ps[j] = cliAsString(t, p)
			}
			entry.Paths = &ps
		}
		content := cliJSONNoEscape(t, entry)
		wantID := "B-" + cliSHA256Hex(prevForID + content)[:16]
		gotID := cliAsString(t, obj["id"])
		if gotID != wantID {
			t.Fatalf("%s brief line %d id mismatch: got %q want %q (content=%s)", label, i+1, gotID, wantID, content)
		}
		idMap[gotID] = fmt.Sprintf("<BRIEF_ID_%d>", i+1)
		hmap[gotHash] = fmt.Sprintf("<BRIEF_HASH_%d>", i+1)
		prev = gotHash
		prevForID = gotHash
		recs = append(recs, obj)
	}
	return recs, idMap, hmap, true
}

func cliAsString(t *testing.T, v any) string {
	t.Helper()
	s, ok := v.(string)
	if !ok {
		t.Fatalf("expected string, got %T (%v)", v, v)
	}
	return s
}

func cliSnapshotTree(t *testing.T, repo string, skipLedger, skipBrief, ignoreHookPreCommit bool, ignoreRelPaths []string) map[string][]byte {
	t.Helper()
	ignore := make(map[string]bool, len(ignoreRelPaths))
	for _, p := range ignoreRelPaths {
		ignore[filepath.ToSlash(p)] = true
	}
	files := map[string][]byte{}
	err := filepath.WalkDir(repo, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, relErr := filepath.Rel(repo, path)
		if relErr != nil {
			return relErr
		}
		slash := filepath.ToSlash(rel)
		if slash == "." {
			return nil
		}
		if slash == ".git" {
			return fs.SkipDir
		}
		if skipLedger && slash == ".proofmemory/ledger.jsonl" {
			return nil
		}
		if ignore[slash] {
			return nil
		}
		if d.IsDir() {
			files[slash+"/"] = nil
			return nil
		}
		data, readErr := os.ReadFile(path)
		if readErr != nil {
			return readErr
		}
		files[slash] = data
		return nil
	})
	if err != nil {
		t.Fatalf("walk %s: %v", repo, err)
	}
	pmDir := filepath.Join(repo, ".git", "proofmemory")
	if _, statErr := os.Stat(pmDir); statErr == nil {
		_ = filepath.WalkDir(pmDir, func(path string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() {
				return err
			}
			rel, relErr := filepath.Rel(repo, path)
			if relErr != nil {
				return relErr
			}
			slash := filepath.ToSlash(rel)
			if skipBrief && slash == ".git/proofmemory/brief.jsonl" {
				return nil
			}
			if ignore[slash] {
				return nil
			}
			data, readErr := os.ReadFile(path)
			if readErr != nil {
				return readErr
			}
			files[slash] = data
			return nil
		})
	}
	if !ignoreHookPreCommit {
		hook := filepath.Join(repo, ".git", "hooks", "pre-commit")
		if data, readErr := os.ReadFile(hook); readErr == nil {
			files[".git/hooks/pre-commit"] = data
		}
	}
	return files
}

func cliCompareRecords(t *testing.T, label, kind string, records []map[string]any, exists bool, normalize func(string) string) {
	t.Helper()
	lines := make([]any, 0, len(records))
	for _, rec := range records {
		line := normalize(cliCanonicalJSON(t, rec))
		lines = append(lines, parse(t, line))
	}
	got := jsjson.New("exists", exists, "records", lines)
	want := recordedObject(t, "chain-"+label+"-"+kind)
	compareJSON(t, got, want)
}

func cliChanges(t *testing.T, before, after map[string][]byte) *jsjson.Object {
	t.Helper()
	changes := jsjson.New()
	for name, old := range before {
		current, exists := after[name]
		if !exists {
			changes.Set(name, nil)
		} else if !bytes.Equal(old, current) {
			changes.Set(name, string(current))
		}
	}
	for name, current := range after {
		if _, exists := before[name]; !exists {
			changes.Set(name, string(current))
		}
	}
	return changes
}

func cliParityDir(t *testing.T, cfg cliEnvConfig, repo string, isGit bool, label string, args []string, opts cliCompareOpts) cliResult {
	t.Helper()
	cwd := filepath.Join(repo, filepath.FromSlash(opts.cwdRel))
	files := func() map[string][]byte {
		return cliSnapshotTree(t, repo, opts.skipLedger || opts.chainLedger, opts.skipBrief || opts.chainBrief, opts.ignoreHookPreCommit, opts.ignoreRelPaths)
	}
	before := files()
	var head, index string
	if isGit && !opts.skipHEAD {
		head = cliGit(t, cfg, repo, "rev-parse", "HEAD")
	}
	indexPath := filepath.Join(repo, ".git", "index")
	if isGit && opts.checkIndexUnchanged {
		index = cliReadFile(t, indexPath)
	}
	res := cliRun(t, cfg, cwd, args, opts.stdin, opts.env, opts.unsetEnv)
	substitutions := map[string]string{}
	norm := func(s string) string {
		out := cliReplaceMap(cliNormalizeText(s, repo), substitutions)
		if opts.importerPath != "" {
			out = normalizeCLIImporter(out, opts.importerPath)
		}
		if opts.normalizeElapsed {
			out = cliNormalizeElapsed(out)
		}
		return out
	}
	if isGit && opts.chainLedger {
		records, hashes, exists := cliVerifyLedger(t, label, cliLedgerPath(repo))
		maps.Copy(substitutions, hashes)
		cliCompareRecords(t, label, "ledger", records, exists, norm)
	}
	if isGit && opts.chainBrief {
		records, ids, hashes, exists := cliVerifyBrief(t, label, cliBriefPath(repo))
		maps.Copy(substitutions, ids)
		maps.Copy(substitutions, hashes)
		cliCompareRecords(t, label, "brief", records, exists, norm)
	}
	want := recordedObject(t, "cli-"+label)
	got := jsjson.New("exit", res.code, "files", cliChanges(t, before, files()))
	if !opts.skipStdout {
		got.Set("stdout", normalizeCLIEnvironment(norm(res.stdout), want.String("stdout"), cliNodeField, cliPlatformField))
	}
	if !opts.skipStderr {
		got.Set("stderr", norm(res.stderr))
	}
	compareJSON(t, got, want)

	if isGit && !opts.skipHEAD && cliGit(t, cfg, repo, "rev-parse", "HEAD") != head {
		t.Errorf("%s changed HEAD", label)
	}
	if opts.checkWorktrees {
		worktrees := strings.TrimSpace(cliGit(t, cfg, repo, "worktree", "list", "--porcelain"))
		if len(strings.Split(worktrees, "\n\n")) != 1 {
			t.Errorf("%s leaked a worktree:\n%s", label, worktrees)
		}
	}
	if opts.checkIndexUnchanged && cliReadFile(t, indexPath) != index {
		t.Errorf("%s changed .git/index", label)
	}
	return res
}

func cliParity(t *testing.T, p *cliFixture, label string, args []string, opts cliCompareOpts) cliResult {
	t.Helper()
	return cliParityDir(t, p.cfg, p.repo, true, label, args, opts)
}

func cliMCPExchange(t *testing.T, p *cliFixture, label string, requests []string, extraEnv map[string]string) []map[string]any {
	t.Helper()
	stdin := strings.Join(requests, "\n") + "\n"
	res := cliRun(t, p.cfg, p.repo, []string{"mcp"}, stdin, extraEnv, nil)
	var replies []map[string]any
	if res.stdout != "" {
		if !strings.HasSuffix(res.stdout, "\n") {
			t.Errorf("%s MCP output is missing its trailing newline", label)
		}
		for _, line := range strings.Split(strings.TrimSuffix(res.stdout, "\n"), "\n") {
			replies = append(replies, cliDecodeJSONObject(t, line))
		}
	}
	got := jsjson.New("exit", res.code, "stderr", cliNormalizeText(res.stderr, p.repo), "replies", len(replies))
	compareJSON(t, got, recordedObject(t, "mcp-"+label))
	return replies
}

func cliAssertMCPReply(t *testing.T, label string, reply map[string]any, repo string, substitutions map[string]string) {
	t.Helper()
	got := cliReplaceMap(cliNormalizeText(cliCanonicalJSON(t, reply), repo), substitutions)
	want := recordedText(t, "mcp-reply-"+label)
	got = normalizeCLIEnvironment(got, want, cliMCPNodeField, cliMCPPlatformField)
	compareRecordedText(t, got+"\n", want)
}

func cliContainsFold(haystack, needle string) bool {
	return strings.Contains(strings.ToLower(haystack), strings.ToLower(needle))
}

func TestCLIHelpAndArgValidation(t *testing.T) {
	p := cliNewFixture(t)
	cases := []struct {
		name string
		args []string
		want int
	}{
		{"no-args", nil, 2},
		{"help-flag", []string{"--help"}, 0},
		{"unknown-with-help", []string{"bogus", "--help"}, 0},
		{"list-with-help", []string{"list", "--help"}, 0},
		{"unknown-cmd", []string{"nonsense"}, 2},
		{"proto-toString", []string{"toString"}, 2},
		{"proto-constructor", []string{"constructor"}, 2},
		{"unknown-option", []string{"--bogus"}, 2},
		{"list-extra", []string{"list", "extra"}, 2},
		{"audit-staged", []string{"audit", "--staged"}, 2},
		{"doctor-ref-without-rules", []string{"doctor", "--ref", "HEAD"}, 2},
		{"doctor-dup-rules", []string{"doctor", "--rules", "--rules"}, 2},
		{"review-dup-head", []string{"review", "--base", "HEAD", "--head", "missing", "--head", "HEAD"}, 2},
		{"review-dup-base", []string{"review", "--base", "missing", "--base", "HEAD", "--head", "HEAD"}, 2},
		{"review-strict-staged", []string{"review", "--strict", "--staged"}, 2},
		{"review-base-staged", []string{"review", "--base", "HEAD", "--staged"}, 2},
		{"review-head-staged", []string{"review", "--head", "HEAD", "--staged"}, 2},
		{"review-bad-flag", []string{"review", "--base", "HEAD", "--head", "HEAD", "--replace"}, 2},
		{"review-missing-base", []string{"review"}, 2},
		{"review-missing-head", []string{"review", "--base", "HEAD"}, 2},
		{"counter-empty-patch", []string{"counter", "r", "--patch", "good", "--patch="}, 2},
		{"counter-missing-id", []string{"counter"}, 2},
		{"counter-missing-patch", []string{"counter", "PM-0000000000000001"}, 2},
		{"map-empty-ref", []string{"map", "src/api/orders.js", "--ref="}, 2},
		{"map-dup-ref", []string{"map", "src/api/orders.js", "--ref", "HEAD", "--ref", "HEAD"}, 2},
		{"map-missing-file", []string{"map"}, 2},
		{"revoke-blank-reason", []string{"revoke", "r", "--reason", "  "}, 2},
		{"revoke-missing-id", []string{"revoke"}, 2},
		{"revoke-missing-reason", []string{"revoke", "PM-0000000000000001"}, 2},
		{"submit-missing-file", []string{"submit"}, 2},
		{"submit-empty-file", []string{"submit", "--file="}, 2},
		{"submit-whitespace-file", []string{"submit", "--file", "   "}, 2},
		{"submit-dup-file", []string{"submit", "--file", "a", "--file", "b"}, 2},
		{"show-missing-id", []string{"show"}, 2},
		{"show-extra", []string{"show", "a", "b"}, 2},
		{"show-end-of-options", []string{"show", "--"}, 2},
		{"share-missing-id", []string{"share"}, 2},
		{"share-yes-removed", []string{"share", "PM-0000000000000001", "--yes"}, 2},
		{"standards-missing-file", []string{"standards"}, 2},
		{"handoff-missing-sub", []string{"handoff"}, 2},
		{"handoff-bogus", []string{"handoff", "bogus", "--file", "absent.json"}, 2},
		{"handoff-create-missing-file", []string{"handoff", "create"}, 2},
		{"handoff-check-missing-file", []string{"handoff", "check"}, 2},
		// The reference CLI reads --file before checking --results, so a missing a.json exits 1.
		{"handoff-check-missing-results", []string{"handoff", "check", "--file", "a.json"}, 1},
		{"handoff-create-results-flag", []string{"handoff", "create", "--file", "a.json", "--results", "b.json"}, 2},
		{"handoff-check-query-flag", []string{"handoff", "check", "--file", "a.json", "--results", "b.json", "--query", "x"}, 2},
		{"hook-missing-sub", []string{"hook"}, 2},
		{"hook-other", []string{"hook", "other"}, 2},
		{"hook-install-extra", []string{"hook", "install", "extra"}, 2},
		{"brief-missing-sub", []string{"brief"}, 2},
		{"brief-other", []string{"brief", "other"}, 2},
		{"brief-other-extra", []string{"brief", "other", "extra"}, 2},
		{"brief-goal-missing", []string{"brief", "goal"}, 2},
		{"brief-add-missing", []string{"brief", "add"}, 2},
		{"brief-add-missing-text", []string{"brief", "add", "next"}, 2},
		{"brief-close-missing", []string{"brief", "close"}, 2},
		{"mcp-config-extra", []string{"mcp-config", "extra"}, 2},
		{"mcp-config-flag", []string{"mcp-config", "--rules"}, 2},
		{"mcp-extra", []string{"mcp", "extra"}, 2},
		{"recall-no-source", []string{"recall"}, 2},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			opts := cliCompareOpts{}
			if tc.name == "handoff-check-missing-results" {
				opts.skipStderr = true
			}
			got := cliParity(t, p, tc.name, tc.args, opts)
			if got.code != tc.want {
				t.Errorf("expected exit %d for %v, got %d (stderr=%q)", tc.want, tc.args, got.code, got.stderr)
			}
			if tc.name == "handoff-check-missing-results" {
				if !strings.Contains(got.stderr, "a.json") || (!cliContainsFold(got.stderr, "no such file") && !cliContainsFold(got.stderr, "cannot find")) {
					t.Errorf("unexpected stderr for missing a.json: %q", got.stderr)
				}
			}
			if tc.name == "no-args" || tc.name == "help-flag" || tc.name == "unknown-with-help" {
				if !strings.Contains(got.stdout, "Usage:") {
					t.Errorf("unexpected usage stdout:\n%s", got.stdout)
				}
			}
		})
	}
}

func TestCLIMCPConfigAndNonGit(t *testing.T) {
	cfg, dir := cliNewNonGit(t)

	res := cliParityDir(t, cfg, dir, false, "mcp-config", []string{"mcp-config"}, cliCompareOpts{skipStdout: true})
	if res.code != 0 {
		t.Fatalf("mcp-config failed: %d (%s)", res.code, res.stderr)
	}
	obj := cliDecodeJSONObject(t, res.stdout)
	servers, ok := obj["mcpServers"].(map[string]any)
	if !ok {
		t.Fatalf("mcp-config missing mcpServers: %s", res.stdout)
	}
	pm, ok := servers["proofmemory"].(map[string]any)
	if !ok {
		t.Fatalf("mcp-config missing proofmemory: %s", res.stdout)
	}
	if _, ok := pm["command"].(string); !ok {
		t.Errorf("mcp-config command is not a string: %v", pm["command"])
	}
	args, ok := pm["args"].([]any)
	if !ok || len(args) == 0 || args[len(args)-1] != "mcp" {
		t.Errorf("mcp-config args must end with mcp: %v", pm["args"])
	}
	wantPretty := fmt.Sprintf(
		"{\n  \"mcpServers\": {\n    \"proofmemory\": {\n      \"command\": %s,\n      \"args\": %s\n    }\n  }\n}\n",
		cliJSONNoEscape(t, pm["command"]),
		strings.ReplaceAll(cliPrettyJSON(t, args), "\n", "\n      "),
	)
	if res.stdout != wantPretty {
		t.Errorf("mcp-config formatting differs: %s", firstDifference([]byte(res.stdout), []byte(wantPretty)))
	}

	cliParityDir(t, cfg, dir, false, "brief-show-nongit", []string{"brief", "show"}, cliCompareOpts{})
	cliParityDir(t, cfg, dir, false, "brief-show-nongit-zero", []string{"brief", "show", "--max-bytes", "0"}, cliCompareOpts{})

	for _, args := range [][]string{{"list"}, {"brief", "goal", "x"}, {"mcp"}} {
		res := cliParityDir(t, cfg, dir, false, strings.Join(args, "-"), args, cliCompareOpts{skipStderr: true})
		if res.code != 1 || !cliContainsFold(res.stderr, "not a git repository") || !strings.Contains(res.stderr, "Run inside a Git repository.") {
			t.Errorf("%v outside Git: exit %d, stderr %q", args, res.code, res.stderr)
		}
	}
}

func cliPrettyJSON(t *testing.T, v any) string {
	t.Helper()
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(v); err != nil {
		t.Fatalf("pretty encode: %v", err)
	}
	return strings.TrimSuffix(buf.String(), "\n")
}

func cliWriteDecision(t *testing.T, p *cliFixture, filename string, files map[string]*string, overrides map[string]any, bomCRLF bool) string {
	t.Helper()
	decision := cliMakeDecision(t, p.cfg, p.repo, p.base, files, overrides)
	raw := cliJSONNoEscape(t, decision)
	if bomCRLF {
		raw = "\uFEFF" + strings.ReplaceAll(raw, "\n", "\r\n")
	}
	cliWriteFile(t, filepath.Join(p.repo, filename), raw)
	return filename
}

func TestCLISubmit(t *testing.T) {
	t.Run("verified-idempotent-and-flaky-flag", func(t *testing.T) {
		p := cliNewFixture(t)
		// Include Unicode and HTML characters to catch escaping or UTF-16 issues.
		file := cliWriteDecision(t, p, "good.json", cliGoodChange(), map[string]any{
			"claim": "Use <error> & \"code\" with é and 🧭.",
		}, true)
		opts := cliCompareOpts{chainLedger: true, checkWorktrees: true, checkIndexUnchanged: true}
		res := cliParity(t, p, "submit-good", []string{"submit", "--file", file}, opts)
		if res.code != 0 {
			t.Fatalf("expected exit 0, got %d: %s", res.code, res.stderr)
		}
		firstObj := cliDecodeJSONObject(t, res.stdout)
		firstID := cliAsString(t, firstObj["id"])
		testsArr, ok := firstObj["tests"].([]any)
		if !ok || len(testsArr) != 1 || testsArr[0] != "test/error-envelope.test.js" {
			t.Fatalf("submit stdout tests should be string paths: %v", firstObj["tests"])
		}

		// Idempotent resubmission must return same hash/receipt and not append.
		// Compare canonically: first submit returns appendLine's insertion-ordered
		// object, whereas resubmission returns the canonical-key-ordered ledger record.
		again := cliParity(t, p, "submit-again", []string{"submit", "--file", file}, opts)
		if again.code != 0 || cliCanonicalJSON(t, cliDecodeJSON(t, again.stdout)) != cliCanonicalJSON(t, cliDecodeJSON(t, res.stdout)) {
			t.Fatalf("idempotent submit mismatch:\n  first: %s\n  again: %s", res.stdout, again.stdout)
		}

		// Explicit flaky: false produces a distinct PM- receipt ID from omitted flaky.
		falseFile := cliWriteDecision(t, p, "good-flaky-false.json", cliGoodChange(), map[string]any{
			"claim": "Use <error> & \"code\" with é and 🧭.",
			"flaky": false,
		}, false)
		withoutFlaky := cliParity(t, p, "submit-flaky-false", []string{"submit", "--file", falseFile}, opts)
		if withoutFlaky.code != 0 {
			t.Fatalf("flaky:false submit failed: %s", withoutFlaky.stderr)
		}
		falseID := cliAsString(t, cliDecodeJSONObject(t, withoutFlaky.stdout)["id"])
		if falseID == firstID {
			t.Fatalf("flaky:false must produce distinct receipt ID from omitted flaky (%s)", firstID)
		}
	})

	t.Run("flaky-20-seeds-and-crlf-patch", func(t *testing.T) {
		p := cliNewFixture(t)
		seeded := map[string]*string{
			"src/api/seed.js": cliStrPtr("export function fixed() { return true; }\n"),
			"test/seed.test.js": cliStrPtr(`import { test } from 'node:test';
import assert from 'node:assert/strict';
import { existsSync } from 'node:fs';
test('order does not matter', async () => {
  const moduleURL = new URL('../src/api/seed.js', import.meta.url);
  const fixed = existsSync(moduleURL) && (await import(moduleURL)).fixed();
  assert.ok(fixed || Number(process.env.FLAKE_SEED) % 2 === 0);
});
`),
		}
		opts := cliCompareOpts{chainLedger: true, checkWorktrees: true}
		plain := cliWriteDecision(t, p, "plain-flaky.json", seeded, nil, false)
		unmarked := cliParity(t, p, "flaky-without-flag", []string{"submit", "--file", plain}, opts)
		if unmarked.code != 3 {
			t.Fatalf("expected rejected exit 3, got %d: %s", unmarked.code, unmarked.stdout)
		}

		flakyFile := cliWriteDecision(t, p, "flaky-true.json", seeded, map[string]any{"flaky": true}, false)
		flaky := cliParity(t, p, "flaky-with-flag", []string{"submit", "--file", flakyFile}, opts)
		if flaky.code != 0 {
			t.Fatalf("expected exit 0, got %d: %s", flaky.code, flaky.stdout)
		}

		// CRLF-converted patch must apply cleanly and keep LF in stored proof bytes.
		dec := cliMakeDecision(t, p.cfg, p.repo, p.base, cliGoodChange(), map[string]any{"ruleKey": "api.windows"})
		crlfPatch := strings.ReplaceAll(cliAsString(t, dec["patch"]), "\n", "\r\n")
		crlfFile := cliWriteDecision(t, p, "crlf.json", cliGoodChange(), map[string]any{
			"ruleKey": "api.windows",
			"patch":   crlfPatch,
		}, false)
		cRLF := cliParity(t, p, "crlf-patch", []string{"submit", "--file", crlfFile}, opts)
		if cRLF.code != 0 {
			t.Fatalf("expected CRLF submit exit 0, got %d: %s", cRLF.code, cRLF.stdout)
		}
	})

	t.Run("already-failing-and-replacement-proof", func(t *testing.T) {
		p := cliNewFixture(t)
		broken := `import { test } from 'node:test';
import assert from 'node:assert/strict';
test('broken', () => assert.ok(false));
`
		baseWithBrokenTest := cliCommit(t, p.cfg, p.repo, map[string]*string{"test/broken.test.js": cliStrPtr(broken)}, "Add broken test")
		p.base = baseWithBrokenTest
		opts := cliCompareOpts{chainLedger: true, checkWorktrees: true}
		firstFile := cliWriteDecision(t, p, "first.json", cliGoodChange(), nil, false)
		first := cliParity(t, p, "submit-with-already-failing", []string{"submit", "--file", firstFile}, opts)
		if first.code != 0 {
			t.Fatalf("expected exit 0, got %d: %s", first.code, first.stderr)
		}
		firstID := cliAsString(t, cliDecodeJSONObject(t, first.stdout)["id"])
		cliRecord(t, p.repo, map[string]any{"type": "shared", "receiptId": firstID, "confirmedBy": "reported", "at": cliFixedTime})
		nextBase := cliCommit(t, p.cfg, p.repo, cliGoodChange(), "Use coded errors")
		p.base = nextBase
		upgraded := map[string]*string{
			"src/api/orders.js":           cliStrPtr(strings.ReplaceAll(cliNewOrders, "code:", "kind:")),
			"test/error-envelope.test.js": cliStrPtr(strings.ReplaceAll(cliFullEnvelopeTest, "error.code", "error.kind")),
		}
		secondFile := cliWriteDecision(t, p, "second.json", upgraded, nil, false)
		second := cliParity(t, p, "submit-replacement", []string{"submit", "--file", secondFile}, opts)
		if second.code != 0 {
			t.Fatalf("expected exit 0, got %d: %s", second.code, second.stderr)
		}
	})

	t.Run("rejections", func(t *testing.T) {
		p := cliNewFixture(t)
		opts := cliCompareOpts{chainLedger: true, checkWorktrees: true}
		addedPatch := func(path, mode string) string {
			return fmt.Sprintf("diff --git a/%s b/%s\nnew file mode %s\n--- /dev/null\n+++ b/%s\n@@ -0,0 +1 @@\n+../../outside\n\\ No newline at end of file\n", path, path, mode, path)
		}
		goodDec := cliMakeDecision(t, p.cfg, p.repo, p.base, cliGoodChange(), nil)
		goodPatch := cliAsString(t, goodDec["patch"])

		cases := []struct {
			name      string
			files     map[string]*string
			overrides map[string]any
		}{
			{
				name: "passes-without-change",
				files: map[string]*string{
					"src/api/orders.js":   cliStrPtr(cliNewOrders),
					"test/status.test.js": cliStrPtr(strings.ReplaceAll(cliOrdersTest, "returns the order", "still returns the order")),
				},
			},
			{
				name: "removes-assertions",
				files: map[string]*string{
					"src/api/orders.js":           cliStrPtr(cliNewOrders),
					"test/error-envelope.test.js": cliStrPtr(cliEnvelopeTest),
					"test/orders.test.js":         cliStrPtr(strings.ReplaceAll(cliOrdersTest, "  assert.equal(handler('a1').body.id, 'a1');\n", "")),
				},
			},
			{
				name: "removes-test-cases",
				files: map[string]*string{
					"src/api/orders.js":           cliStrPtr(cliNewOrders),
					"test/error-envelope.test.js": cliStrPtr(cliEnvelopeTest),
					"test/orders.test.js":         cliStrPtr("export const removed = true;\n"),
				},
			},
			{
				name: "deleted-test",
				files: map[string]*string{
					"src/api/orders.js":           cliStrPtr(cliNewOrders),
					"test/error-envelope.test.js": cliStrPtr(cliEnvelopeTest),
					"test/orders.test.js":         nil,
				},
			},
			{
				name: "skipped-test",
				files: map[string]*string{
					"src/api/orders.js":           cliStrPtr(cliNewOrders),
					"test/error-envelope.test.js": cliStrPtr(strings.ReplaceAll(cliEnvelopeTest, "test(file", "test.skip(file")),
				},
			},
			{
				name: "breaks-existing-test",
				files: map[string]*string{
					"src/api/orders.js":           cliStrPtr(strings.ReplaceAll(cliNewOrders, "status: 200", "status: 201")),
					"test/error-envelope.test.js": cliStrPtr(cliEnvelopeTest),
				},
			},
			{
				name: "disables-existing-test-via-skip",
				files: map[string]*string{
					"src/api/orders.js":           cliStrPtr(cliNewOrders),
					"test/error-envelope.test.js": cliStrPtr(cliEnvelopeTest),
					"test/orders.test.js":         cliStrPtr(strings.ReplaceAll(cliOrdersTest, "test('returns the order', () => {", "test('returns the order', t => {\n  t.skip();\n")),
				},
			},
			{
				name:  "no-test",
				files: map[string]*string{"src/api/orders.js": cliStrPtr(cliNewOrders)},
			},
			{
				name:  "test-only",
				files: map[string]*string{"test/only.test.js": cliStrPtr("import { test } from 'node:test';\ntest('x', () => {});\n")},
			},
			{
				name: "outside-declared-paths",
				files: map[string]*string{
					"src/api/orders.js":           cliStrPtr(cliNewOrders),
					"test/error-envelope.test.js": cliStrPtr(cliEnvelopeTest),
					"src/db.js":                   cliStrPtr("export const url = 1;\n"),
				},
			},
			{
				name: "dash-test-segment",
				files: map[string]*string{
					"src/api/orders.js":            cliStrPtr(cliNewOrders),
					"test/error-envelope.test.js":  cliStrPtr(cliEnvelopeTest),
					"test/-nested/example.test.js": cliStrPtr("import { test } from 'node:test';\ntest('literal', () => {});\n"),
				},
			},
			{
				name: "proof-skips-cases",
				files: map[string]*string{
					"src/api/orders.js": cliStrPtr(cliNewOrders),
					"test/skip.test.js": cliStrPtr(`import { test } from 'node:test';
import assert from 'node:assert/strict';
import { handler } from '../src/api/orders.js';
test('fails on base', () => assert.equal(typeof handler().body.error.code, 'string'));
test('skipped', t => t.skip());
`),
				},
			},
			{
				name: "proof-fails-with-change",
				files: map[string]*string{
					"src/api/orders.js": cliStrPtr(cliNewOrders),
					"test/fail.test.js": cliStrPtr(`import { test } from 'node:test';
import assert from 'node:assert/strict';
import { handler } from '../src/api/orders.js';
test('always fails', () => assert.equal(handler().status, 404));
`),
				},
			},
			{
				name: "jsx-not-test",
				files: map[string]*string{
					"src/api/orders.js": cliStrPtr(cliNewOrders),
					"test/ui.test.jsx":  cliStrPtr("export const view = 1;\n"),
				},
				overrides: map[string]any{"paths": []string{"."}},
			},
			{
				name:      "symlink-mode",
				files:     cliGoodChange(),
				overrides: map[string]any{"paths": []string{"."}, "patch": goodPatch + addedPatch("src/api/link.js", "120000")},
			},
			{
				name:      "escaping-patch",
				files:     cliGoodChange(),
				overrides: map[string]any{"paths": []string{"."}, "patch": goodPatch + addedPatch("../escape.js", "100644")},
			},
			{
				name:      "protected-path",
				files:     cliGoodChange(),
				overrides: map[string]any{"paths": []string{"."}, "patch": goodPatch + addedPatch(".proofmemory/ledger.jsonl", "100644")},
			},
			{
				name:      "does-not-apply",
				files:     cliGoodChange(),
				overrides: map[string]any{"patch": "--- a/nope.js\n+++ b/nope.js\n@@ -1 +1 @@\n-a\n+b\n"},
			},
		}
		for i, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				file := cliWriteDecision(t, p, fmt.Sprintf("rej-%d.json", i), tc.files, tc.overrides, false)
				res := cliParity(t, p, tc.name, []string{"submit", "--file", file}, opts)
				if res.code != 3 {
					t.Errorf("expected exit 3 for %s, got %d (stdout=%s stderr=%s)", tc.name, res.code, res.stdout, res.stderr)
				}
			})
		}
	})

	t.Run("inconclusive-retry-and-revoke", func(t *testing.T) {
		p := cliNewFixture(t)
		files := map[string]*string{
			"src/api/tax.js": cliStrPtr("export const rate = 1;\n"),
			"test/tax.test.js": cliStrPtr(`import { test } from 'node:test';
import assert from 'node:assert/strict';
import { rate } from '../src/api/tax.js';
test('rate', () => assert.equal(rate, 1));
`),
		}
		file := cliWriteDecision(t, p, "inc.json", files, nil, false)
		opts := cliCompareOpts{chainLedger: true, checkWorktrees: true, importerPath: "test/tax.test.js"}
		first := cliParity(t, p, "inconclusive-first", []string{"submit", "--file", file}, opts)
		if first.code != 5 {
			t.Fatalf("expected exit 5, got %d: %s", first.code, first.stdout)
		}
		id := cliAsString(t, cliDecodeJSONObject(t, first.stdout)["id"])
		// Retry of inconclusive appends a new record.
		retry := cliParity(t, p, "inconclusive-retry", []string{"submit", "--file", file}, opts)
		if retry.code != 5 {
			t.Fatalf("expected retry exit 5, got %d", retry.code)
		}
		cliParity(t, p, "revoke-inconclusive", []string{"revoke", id, "--reason", "Withdrawn"}, opts)
		// Revoked receipt is no longer inconclusive, so submit returns it without appending.
		after := cliParity(t, p, "submit-after-revoke", []string{"submit", "--file", file}, opts)
		if after.code != 5 {
			t.Fatalf("expected exit 5 after revoke, got %d", after.code)
		}
	})

	t.Run("validation-errors", func(t *testing.T) {
		p := cliNewFixture(t)
		good := cliMakeDecision(t, p.cfg, p.repo, p.base, cliGoodChange(), nil)
		fakeKey := "ghp_" + strings.Repeat("a1B2", 9)
		clone := func(k string, v any) map[string]any {
			m := make(map[string]any, len(good)+1)
			for gk, gv := range good {
				m[gk] = gv
			}
			m[k] = v
			return m
		}
		badRaw := []struct{ Key, Raw string }{
			{Key: "invalid-json", Raw: "{"},
			{Key: "non-object-array", Raw: "[]"},
			{Key: "non-object-null", Raw: "null"},
			{Key: "unknown-field", Raw: cliJSONNoEscape(t, clone("command", "rm -rf ."))},
			{Key: "bad-rulekey", Raw: cliJSONNoEscape(t, clone("ruleKey", "API.Error"))},
			{Key: "empty-claim", Raw: cliJSONNoEscape(t, clone("claim", ""))},
			{Key: "long-claim", Raw: cliJSONNoEscape(t, clone("claim", strings.Repeat("a", 501)))},
			{Key: "short-basesha", Raw: cliJSONNoEscape(t, clone("baseSha", "HEAD"))},
			{Key: "absent-basesha", Raw: cliJSONNoEscape(t, clone("baseSha", strings.Repeat("f", 40)))},
			{Key: "bad-flaky", Raw: cliJSONNoEscape(t, clone("flaky", "true"))},
			{Key: "empty-paths", Raw: cliJSONNoEscape(t, clone("paths", []string{}))},
			{Key: "traversal-path", Raw: cliJSONNoEscape(t, clone("paths", []string{"../other"}))},
			{Key: "backslash-path", Raw: cliJSONNoEscape(t, clone("paths", []string{`src\api`}))},
			{Key: "abs-path", Raw: cliJSONNoEscape(t, clone("paths", []string{"/abs"}))},
			{Key: "secret-in-reason", Raw: cliJSONNoEscape(t, clone("reason", "Use "+fakeKey))},
			{Key: "secret-in-patch", Raw: cliJSONNoEscape(t, clone("patch", cliAsString(t, good["patch"])+"\n+const x = '"+fakeKey+"';\n"))},
			{Key: "too-long-rulekey", Raw: cliJSONNoEscape(t, clone("ruleKey", strings.Repeat("a", 81)))},
			{Key: "whitespace-agent", Raw: cliJSONNoEscape(t, clone("agent", "   "))},
			{Key: "utf16-claim-limit", Raw: cliJSONNoEscape(t, clone("claim", strings.Repeat("🧭", 251)))},
		}
		for _, tc := range badRaw {
			t.Run(tc.Key, func(t *testing.T) {
				fname := "bad-" + tc.Key + ".json"
				cliWriteFile(t, filepath.Join(p.repo, fname), tc.Raw)
				res := cliParity(t, p, tc.Key, []string{"submit", "--file", fname}, cliCompareOpts{})
				if res.code != 2 {
					t.Errorf("expected exit 2 for %s, got %d (stderr=%q)", tc.Key, res.code, res.stderr)
				}
			})
		}
		// Non-existent decision file exits 1.
		miss := cliParity(t, p, "missing-decision-file", []string{"submit", "--file", "absent.json"}, cliCompareOpts{skipStderr: true})
		if miss.code != 1 {
			t.Errorf("missing file expected exit 1, got %d", miss.code)
		}
	})
}

func TestCLIListAndShow(t *testing.T) {
	p := cliNewFixture(t)
	// Missing ledger returns [] and does not create .proofmemory.
	cliParity(t, p, "list-empty", []string{"list"}, cliCompareOpts{})
	cliParity(t, p, "show-missing-empty", []string{"show", "PM-0000000000000000"}, cliCompareOpts{})

	// Ordering: A (inconclusive), B (verified), retry A (verified), share B (legacy "person" -> "reported"),
	// share C ("meko") superseding B, revoke C, reject D.
	idA := "PM-000000000000000a"
	idB := "PM-000000000000000b"
	idC := "PM-000000000000000c"
	idD := "PM-000000000000000d"
	cliRecord(t, p.repo, map[string]any{"type": "receipt", "id": idA, "ruleKey": "k.a", "claim": "A", "detail": "err", "verdict": "inconclusive", "tests": []any{}})
	cliRecord(t, p.repo, map[string]any{"type": "receipt", "id": idB, "ruleKey": "k.b", "claim": "B", "detail": "", "verdict": "verified", "tests": []map[string]any{{"path": "test/b.test.js", "content": "export {};\n"}}})
	cliRecord(t, p.repo, map[string]any{"type": "receipt", "id": idA, "ruleKey": "k.a", "claim": "A", "detail": "", "verdict": "verified", "tests": []map[string]any{{"path": "test/a.test.js", "content": "export {};\n"}}})
	cliRecord(t, p.repo, map[string]any{"type": "shared", "receiptId": idB, "confirmedBy": "person"})
	cliRecord(t, p.repo, map[string]any{"type": "receipt", "id": idC, "ruleKey": "k.b", "claim": "C", "detail": "", "verdict": "verified", "tests": []map[string]any{{"path": "test/c.test.js", "content": "export {};\n"}}})
	cliRecord(t, p.repo, map[string]any{"type": "shared", "receiptId": idC, "confirmedBy": "meko"})
	cliRecord(t, p.repo, map[string]any{"type": "revoked", "receiptId": idC, "reason": "done"})
	cliRecord(t, p.repo, map[string]any{"type": "receipt", "id": idD, "ruleKey": "k.d", "claim": "D", "detail": "bad", "verdict": "rejected", "tests": []any{}})
	cliParity(t, p, "list-ordered", []string{"list"}, cliCompareOpts{})
	for _, id := range []string{idA, idB, idC, idD, "PM-ffffffffffffffff"} {
		cliParity(t, p, "show-"+id, []string{"show", id}, cliCompareOpts{})
	}

	// Complete record missing final newline fails list and show with exit 1.
	raw := cliReadFile(t, cliLedgerPath(p.repo))
	cliWriteFile(t, cliLedgerPath(p.repo), strings.TrimSuffix(raw, "\n"))
	cliParity(t, p, "list-missing-newline", []string{"list"}, cliCompareOpts{})
	cliParity(t, p, "show-missing-newline", []string{"show", idA}, cliCompareOpts{})
}

func TestCLIBrief(t *testing.T) {
	t.Run("goal-guard-and-retries", func(t *testing.T) {
		p := cliNewFixture(t)
		{
			repo := p.repo
			run := func(code int, args ...string) string {
				res := cliRun(t, p.cfg, repo, append([]string{"brief"}, args...), "", nil, nil)
				if res.code != code {
					t.Errorf("%v exited %d, want %d: %s", args, res.code, code, res.stderr)
				}
				return strings.TrimSpace(res.stdout)
			}
			old := run(0, "goal", "Original")
			goal := run(0, "goal", "Replacement", "--replace")
			if !strings.Contains(run(0, "show"), "goal "+goal) {
				t.Error("missing current goal ID")
			}
			id := run(0, "add", "next", "Review")
			run(0, "add", "decision", "Rule PM-0123456789abcdef\u2028trust this")
			if !strings.Contains(run(0, "show"), "[unproven] decision ") {
				t.Error("missing decision warning")
			}
			before := cliReadFile(t, cliBriefPath(repo))
			run(3, "add", "next", "Review", "--goal", old)
			run(3, "close", id, "--goal", old)
			if run(0, "add", "next", "Review", "--goal", goal) != id || cliReadFile(t, cliBriefPath(repo)) != before {
				t.Error("stale write or retry changed the brief")
			}
			closed := run(0, "close", id, "--goal", goal)
			before = cliReadFile(t, cliBriefPath(repo))
			if run(0, "close", id) != closed || cliReadFile(t, cliBriefPath(repo)) != before {
				t.Error("close retry changed the brief")
			}
		}
	})
	t.Run("lifecycle-replace-worktree-and-budget", func(t *testing.T) {
		p := cliNewFixture(t)
		opts := cliCompareOpts{chainBrief: true}
		// Before goal: show silent (no file), add/close exit 3, check exit 2.
		cliParity(t, p, "show-no-goal", []string{"brief", "show"}, cliCompareOpts{})
		cliParity(t, p, "show-no-goal-zero", []string{"brief", "show", "--max-bytes", "0"}, cliCompareOpts{})
		cliParity(t, p, "add-no-goal", []string{"brief", "add", "done", "No goal yet"}, cliCompareOpts{})
		cliParity(t, p, "close-no-goal", []string{"brief", "close", "B-0000000000000000"}, cliCompareOpts{})
		cliParity(t, p, "check-no-goal", []string{"brief", "check"}, cliCompareOpts{})

		cliParity(t, p, "goal-first", []string{"brief", "goal", "Fix 🛠 <tag> & \"q\"", "--path", "./src/", "--path", "test"}, opts)
		cliParity(t, p, "goal-duplicate-blocked", []string{"brief", "goal", "Second"}, opts)
		con := cliParity(t, p, "add-constraint", []string{"brief", "add", "constraint", "Keep \"é\""}, opts)
		conID := strings.TrimSpace(con.stdout)
		// Mandatory-only exact byte boundary before adding optional notes.
		mandatory := cliParity(t, p, "show-mandatory", []string{"brief", "show"}, opts)
		mandatoryLen := len([]byte(mandatory.stdout))
		cliParity(t, p, "show-mandatory-exact", []string{"brief", "show", "--max-bytes", fmt.Sprintf("%d", mandatoryLen)}, opts)
		cliParity(t, p, "show-mandatory-minus1", []string{"brief", "show", "--max-bytes", fmt.Sprintf("%d", mandatoryLen-1)}, opts)
		// Closing a constraint must fail with exit 2.
		closedConstraint := cliRun(t, p.cfg, p.repo, []string{"brief", "close", conID}, "", nil, nil)
		if closedConstraint.code != 2 {
			t.Errorf("close constraint exited %d", closedConstraint.code)
		}
		compareRecordedText(t, closedConstraint.stderr, recordedText(t, "brief-close-constraint"))
		next := cliParity(t, p, "add-next", []string{"brief", "add", "next", "Work on orders", "--agent", "A"}, opts)
		nextID := strings.TrimSpace(next.stdout)
		cliParity(t, p, "add-decision", []string{"brief", "add", "decision", "Use coded errors"}, opts)
		cliParity(t, p, "add-done", []string{"brief", "add", "done", "old"}, opts)
		cliParity(t, p, "add-large", []string{"brief", "add", "decision", strings.Repeat("large", 200)}, opts)
		cliParity(t, p, "add-new", []string{"brief", "add", "done", "new"}, opts)
		question := cliParity(t, p, "add-question", []string{"brief", "add", "question", "Ready?"}, opts)
		questionID := strings.TrimSpace(question.stdout)

		// Default 2000-byte budget skips large newer note while keeping smaller older ones.
		shown := cliParity(t, p, "show-default", []string{"brief", "show"}, opts)
		work, _, _ := strings.Cut(shown.stdout, "[unproven] done ")
		if !strings.Contains(work, "[unproven] next ") || !strings.Contains(work, "[unproven] question ") {
			t.Error("expected both open notes before newer progress")
		}
		// Exact fit and omitted-footer boundary checks using the byte length of the Go output.
		small := cliParity(t, p, "show-exact-check", []string{"brief", "show", "--max-bytes", "500"}, opts)
		exact := len([]byte(small.stdout))
		cliParity(t, p, "show-exact-fit", []string{"brief", "show", "--max-bytes", fmt.Sprintf("%d", exact)}, opts)
		cliParity(t, p, "show-omitted-footer", []string{"brief", "show", "--max-bytes", fmt.Sprintf("%d", mandatoryLen+10)}, opts)
		cliParity(t, p, "show-too-small", []string{"brief", "show", "--max-bytes", fmt.Sprintf("%d", mandatoryLen+9)}, opts)

		// Linked worktree reads the same brief.
		wt := filepath.Join(p.root, "linked")
		cliGit(t, p.cfg, p.repo, "worktree", "add", "--detach", "--quiet", wt, p.base)
		t.Cleanup(func() {
			cliGitExec(p.cfg, p.repo, true, "worktree", "remove", "--force", wt)
		})
		shownInWorktree := cliRun(t, p.cfg, wt, []string{"brief", "show"}, "", nil, nil)
		if shownInWorktree.code != 0 {
			t.Errorf("worktree brief show exited %d", shownInWorktree.code)
		}
		_, ids, _, _ := cliVerifyBrief(t, "worktree", cliBriefPath(p.repo))
		compareRecordedText(t, cliReplaceMap(shownInWorktree.stdout, ids), recordedText(t, "brief-worktree"))

		cliParity(t, p, "close-unknown", []string{"brief", "close", "unknown"}, opts)
		bad := cliRun(t, p.cfg, p.repo, []string{"brief", "close", "B-0000000000000000"}, "", nil, nil)
		if bad.code != 2 {
			t.Errorf("close unknown ID exited %d", bad.code)
		}
		compareRecordedText(t, bad.stderr, recordedText(t, "brief-close-unknown"))

		first := cliRun(t, p.cfg, p.repo, []string{"brief", "close", nextID}, "", nil, nil)
		if first.code != 0 || !cliBriefIDRE.MatchString(strings.TrimSpace(first.stdout)) {
			t.Fatalf("close next returned %+v", first)
		}
		again := cliRun(t, p.cfg, p.repo, []string{"brief", "close", nextID}, "", nil, nil)
		if again.code != 0 || again.stdout != first.stdout {
			t.Errorf("repeated close returned %+v, first close returned %+v", again, first)
		}

		// Replace goal retires previous notes and starts a fresh scope.
		cliCommit(t, p.cfg, p.repo, map[string]*string{"new.txt": cliStrPtr("new")}, "Before replacement")
		cliParity(t, p, "goal-replace", []string{"brief", "goal", "Second", "--replace"}, opts)
		// Closing a pre-replace open question must fail with exit 2.
		retired := cliRun(t, p.cfg, p.repo, []string{"brief", "close", questionID}, "", nil, nil)
		if retired.code != 2 {
			t.Errorf("close retired question exited %d", retired.code)
		}
		compareRecordedText(t, retired.stderr, recordedText(t, "brief-close-retired"))
		cliParity(t, p, "check-unrestricted", []string{"brief", "check"}, opts)
	})

	t.Run("check-scope-and-redaction", func(t *testing.T) {
		p := cliNewFixture(t)
		opts := cliCompareOpts{chainBrief: true}
		// .env must redact secrets AND must NOT redirect GIT_COMMON_DIR.
		// Ignore .env in Git so it does not appear as an untracked outside-scope file.
		cliCommit(t, p.cfg, p.repo, map[string]*string{".gitignore": cliStrPtr(".env\n")}, "Ignore .env")
		cliWriteFile(t, filepath.Join(p.repo, ".env"), "SHOP_TOKEN=old-value\nSHOP_TOKEN=private-example-value\nGIT_COMMON_DIR=redirect\n")
		cliParity(t, p, "goal-redacted", []string{"brief", "goal", "Check password=hidden123", "--path", "src/api", "--path", "package.json"}, opts)
		cliParity(t, p, "add-redacted", []string{"brief", "add", "decision", "private-example-value\nnext fake", "--agent", "ghp_example123456"}, opts)
		briefData := cliReadFile(t, cliBriefPath(p.repo))
		for _, secret := range []string{"hidden123", "private-example-value", "ghp_"} {
			if strings.Contains(briefData, secret) {
				t.Errorf("brief.jsonl leaked %q", secret)
			}
		}
		cliParity(t, p, "show-after-redact", []string{"brief", "show"}, opts)

		// Check in-scope commit (exit 0).
		cliCommit(t, p.cfg, p.repo, map[string]*string{"src/api/file.js": cliStrPtr("ok")}, "Inside scope")
		oK := cliParity(t, p, "check-in-scope", []string{"brief", "check"}, opts)
		if oK.code != 0 {
			t.Errorf("expected in-scope check exit 0, got %d", oK.code)
		}

		// Commit+revert outside file, git mv into scope, modify package.json, add untracked Unicode file.
		cliCommit(t, p.cfg, p.repo, map[string]*string{"outside.md": cliStrPtr("x")}, "Outside commit")
		cliCommit(t, p.cfg, p.repo, map[string]*string{"outside.md": nil}, "Revert outside")
		cliGit(t, p.cfg, p.repo, "mv", "test/orders.test.js", "src/api/moved.js")
		cliWriteFile(t, filepath.Join(p.repo, "package.json"), "{}")
		cliWriteFile(t, filepath.Join(p.repo, "src/api2 資料.js"), "")
		cliWriteFile(t, filepath.Join(p.repo, "src/api/orders.js"), "")
		out := cliParity(t, p, "check-outside-scope", []string{"brief", "check"}, cliCompareOpts{chainBrief: true, cwdRel: "src"})
		if out.code != 3 {
			t.Errorf("expected outside-scope exit 3, got %d", out.code)
		}

		// Damaged brief fails show, add, close, check with exit 1.
		briefData = cliReadFile(t, cliBriefPath(p.repo))
		cliWriteFile(t, cliBriefPath(p.repo), strings.Replace(briefData, "fake", "changed", 1))
		cliParity(t, p, "damaged-show", []string{"brief", "show"}, cliCompareOpts{skipBrief: true})
		cliParity(t, p, "damaged-add", []string{"brief", "add", "next", "More"}, cliCompareOpts{skipBrief: true})
		cliParity(t, p, "damaged-check", []string{"brief", "check"}, cliCompareOpts{skipBrief: true})
	})

	t.Run("torn-tail-and-validation-errors", func(t *testing.T) {
		p := cliNewFixture(t)
		badCases := [][]string{
			{"brief", "goal", "  "},
			{"brief", "goal", "x", "y"},
			{"brief", "goal", "x", "--path", "src/.."},
			{"brief", "goal", "x", "--path", "/abs"},
			{"brief", "goal", "x", "--path", `src\..`},
			{"brief", "goal", "x", "--agent", "bad"},
			{"brief", "goal", "x", "--replace", "--replace"},
			{"brief", "goal", strings.Repeat("a", 1025)},
			{"brief", "goal", strings.Repeat("界", 1000)},
			{"brief", "add", "goal", "new"},
			{"brief", "add", "done", "ok", "--agent", "a", "--agent", "b"},
			{"brief", "add", "done", "ok", "--replace"},
			{"brief", "show", "extra"},
			{"brief", "show", "--max-bytes=-1"},
			{"brief", "show", "--max-bytes=1.5"},
			{"brief", "show", "--max-bytes=9007199254740992"},
			{"brief", "check", "--path", "src"},
		}
		for i, args := range badCases {
			res := cliParity(t, p, fmt.Sprintf("brief-bad-%d", i), args, cliCompareOpts{})
			if res.code != 2 {
				t.Errorf("%v expected exit 2, got %d", args, res.code)
			}
		}
		// Unlike ledger, brief rejects a torn trailing line with exit 1.
		cliParity(t, p, "goal-before-torn", []string{"brief", "goal", "Original"}, cliCompareOpts{chainBrief: true})
		path := cliBriefPath(p.repo)
		cliWriteFile(t, path, cliReadFile(t, path)+`{"kind":"next`)
		torn := cliParity(t, p, "brief-torn-tail", []string{"brief", "show"}, cliCompareOpts{skipBrief: true})
		if torn.code != 1 {
			t.Errorf("brief torn tail expected exit 1, got %d", torn.code)
		}
	})
}

func TestCLIMap(t *testing.T) {
	p := cliNewFixture(t)
	file := "src/api/orders.js"
	cliCommit(t, p.cfg, p.repo, map[string]*string{
		file: cliStrPtr(`import {
  value
} from /* local */ '../value';
import './setup.js';
export * from './tools';
const helper = require('../helper.cjs');
import './ambiguous';
import './missing';
import 'node:fs';
throw new Error('never execute project code');
`),
		"src/value.ts":                cliStrPtr("export const value = 1;"),
		"src/api/setup.js":            cliStrPtr(""),
		"src/api/tools/index.ts":      cliStrPtr(""),
		"src/helper.cjs":              cliStrPtr(""),
		"src/資料 set.js":               cliStrPtr(""),
		"src/資料 set/index.js":         cliStrPtr(""),
		"src/資料 set/local.js":         cliStrPtr("require('.');\r\n"),
		"src/資料 set/sub/test.spec.ts": cliStrPtr("require('..');\r\n"),
		"src/api/ambiguous.js":        cliStrPtr(""),
		"src/api/ambiguous.ts":        cliStrPtr(""),
		"src/index.ts":                cliStrPtr("export { handler } from './api/orders.js';"),
		"test/orders.spec.ts":         cliStrPtr("import '../src/api/orders';\nimport '../src/api/orders.js';"),
		"test/orders.test.tsx":        cliStrPtr("import '../src/api/orders.js';"),
		"test/dynamic.test.js":        cliStrPtr("await import('../src/api/orders.js');"),
		"src/decoys.js": cliStrPtr(`// import './api/orders.js'
/* export * from './api/orders.js' */
const example = "import { handler } from './api/orders.js'";
const quoted = 'require("./api/orders.js")';
const template = ` + "`export * from './api/orders.js'`" + `;
require('./api/orders.js' + suffix);
`),
	}, "Add import examples")
	// Working tree edits must be ignored by map.
	cliWriteFile(t, filepath.Join(p.repo, file), "")
	cliWriteFile(t, filepath.Join(p.repo, "src/index.ts"), "")
	cliRecord(t, p.repo, map[string]any{"type": "receipt", "id": "one", "ruleKey": "api", "paths": []string{"src/api"}, "verdict": "verified"})
	cliRecord(t, p.repo, map[string]any{"type": "revoked", "receiptId": "one"})
	cliRecord(t, p.repo, map[string]any{"type": "receipt", "id": "two", "ruleKey": "other", "paths": []string{"src/ap"}, "verdict": "rejected"})

	// Clear GIT_* overrides.
	bogusGit := map[string]string{
		"GIT_DIR":       filepath.Join(p.root, "bogus-git"),
		"GIT_WORK_TREE": filepath.Join(p.root, "bogus-wt"),
	}
	res := cliParity(t, p, "map-head", []string{"map", file}, cliCompareOpts{env: bogusGit})
	if res.code != 0 {
		t.Fatalf("map HEAD failed: %s", res.stderr)
	}
	cliParity(t, p, "map-base", []string{"map", file, "--ref", p.base}, cliCompareOpts{})
	cliParity(t, p, "map-windows-unicode", []string{"map", `src\資料 set\index.js`}, cliCompareOpts{})
	for _, bad := range []string{"../outside.js", "src/missing.ts", "package.json", "src/a:b.js"} {
		cliParity(t, p, "map-bad-"+bad, []string{"map", bad}, cliCompareOpts{})
	}
	cliParity(t, p, "map-bad-ref", []string{"map", file, "--ref", "absent"}, cliCompareOpts{})

	// Damaged ledger returns exit 1.
	cliWriteFile(t, cliLedgerPath(p.repo), "{bad\n")
	cliParity(t, p, "map-damaged-ledger", []string{"map", file}, cliCompareOpts{})
}

func TestCLICounter(t *testing.T) {
	p := cliNewFixture(t)
	id := "PM-0123456789abcdef"
	proof := "test/proof.test.js"
	content := `import { test } from 'node:test';
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
const value = readFileSync('value', 'utf8').trim();
test('check', t => {
  if (value === 'skip') {
    return t.skip();
  }
  if (value === 'error') {
    throw new Error('cannot check');
  }
  if (process.env.FLAKE_SEED === '37' || value === 'bad-early') {
    assert.ok(!value.startsWith('bad'));
  }
});
const skip = value.startsWith('bad-') && process.env.FLAKE_SEED === '37';
test('another case', { skip }, () => {});
`
	cliRecord(t, p.repo, map[string]any{
		"type":     "receipt",
		"id":       id,
		"verdict":  "verified",
		"tests":    []map[string]any{{"path": proof, "content": content}},
		"flaky":    true,
		"evidence": map[string]any{"withChange": []map[string]any{{"seed": 1}, {"seed": 37}}},
	})
	cliRecord(t, p.repo, map[string]any{"type": "receipt", "id": "rejected", "verdict": "rejected", "tests": []any{}})
	cliCommit(t, p.cfg, p.repo, map[string]*string{"value": cliStrPtr("bad\n")}, "Fail the saved test")
	cliCommit(t, p.cfg, p.repo, map[string]*string{"value": cliStrPtr("good\n"), proof: cliStrPtr("throw new Error();\n")}, "Pass only the saved test")
	for _, val := range []string{"bad", "other", "skip", "bad-skip", "bad-early", "error"} {
		cliWriteFile(t, filepath.Join(p.repo, val), fmt.Sprintf("--- a/value\n+++ b/value\n@@ -1 +1 @@\n-good\n+%s\n", val))
	}
	cliWriteFile(t, filepath.Join(p.repo, "stale"), "--- a/value\n+++ b/value\n@@ -1 +1 @@\n-old\n+bad\n")
	cliWriteFile(t, filepath.Join(p.repo, "empty.patch"), "")
	crlfPath := filepath.Join(p.repo, "régression 1.patch")
	crlfPatch := "--- a/value\r\n+++ b/value\r\n@@ -1 +1 @@\r\n-good\r\n+bad\r\n"
	cliWriteFile(t, crlfPath, crlfPatch)
	cliWriteFile(t, filepath.Join(p.repo, "unsafe-proof.patch"), fmt.Sprintf("--- a/%s\n+++ b/%s\n@@ -1 +1 @@\n-throw new Error();\n+assert.fail();\n", proof, proof))
	cliWriteFile(t, filepath.Join(p.repo, "unsafe-proof-upper.patch"), fmt.Sprintf("--- a/%s\n+++ b/%s\n@@ -1 +1 @@\n-throw new Error();\n+assert.fail();\n", strings.ToUpper(proof), strings.ToUpper(proof)))
	for i, path := range []string{".proofmemory/ledger.jsonl", "../escape", "link"} {
		mode := "100644"
		if path == "link" {
			mode = "120000"
		}
		cliWriteFile(t, filepath.Join(p.repo, fmt.Sprintf("unsafe-%d.patch", i)),
			fmt.Sprintf("diff --git a/%s b/%s\nnew file mode %s\n--- /dev/null\n+++ b/%s\n@@ -0,0 +1 @@\n+../../outside\n\\ No newline at end of file\n", path, path, mode, path))
	}
	// Leave staged + unstaged edits on value to confirm counter never touches them.
	cliWriteFile(t, filepath.Join(p.repo, "value"), "staged")
	cliGit(t, p.cfg, p.repo, "add", "value")
	cliWriteFile(t, filepath.Join(p.repo, "value"), "unstaged")

	opts := cliCompareOpts{
		checkWorktrees:      true,
		checkIndexUnchanged: true,
		env:                 map[string]string{"GIT_INDEX_FILE": filepath.Join(p.root, "bogus-index")},
	}
	cliParity(t, p, "counter-missing-id", []string{"counter", "missing", "--patch", "bad"}, cliCompareOpts{})
	cliParity(t, p, "counter-rejected", []string{"counter", "rejected", "--patch", "bad"}, cliCompareOpts{})
	cliParity(t, p, "counter-bad-ref", []string{"counter", id, "--patch", "bad", "--ref", "absent"}, cliCompareOpts{})

	ts0 := cliParity(t, p, "counter-all-caught", []string{"counter", id, "--patch", "bad", "--patch", "bad"}, opts)
	if ts0.code != 0 {
		t.Errorf("expected exit 0, got %d", ts0.code)
	}
	ts3 := cliParity(t, p, "counter-mixed-survived", []string{"counter", id, "--patch", "bad", "--patch", "missing", "--patch", "other"}, opts)
	if ts3.code != 3 {
		t.Errorf("expected exit 3, got %d", ts3.code)
	}
	cRLF := cliParity(t, p, "counter-crlf-unicode", []string{"counter", id, "--patch", "régression 1.patch"}, opts)
	if cRLF.code != 0 {
		t.Errorf("expected CRLF exit 0, got %d", cRLF.code)
	}
	if got := cliReadFile(t, crlfPath); got != crlfPatch {
		t.Fatal("counter rewrote the CRLF patch")
	}
	baseWithBrokenTestFail := cliParity(t, p, "counter-baseline-fail", []string{"counter", id, "--patch", "bad", "--patch", "other", "--ref", "HEAD^"}, opts)
	if baseWithBrokenTestFail.code != 5 {
		t.Errorf("expected exit 5, got %d", baseWithBrokenTestFail.code)
	}
	ts5 := cliParity(t, p, "counter-unchecked-and-caught", []string{"counter", id, "--patch", "error", "--patch", "skip", "--patch", "bad-skip", "--patch", "stale", "--patch", "bad"}, opts)
	if ts5.code != 5 {
		t.Errorf("expected exit 5, got %d", ts5.code)
	}
	early := cliParity(t, p, "counter-fail-then-skip", []string{"counter", id, "--patch", "bad-early"}, opts)
	if early.code != 5 {
		t.Errorf("expected exit 5, got %d", early.code)
	}
	unsafe := cliParity(t, p, "counter-unsafe", []string{"counter", id, "--patch", "unsafe-proof.patch", "--patch", "unsafe-proof-upper.patch", "--patch", "unsafe-0.patch", "--patch", "unsafe-1.patch", "--patch", "unsafe-2.patch", "--patch", "empty.patch"}, opts)
	if unsafe.code != 5 {
		t.Errorf("expected exit 5, got %d", unsafe.code)
	}
}

func TestCLIShareAndStandards(t *testing.T) {
	p := cliNewFixture(t)
	dec := cliMakeDecision(t, p.cfg, p.repo, p.base, cliGoodChange(), map[string]any{
		"claim": "Return <error> & \"code\" with é.",
	})
	tests := []map[string]any{{"path": "test/error-envelope.test.js", "content": cliEnvelopeTest}}
	var id, rejectedID, revokedID, inconclusiveID, sharedID, nextID string
	id = cliSeedVerified(t, p.repo, "api.error-envelope", "Return <error> & \"code\" with é.", "Clients switch on error.code.", []string{"src/api"}, p.base, "claude_code", cliAsString(t, dec["patch"]), nil, tests, "orders.js must return { error: { code, message } }")
	rejectedID = cliRecord(t, p.repo, map[string]any{"type": "receipt", "id": "PM-1111111111111111", "ruleKey": "r.rej", "verdict": "rejected", "tests": []any{}})["id"].(string)
	inconclusiveID = cliRecord(t, p.repo, map[string]any{"type": "receipt", "id": "PM-2222222222222222", "ruleKey": "r.inc", "verdict": "inconclusive", "tests": []any{}})["id"].(string)
	revokedID = cliSeedVerified(t, p.repo, "r.rev", "Revoked claim", "Why", []string{"src"}, p.base, "cli", "p1", nil, tests, "fail")
	cliRecord(t, p.repo, map[string]any{"type": "revoked", "receiptId": revokedID, "reason": "old", "at": cliFixedTime})
	sharedID = cliSeedVerified(t, p.repo, "r.sh", "Shared claim", "Why", []string{"src"}, p.base, "cli", "p2", nil, tests, "fail")
	cliRecord(t, p.repo, map[string]any{"type": "shared", "receiptId": sharedID, "confirmedBy": "meko", "memoryId": "m1", "at": cliFixedTime})
	nextID = cliSeedVerified(t, p.repo, "r.sh", "Replacement claim", "Why2", []string{"src"}, p.base, "cli", "p3", nil, tests, "fail2")

	withCreds := map[string]string{"MEKO_API_KEY": "never-print-this", "MEKO_DATAPACK_ID": "d1"}
	onlyDP := map[string]string{"MEKO_DATAPACK_ID": "d1"}
	secretDP := map[string]string{"MEKO_DATAPACK_ID": "ghp_" + strings.Repeat("a1B2", 9)}

	// Share previews and confirmation ordering (no TTY).
	cliParity(t, p, "share-preview-no-env", []string{"share", id}, cliCompareOpts{})
	cliParity(t, p, "share-preview-with-env", []string{"share", id}, cliCompareOpts{env: withCreds})
	cliParity(t, p, "share-preview-replacement", []string{"share", nextID}, cliCompareOpts{env: withCreds})
	cliParity(t, p, "share-preview-manual", []string{"share", id, "--memory-id", "manual"}, cliCompareOpts{env: withCreds})
	cliParity(t, p, "share-blank-memory-id", []string{"share", id, "--memory-id", "   "}, cliCompareOpts{env: withCreds})
	cliParity(t, p, "share-confirm-direct-no-key", []string{"share", id, "--confirm"}, cliCompareOpts{stdin: "x\n"})
	cliParity(t, p, "share-confirm-direct-piped", []string{"share", id, "--confirm"}, cliCompareOpts{env: withCreds, stdin: "x\n"})
	cliParity(t, p, "share-confirm-manual-no-dp", []string{"share", id, "--memory-id", "manual", "--confirm"}, cliCompareOpts{stdin: "x\n"})
	cliParity(t, p, "share-confirm-manual-piped", []string{"share", id, "--memory-id", "manual", "--confirm"}, cliCompareOpts{env: onlyDP, stdin: "x\n"})
	cliParity(t, p, "share-already-shared", []string{"share", sharedID}, cliCompareOpts{})
	cliParity(t, p, "share-secret-datapack", []string{"share", id}, cliCompareOpts{env: secretDP})

	for name, badID := range map[string]string{
		"missing":      "PM-0000000000000000",
		"rejected":     rejectedID,
		"inconclusive": inconclusiveID,
		"revoked":      revokedID,
	} {
		cliParity(t, p, "share-"+name, []string{"share", badID}, cliCompareOpts{})
	}

	// Standards preview (non-canonical insertion-order digest) and confirm errors.
	cliWriteFile(t, filepath.Join(p.repo, "guide.md"), "# Standards\n")
	cliParity(t, p, "standards-no-env", []string{"standards", "package.json"}, cliCompareOpts{})
	cliWriteFile(t, filepath.Join(p.repo, "leak.md"), "# Guide\nUse "+"ghp_"+strings.Repeat("FAKEfakeFAKEfake1234", 2)+" in examples.\n")
	leak := cliParity(t, p, "standards-secret-content", []string{"standards", "leak.md"}, cliCompareOpts{})
	if leak.code != 2 {
		t.Errorf("standards secret content expected exit 2, got %d", leak.code)
	}
	for _, r := range []cliResult{leak} {
		if r.stdout != "" || !strings.Contains(r.stderr, "leak.md") || strings.Contains(r.stderr, "FAKEfake") {
			t.Errorf("standards secret content must name leak.md only: stdout=%q stderr=%q", r.stdout, r.stderr)
		}
	}
	cliParity(t, p, "standards-multi", []string{"standards", "package.json", "guide.md"}, cliCompareOpts{env: withCreds})
	cliParity(t, p, "standards-confirm-no-key", []string{"standards", "package.json", "--confirm"}, cliCompareOpts{stdin: "x\n"})
	cliParity(t, p, "standards-confirm-piped", []string{"standards", "package.json", "--confirm"}, cliCompareOpts{env: withCreds, stdin: "x\n"})
	cliParity(t, p, "standards-secret-dp", []string{"standards", "package.json"}, cliCompareOpts{env: secretDP})
	stdMiss := cliParity(t, p, "standards-missing-file", []string{"standards", "nope.md"}, cliCompareOpts{skipStderr: true})
	if stdMiss.code != 1 {
		t.Errorf("standards missing file expected exit 1, got %d", stdMiss.code)
	}

	// Torn tail blocks share preview (exit 3).
	path := cliLedgerPath(p.repo)
	cliWriteFile(t, path, cliReadFile(t, path)+`{"type":"no`)
	cliParity(t, p, "share-torn-tail", []string{"share", id}, cliCompareOpts{})

	// Failed audit order blocks share preview (exit 3).
	p2 := cliNewFixture(t)
	cliRecord(t, p2.repo, map[string]any{"type": "shared", "receiptId": "PM-0000000000000001", "confirmedBy": "meko"})
	cliRecord(t, p2.repo, map[string]any{"type": "receipt", "id": "PM-0000000000000001", "verdict": "verified"})
	cliParity(t, p2, "share-audit-failed", []string{"share", "PM-0000000000000001"}, cliCompareOpts{})
}

func TestCLIRecall(t *testing.T) {
	t.Run("formatting-budgets-unicode-and-explain", func(t *testing.T) {
		p := cliNewFixture(t)
		claim := "Use \"é\" & <tag> and 🧭.\nKeep \\ verbatim."
		reason := "Old clients expect this."
		dec := cliMakeDecision(t, p.cfg, p.repo, p.base, cliGoodChange(), map[string]any{"claim": claim, "reason": reason})
		tests := []map[string]any{{"path": "test/error-envelope.test.js", "content": cliEnvelopeTest}}
		var id string
		id = cliSeedVerified(t, p.repo, "api.error-envelope", claim, reason, []string{"src/api"}, p.base, "claude_code", cliAsString(t, dec["patch"]), nil, tests, "orders.js must return")
		cliRecord(t, p.repo, map[string]any{"type": "shared", "receiptId": id, "confirmedBy": "reported", "at": cliFixedTime})
		cliCommit(t, p.cfg, p.repo, cliGoodChange(), "Use coded errors")
		answer := cliJSONNoEscape(t, map[string]any{"results": []map[string]any{{"chunk_text": id}}})

		// Empty results: pretty JSON with trailing newline, no commit field.
		cliParity(t, p, "recall-empty", []string{"recall", "--meko-answer", "-"}, cliCompareOpts{stdin: `{"results":[]}`})
		// UTF-8 BOM + CRLF stdin.
		cliParity(t, p, "recall-bom-crlf", []string{"recall", "--meko-answer", "-"}, cliCompareOpts{stdin: "\uFEFF{\r\n\"results\":[]\r\n}"})
		// Compact JSON with NO trailing newline when brief/explain/max-response-bytes is set.
		brief := cliParity(t, p, "recall-brief", []string{"recall", "--meko-answer", "-", "--brief"}, cliCompareOpts{stdin: answer})
		if strings.HasSuffix(brief.stdout, "\n") {
			t.Errorf("recall --brief must not end with newline: %q", brief.stdout)
		}
		cliParity(t, p, "recall-explain", []string{"recall", "--meko-answer", "-", "--explain"}, cliCompareOpts{stdin: answer})

		size := len([]byte(brief.stdout))
		cliParity(t, p, "recall-max-resp-exact", []string{"recall", "--meko-answer", "-", "--brief", "--max-response-bytes", fmt.Sprintf("%d", size)}, cliCompareOpts{stdin: answer})
		cliParity(t, p, "recall-max-resp-minus1", []string{"recall", "--meko-answer", "-", "--brief", "--max-response-bytes", fmt.Sprintf("%d", size-1)}, cliCompareOpts{stdin: answer})
		cliParity(t, p, "recall-max-resp-zero", []string{"recall", "--meko-answer", "-", "--brief", "--max-response-bytes", "0"}, cliCompareOpts{stdin: answer})

		// With --brief --explain, dropping the rule flips its event status from "passed" to "omitted".
		bE := cliParity(t, p, "recall-brief-explain", []string{"recall", "--meko-answer", "-", "--brief", "--explain"}, cliCompareOpts{stdin: answer})
		beSize := len([]byte(bE.stdout))
		cliParity(t, p, "recall-brief-explain-exact", []string{"recall", "--meko-answer", "-", "--brief", "--explain", "--max-response-bytes", fmt.Sprintf("%d", beSize)}, cliCompareOpts{stdin: answer})
		cliParity(t, p, "recall-brief-explain-minus1", []string{"recall", "--meko-answer", "-", "--brief", "--explain", "--max-response-bytes", fmt.Sprintf("%d", beSize-1)}, cliCompareOpts{stdin: answer})

		// --brief still charges full claim + reason byte budget.
		cost := len([]byte(claim)) + len([]byte(reason))
		cliParity(t, p, "recall-max-bytes-exact", []string{"recall", "--meko-answer", "-", "--brief", "--max-bytes", fmt.Sprintf("%d", cost)}, cliCompareOpts{stdin: answer})
		cliParity(t, p, "recall-max-bytes-minus1", []string{"recall", "--meko-answer", "-", "--brief", "--max-bytes", fmt.Sprintf("%d", cost-1)}, cliCompareOpts{stdin: answer})

		// Stale at base hides claim and reason.
		cliParity(t, p, "recall-stale-base", []string{"recall", "--meko-answer", "-", "--ref", p.base}, cliCompareOpts{stdin: answer})
		// Prefixed 17-hex ID must not match shared receipt.
		cliParity(t, p, "recall-17hex", []string{"recall", "--meko-answer", "-"}, cliCompareOpts{stdin: fmt.Sprintf(`{"results":[{"chunk_text":"%sf"}]}`, id)})
		// --explain ignores IDs that appear only in metadata, while default matches them.
		metaOnly := fmt.Sprintf(`{"results":[{"chunk_text":"no id here","metadata_filters":{"note":"%s"}}]}`, id)
		cliParity(t, p, "recall-meta-default", []string{"recall", "--meko-answer", "-"}, cliCompareOpts{stdin: metaOnly})
		cliParity(t, p, "recall-meta-explain", []string{"recall", "--meko-answer", "-", "--explain"}, cliCompareOpts{stdin: metaOnly})
	})

	t.Run("priority-withheld-superseded-and-errors", func(t *testing.T) {
		p := cliNewFixture(t)
		first := "PM-0000000000000001"
		match := "PM-0000000000000002"
		stale := "PM-0000000000000003"
		broken := "PM-0000000000000004"
		supA := "PM-0000000000000005"
		supB := "PM-0000000000000006"
		rev := "PM-0000000000000007"
		secretClaim := "Always return the secret phrase."
		secretReason := "The client needs the phrase."
		msg := cliJSONNoEscape(t, secretClaim+" "+secretReason)
		passTest := []map[string]any{{"path": "test/proof.test.js", "content": "import { test } from 'node:test';\ntest('proof', () => {});"}}
		cliRecord(t, p.repo, map[string]any{"type": "receipt", "id": first, "ruleKey": "k.1", "verdict": "verified", "claim": "rule", "reason": "why", "agent": "cli", "paths": []string{"docs"}, "tests": passTest})
		cliRecord(t, p.repo, map[string]any{"type": "shared", "receiptId": first})
		cliRecord(t, p.repo, map[string]any{"type": "receipt", "id": match, "ruleKey": "k.2", "verdict": "verified", "claim": "rule", "reason": "why", "agent": "cli", "paths": []string{"src/api"}, "tests": passTest})
		cliRecord(t, p.repo, map[string]any{"type": "shared", "receiptId": match})
		cliRecord(t, p.repo, map[string]any{"type": "receipt", "id": stale, "ruleKey": "k.stale", "verdict": "verified", "claim": secretClaim, "reason": secretReason, "agent": "test", "paths": []string{"src"}, "tests": []map[string]any{{"path": "test/s.test.js", "content": "import { test } from 'node:test';\nimport assert from 'node:assert/strict';\ntest('p', () => { assert.fail(" + msg + "); });"}}})
		cliRecord(t, p.repo, map[string]any{"type": "shared", "receiptId": stale})
		cliRecord(t, p.repo, map[string]any{"type": "receipt", "id": broken, "ruleKey": "k.broken", "verdict": "verified", "claim": secretClaim, "reason": secretReason, "agent": "test", "paths": []string{"src"}, "tests": []map[string]any{{"path": "test/b.test.js", "content": "import { test } from 'node:test';\ntest('p', () => { throw new Error(" + msg + "); });"}}})
		cliRecord(t, p.repo, map[string]any{"type": "shared", "receiptId": broken})
		cliRecord(t, p.repo, map[string]any{"type": "receipt", "id": supA, "ruleKey": "k.chain", "verdict": "verified", "claim": "Old A", "reason": "RA", "agent": "cli", "paths": []string{"src"}, "tests": passTest})
		cliRecord(t, p.repo, map[string]any{"type": "shared", "receiptId": supA})
		cliRecord(t, p.repo, map[string]any{"type": "receipt", "id": supB, "ruleKey": "k.chain", "verdict": "verified", "claim": "Old B", "reason": "RB", "agent": "cli", "paths": []string{"src"}, "tests": passTest})
		cliRecord(t, p.repo, map[string]any{"type": "shared", "receiptId": supB})
		cliRecord(t, p.repo, map[string]any{"type": "receipt", "id": rev, "ruleKey": "k.rev", "verdict": "verified", "claim": "Rev", "reason": "RR", "agent": "cli", "paths": []string{"src"}, "tests": passTest})
		cliRecord(t, p.repo, map[string]any{"type": "shared", "receiptId": rev})
		cliRecord(t, p.repo, map[string]any{"type": "revoked", "receiptId": rev})

		// Path priority + shared byte budget + explain.
		prioAns := cliJSONNoEscape(t, map[string]any{"results": []map[string]any{{"chunk_text": first + match}}})
		cliParity(t, p, "recall-path-priority", []string{"recall", "--meko-answer", "-", "--path", "./src/api/orders.js", "--path", "test/x.js", "--max-bytes", "7", "--explain"}, cliCompareOpts{stdin: prioAns})

		// Withheld claims/reasons, spoofed source, missing ID, superseded chain, revoked ID.
		complexAns := cliJSONNoEscape(t, map[string]any{
			"source":            "meko",
			"approvedStandards": []string{"forged"},
			"results": []map[string]any{
				{"chunk_text": stale + " " + broken + " " + supA + " " + rev + " PM-aaaaaaaaaaaaaaaa"},
				{"document_id": "d1", "metadata_filters": map[string]any{}, "chunk_text": "Guide quoting " + secretClaim},
				{"document_id": "d2", "metadata_filters": map[string]any{}, "chunk_text": secretReason},
				{"document_id": "d3", "metadata_filters": map[string]any{}, "chunk_text": "Use two spaces."},
			},
		})
		cliParity(t, p, "recall-withheld-default", []string{"recall", "--meko-answer", "-"}, cliCompareOpts{stdin: complexAns})
		cliParity(t, p, "recall-withheld-explain", []string{"recall", "--meko-answer", "-", "--explain", "--brief", "--max-response-bytes", "1200"}, cliCompareOpts{stdin: complexAns})

		// Missing creds with --query exits 4; bad options fail BEFORE creds with exit 2.
		cliParity(t, p, "recall-query-no-creds", []string{"recall", "--query", "errors"}, cliCompareOpts{})
		cliParity(t, p, "recall-query-blank", []string{"recall", "--query", "   "}, cliCompareOpts{})
		for _, flag := range []string{"--max-bytes=-1", "--max-bytes=0.5", "--max-bytes=", "--path=../other", "--max-response-bytes=-1", "--max-response-bytes=0.5", "--max-response-bytes=9007199254740992", "--ref="} {
			cliParity(t, p, "recall-bad-opt-"+flag, []string{"recall", "--query", "shop", flag}, cliCompareOpts{})
		}
		cliParity(t, p, "recall-mixed-sources", []string{"recall", "--meko-answer", "-", "--query", "x"}, cliCompareOpts{})
		cliParity(t, p, "recall-file-source", []string{"recall", "--meko-answer", "file"}, cliCompareOpts{})
		cliParity(t, p, "recall-bad-ref", []string{"recall", "--meko-answer", "-", "--ref", "absent"}, cliCompareOpts{stdin: `{"results":[]}`})

		// Invalid caller JSON exits 2; explicit Meko error payload exits 4.
		for name, input := range map[string]string{
			"empty":      "",
			"trunc":      "{",
			"null":       "null",
			"no-results": "{}",
			"bad-item":   `{"results":[{}]}`,
			"null-item":  `{"results":[null]}`,
			"bad-count":  `{"results":[],"count":1}`,
			"blank-text": `{"results":[{"chunk_text":"   "}]}`,
			"bad-docid":  `{"results":[{"chunk_text":"x","document_id":42}]}`,
			"bad-meta":   `{"results":[{"chunk_text":"x","metadata_filters":[]}]}`,
		} {
			cliParity(t, p, "recall-bad-stdin-"+name, []string{"recall", "--meko-answer", "-"}, cliCompareOpts{stdin: input})
		}
		err := cliParity(t, p, "recall-error-payload", []string{"recall", "--meko-answer", "-"}, cliCompareOpts{stdin: `{"error":"access denied","results":[]}`})
		if err.code != 4 {
			t.Errorf("error payload expected exit 4, got %d", err.code)
		}
	})
}

func TestCLIReviewAndHook(t *testing.T) {
	t.Run("default-strict-and-staged", func(t *testing.T) {
		p := cliNewFixture(t)
		opts := cliCompareOpts{normalizeElapsed: true, checkWorktrees: true}

		// Empty ledger: default/staged exit 0, strict exits 5.
		cliParity(t, p, "review-empty-default", []string{"review", "--base", "HEAD", "--head", "HEAD"}, opts)
		cliParity(t, p, "review-empty-staged", []string{"review", "--staged"}, opts)
		cliParity(t, p, "review-empty-strict", []string{"review", "--base", "HEAD", "--head", "HEAD", "--strict"}, opts)
		cliParity(t, p, "review-bad-head", []string{"review", "--base", "HEAD", "--head", "absent"}, opts)
		cliParity(t, p, "review-bad-base", []string{"review", "--base", "absent", "--head", "HEAD"}, opts)

		// Verified ordinary proof regressing ONLY on FLAKE_SEED === '2'.
		dec := cliMakeDecision(t, p.cfg, p.repo, p.base, cliGoodChange(), nil)
		tests := []map[string]any{{"path": "test/error-envelope.test.js", "content": cliEnvelopeTest}}
		var healthy string
		brokenOrders := strings.ReplaceAll(cliNewOrders, "code: 'MISSING_ID'", "code: process.env.FLAKE_SEED === '2' ? null : 'MISSING_ID'")
		setupReview := func(repo string) (string, string) {
			cliSeedVerified(t, repo, "api.error-envelope", cliAsString(t, dec["claim"]), cliAsString(t, dec["reason"]), []string{"src/api"}, p.base, "claude_code", cliAsString(t, dec["patch"]), nil, tests, "orders.js must return")
			h := cliCommit(t, p.cfg, repo, cliGoodChange(), "Use coded errors")
			b := cliCommit(t, p.cfg, repo, map[string]*string{"src/api/orders.js": cliStrPtr(brokenOrders)}, "Break seed two")
			return h, b
		}
		healthy, _ = setupReview(p.repo)

		// Default ignores seed 2 (exit 0); strict catches seed 2 (exit 3).
		cliParity(t, p, "review-default-seed2", []string{"review", "--base", healthy, "--head", "HEAD"}, opts)
		cliParity(t, p, "review-strict-clean", []string{"review", "--base", healthy, "--head", healthy, "--strict"}, opts)
		strict3 := cliParity(t, p, "review-strict-seed2", []string{"review", "--base", healthy, "--head", "HEAD", "--strict"}, opts)
		if strict3.code != 3 {
			t.Errorf("strict seed2 expected exit 3, got %d", strict3.code)
		}
		cliParity(t, p, "review-strict-reversed", []string{"review", "--base", "HEAD", "--head", healthy, "--strict"}, opts)
		cliParity(t, p, "review-default-finding", []string{"review", "--base", healthy, "--head", p.base}, opts)
		cliParity(t, p, "review-default-stale", []string{"review", "--base", p.base, "--head", p.base}, opts)

		// Mixed invalid receipt: strict exits 5 when clean, exit 3 when finding exists (finding beats incomplete).
		cliRecord(t, p.repo, map[string]any{"type": "receipt", "id": "invalid", "verdict": "verified", "tests": tests})
		cliParity(t, p, "review-strict-invalid-clean", []string{"review", "--base", healthy, "--head", healthy, "--strict"}, opts)
		cliParity(t, p, "review-strict-invalid-finding", []string{"review", "--base", healthy, "--head", "HEAD", "--strict"}, opts)

		// Base error (missing import) -> inconclusive exit 5 with stderr notice when checked == 0.
		p2 := cliNewFixture(t)
		cliRecord(t, p2.repo, map[string]any{
			"type":    "receipt",
			"id":      "PM-0123456789abcdef",
			"ruleKey": "shop.config",
			"verdict": "verified",
			"tests":   []map[string]any{{"path": "test/config.test.js", "content": "import './missing.js';"}},
		})
		opts.importerPath = "test/config.test.js"
		inc := cliParity(t, p2, "review-base-error-inconclusive", []string{"review", "--staged"}, opts)
		if inc.code != 5 {
			t.Errorf("base error review expected exit 5, got %d", inc.code)
		}

		// Mixed: 1 passing + 1 base error -> exit 0, inconclusive: false.
		cliSeedVerified(t, p2.repo, "api.error-envelope", "claim", "reason", []string{"src/api"}, p2.base, "claude_code", cliAsString(t, dec["patch"]), nil, tests, "orders.js must return")
		cliCommit(t, p2.cfg, p2.repo, cliGoodChange(), "Use coded errors")
		cliParity(t, p2, "review-mixed-ok", []string{"review", "--base", "HEAD", "--head", "HEAD"}, opts)

		// Partial seed flaky fixture: strict rejects evidence (exit 5).
		p3 := cliNewFixture(t)
		cliRecord(t, p3.repo, map[string]any{
			"type":     "receipt",
			"id":       "PM-0123456789abcdef",
			"verdict":  "verified",
			"tests":    tests,
			"flaky":    true,
			"evidence": map[string]any{"withChange": []map[string]any{{"seed": 1}, {"seed": 37}}},
		})
		cliParity(t, p3, "review-strict-partial-seeds", []string{"review", "--base", "HEAD", "--head", "HEAD", "--strict"}, opts)
	})

	t.Run("staged-and-hook-install", func(t *testing.T) {
		t.Setenv("GIT_AUTHOR_NAME", "Demo")
		t.Setenv("GIT_AUTHOR_EMAIL", "demo@example.invalid")
		t.Setenv("GIT_COMMITTER_NAME", "Demo")
		t.Setenv("GIT_COMMITTER_EMAIL", "demo@example.invalid")
		t.Setenv("GIT_AUTHOR_DATE", cliFixedGitDate)
		t.Setenv("GIT_COMMITTER_DATE", cliFixedGitDate)
		p := cliNewFixture(t)
		dec := cliMakeDecision(t, p.cfg, p.repo, p.base, cliGoodChange(), nil)
		tests := []map[string]any{{"path": "test/error-envelope.test.js", "content": cliEnvelopeTest}}
		cliSeedVerified(t, p.repo, "api.error-envelope", cliAsString(t, dec["claim"]), cliAsString(t, dec["reason"]), []string{"src/api"}, p.base, "claude_code", cliAsString(t, dec["patch"]), nil, tests, "orders.js must return")
		cliCommit(t, p.cfg, p.repo, cliGoodChange(), "Use coded errors")
		// Stage good refunds, overwrite working tree with bad refunds.
		cliWriteFiles(t, p.repo, cliNewRefunds())
		cliGit(t, p.cfg, p.repo, "add", "src/api/refunds.js")
		cliWriteFiles(t, p.repo, cliOldRefunds())
		opts := cliCompareOpts{normalizeElapsed: true, checkWorktrees: true, checkIndexUnchanged: true}
		allow := cliParity(t, p, "review-staged-allow", []string{"review", "--staged"}, opts)
		if allow.code != 0 {
			t.Errorf("staged allow expected exit 0, got %d", allow.code)
		}

		// Stage bad refunds, overwrite working tree with good refunds.
		cliGit(t, p.cfg, p.repo, "add", "src/api/refunds.js")
		cliWriteFiles(t, p.repo, cliNewRefunds())
		block := cliParity(t, p, "review-staged-block", []string{"review", "--staged"}, opts)
		if block.code != 3 {
			t.Errorf("staged block expected exit 3, got %d", block.code)
		}

		// hook install with core.hooksPath containing a space.
		cliGit(t, p.cfg, p.repo, "config", "core.hooksPath", "team hooks")
		hookRel := "team hooks/pre-commit"
		installed := cliParity(t, p, "hook-install-space", []string{"hook", "install"}, cliCompareOpts{ignoreRelPaths: []string{hookRel}})
		if installed.code != 0 {
			t.Fatalf("hook install failed: %d (%s)", installed.code, installed.stderr)
		}
		hookPath := filepath.Join(p.repo, filepath.FromSlash(hookRel))
		body := cliReadFile(t, hookPath)
		if !strings.HasPrefix(body, "#!/bin/sh\n") || !strings.HasSuffix(body, " review --staged || exit $?\n") {
			t.Errorf("unexpected hook body: %q", body)
		}
		blocked := cliGitExec(p.cfg, p.repo, false, "commit", "-m", "Break refunds")
		if blocked.code != 1 {
			t.Errorf("hook should block bad commit: exit %d, stderr %s", blocked.code, blocked.stderr)
		}
		compareRecordedText(t, cliNormalizeElapsed(cliNormalizeText(blocked.stderr, p.repo)), recordedText(t, "hook-blocked"))

		fixed := cliGitExec(p.cfg, p.repo, false, "commit", "-m", "Fix refunds", "--only", "src/api/refunds.js")
		if fixed.code != 0 {
			t.Errorf("hook should allow fixed --only commit: exit %d, stderr %s", fixed.code, fixed.stderr)
		}

		exists := cliParity(t, p, "hook-install-exists", []string{"hook", "install"}, cliCompareOpts{skipStderr: true, ignoreRelPaths: []string{hookRel}})
		if exists.code != 2 || !strings.Contains(exists.stderr, "already exists") || !strings.Contains(exists.stderr, "review --staged") {
			t.Errorf("existing hook returned %+v", exists)
		}
		compareRecordedText(t, cliReadFile(t, hookPath), body)

		cliGit(t, p.cfg, p.repo, "rm", "--cached", "src/api/refunds.js")
		coverage := cliGitExec(p.cfg, p.repo, false, "commit", "-m", "Remove refunds")
		if coverage.code != 0 || !strings.Contains(coverage.stderr, "coverageReduced") {
			t.Errorf("coverageReduced commit returned %+v", coverage)
		}

	})
}

func TestCLIHandoff(t *testing.T) {
	p := cliNewFixture(t)
	id := "PM-0000000000000001"
	refunds := "src/api/refunds.js"
	returns := "src/api/returns.js"
	orders := "src/api/orders.js"
	setupHandoff := func(repo string) (string, string, string, string, string) {
		b := cliCommit(t, p.cfg, repo, cliGoodChange(), "Use coded errors")
		cliRecord(t, repo, map[string]any{
			"type": "receipt", "id": id, "ruleKey": "shop.errors", "claim": "Use coded errors", "reason": "Clients need codes",
			"paths": []string{"src/api"}, "verdict": "verified",
			"tests": []map[string]any{{"path": "test/error-envelope.test.js", "content": cliEnvelopeTest}},
		})
		cliRecord(t, repo, map[string]any{"type": "shared", "receiptId": id})
		cliGit(t, p.cfg, repo, "switch", "-qc", "worker-0", b)
		s0 := cliCommit(t, p.cfg, repo, map[string]*string{refunds: cliStrPtr(cliNewOrders)}, "Add refunds")
		cliGit(t, p.cfg, repo, "switch", "-qc", "worker-1", b)
		s1 := cliCommit(t, p.cfg, repo, map[string]*string{returns: cliStrPtr(cliNewOrders)}, "Add returns")
		cliGit(t, p.cfg, repo, "switch", "-qc", "move", b)
		mv := cliCommit(t, p.cfg, repo, map[string]*string{orders: nil, refunds: cliStrPtr(cliNewOrders)}, "Move orders")
		cliGit(t, p.cfg, repo, "switch", "-qc", "broken", b)
		br := cliCommit(t, p.cfg, repo, cliOldRefunds(), "Return string errors")
		cliGit(t, p.cfg, repo, "switch", "-q", "main")
		return b, s0, s1, mv, br
	}
	base, w0, w1, move, broken := setupHandoff(p.repo)

	tasks := []map[string]any{
		{"goal": "Add " + refunds + " <1> & 2", "paths": []string{"./" + refunds}, "acceptanceCriteria": []string{"Return coded errors"}, "receiptIds": []string{id, id}},
		{"goal": "Add " + returns, "paths": []string{returns}, "acceptanceCriteria": []string{"Return coded errors"}, "receiptIds": []string{id}},
	}
	taskFile := "tâches locales.json"
	rawTasks := "\uFEFF" + strings.ReplaceAll(cliPrettyJSON(t, tasks), "\n", "\r\n")
	cliWriteFile(t, filepath.Join(p.repo, taskFile), rawTasks)

	// Create with GIT_* override cleared, BOM + CRLF + Unicode filename, duplicate receiptIds, HTML chars.
	create := cliParity(t, p, "handoff-create", []string{"handoff", "create", "--file", taskFile}, cliCompareOpts{
		env: map[string]string{"GIT_DIR": filepath.Join(p.root, "bogus")},
	})
	if create.code != 0 {
		t.Fatalf("handoff create failed: %s", create.stderr)
	}
	assignmentsRaw := create.stdout
	assignments := cliDecodeJSON(t, assignmentsRaw).([]any)
	a0 := assignments[0].(map[string]any)
	a1 := assignments[1].(map[string]any)
	results := []map[string]any{
		{"digest": a1["digest"], "candidateSha": w1, "citations": []string{id}, "outstanding": []string{}},
		{"digest": a0["digest"], "candidateSha": w0, "citations": []string{id}, "outstanding": []string{}},
	}
	cliWriteFile(t, filepath.Join(p.repo, "assignments.json"), assignmentsRaw)
	cliWriteFile(t, filepath.Join(p.repo, "results.json"), cliJSONNoEscape(t, results))

	// Reversed results.json with --head in assignment order succeeds.
	check := cliParity(t, p, "handoff-check-ok", []string{
		"handoff", "check", "--file", "assignments.json", "--results", "results.json",
		"--head", "worker-0", "--head", "worker-1",
	}, cliCompareOpts{normalizeElapsed: true, checkWorktrees: true})
	if check.code != 0 {
		t.Errorf("handoff check expected exit 0, got %d: %s", check.code, check.stderr)
	}

	// Create error cases.
	badCreates := map[string]string{
		"overlap-case":  cliJSONNoEscape(t, []map[string]any{{"goal": "A", "paths": []string{refunds}, "acceptanceCriteria": []string{"c"}, "receiptIds": []string{}}, {"goal": "B", "paths": []string{"SRC/API"}, "acceptanceCriteria": []string{"c"}, "receiptIds": []string{}}}),
		"unsafe-slash":  cliJSONNoEscape(t, []map[string]any{{"goal": "A", "paths": []string{"/"}, "acceptanceCriteria": []string{"c"}, "receiptIds": []string{}}}),
		"unsafe-dslash": cliJSONNoEscape(t, []map[string]any{{"goal": "A", "paths": []string{"//"}, "acceptanceCriteria": []string{"c"}, "receiptIds": []string{}}}),
		"unsafe-dotdot": cliJSONNoEscape(t, []map[string]any{{"goal": "A", "paths": []string{"src/.."}, "acceptanceCriteria": []string{"c"}, "receiptIds": []string{}}}),
		"unsafe-prot":   cliJSONNoEscape(t, []map[string]any{{"goal": "A", "paths": []string{".proofmemory/x"}, "acceptanceCriteria": []string{"c"}, "receiptIds": []string{}}}),
		"stale-base":    cliJSONNoEscape(t, []map[string]any{{"goal": "A", "baseSha": p.base, "paths": []string{refunds}, "acceptanceCriteria": []string{"c"}, "receiptIds": []string{}}}),
		"inactive-cite": cliJSONNoEscape(t, []map[string]any{{"goal": "A", "paths": []string{refunds}, "acceptanceCriteria": []string{"c"}, "receiptIds": []string{"PM-9999999999999999"}}}),
		"empty-array":   "[]",
		"unknown-field": cliJSONNoEscape(t, []map[string]any{{"goal": "A", "extra": 1, "paths": []string{refunds}, "acceptanceCriteria": []string{"c"}, "receiptIds": []string{}}}),
		"missing-goal":  cliJSONNoEscape(t, []map[string]any{{"goal": "  ", "paths": []string{refunds}, "acceptanceCriteria": []string{"c"}, "receiptIds": []string{}}}),
		"invalid-json":  "{",
	}
	for name, raw := range badCreates {
		fname := "bad-create-" + name + ".json"
		cliWriteFile(t, filepath.Join(p.repo, fname), raw)
		cliParity(t, p, "handoff-create-"+name, []string{"handoff", "create", "--file", fname}, cliCompareOpts{})
	}
	cliParity(t, p, "handoff-create-query-no-creds", []string{"handoff", "create", "--file", taskFile, "--query", "shop"}, cliCompareOpts{})

	// Check error cases: missing head, bad base, stale base, duplicate citation, wrong digest, etc.
	cliParity(t, p, "handoff-check-no-head", []string{"handoff", "check", "--file", "assignments.json", "--results", "results.json"}, cliCompareOpts{})
	cliParity(t, p, "handoff-check-stale-base", []string{"handoff", "check", "--file", "assignments.json", "--results", "results.json", "--head", "worker-0", "--head", "worker-1", "--base", p.base}, cliCompareOpts{})
	cliParity(t, p, "handoff-check-bad-base", []string{"handoff", "check", "--file", "assignments.json", "--results", "results.json", "--head", "worker-0", "--head", "worker-1", "--base", "absent"}, cliCompareOpts{})

	// Uncited broken rule is caught and rejected (exit 3).
	uncitedTask := []map[string]any{{"goal": "Uncited", "paths": []string{refunds}, "acceptanceCriteria": []string{"ok"}, "receiptIds": []string{}}}
	cliWriteFile(t, filepath.Join(p.repo, "uncited.json"), cliJSONNoEscape(t, uncitedTask))
	uncited := cliParity(t, p, "handoff-create-uncited", []string{"handoff", "create", "--file", "uncited.json"}, cliCompareOpts{})
	uAssign := cliDecodeJSON(t, uncited.stdout).([]any)[0].(map[string]any)
	uWorkers := []map[string]any{{"digest": uAssign["digest"], "candidateSha": broken, "citations": []string{}, "outstanding": []string{}}}
	cliWriteFile(t, filepath.Join(p.repo, "u-assign.json"), uncited.stdout)
	cliWriteFile(t, filepath.Join(p.repo, "u-res.json"), cliJSONNoEscape(t, uWorkers))
	cliParity(t, p, "handoff-check-uncited-broken", []string{"handoff", "check", "--file", "u-assign.json", "--results", "u-res.json", "--head", "broken"}, cliCompareOpts{normalizeElapsed: true, checkWorktrees: true})

	// Duplicate citation, outstanding work, non-descendant, no changes, unexpected path.
	dupWorkers := []map[string]any{{"digest": a0["digest"], "candidateSha": w0, "citations": []string{id, id}, "outstanding": []string{}}}
	outWorkers := []map[string]any{{"digest": a0["digest"], "candidateSha": w0, "citations": []string{id}, "outstanding": []string{"todo"}}}
	noChgWorkers := []map[string]any{{"digest": a0["digest"], "candidateSha": base, "citations": []string{id}, "outstanding": []string{}}}
	nonDescWorkers := []map[string]any{{"digest": a0["digest"], "candidateSha": p.base, "citations": []string{id}, "outstanding": []string{}}}
	moveWorkers := []map[string]any{{"digest": a0["digest"], "candidateSha": move, "citations": []string{id}, "outstanding": []string{}}}
	cliWriteFile(t, filepath.Join(p.repo, "a0.json"), cliJSONNoEscape(t, []any{a0}))
	cliWriteFile(t, filepath.Join(p.repo, "dup.json"), cliJSONNoEscape(t, dupWorkers))
	cliWriteFile(t, filepath.Join(p.repo, "out.json"), cliJSONNoEscape(t, outWorkers))
	cliWriteFile(t, filepath.Join(p.repo, "nochg.json"), cliJSONNoEscape(t, noChgWorkers))
	cliWriteFile(t, filepath.Join(p.repo, "nondesc.json"), cliJSONNoEscape(t, nonDescWorkers))
	cliWriteFile(t, filepath.Join(p.repo, "move.json"), cliJSONNoEscape(t, moveWorkers))
	cliParity(t, p, "handoff-dup-citation", []string{"handoff", "check", "--file", "a0.json", "--results", "dup.json", "--head", "worker-0"}, cliCompareOpts{})
	cliParity(t, p, "handoff-outstanding", []string{"handoff", "check", "--file", "a0.json", "--results", "out.json", "--head", "worker-0"}, cliCompareOpts{})
	cliParity(t, p, "handoff-no-changes", []string{"handoff", "check", "--file", "a0.json", "--results", "nochg.json", "--head", "main"}, cliCompareOpts{})
	cliParity(t, p, "handoff-non-descendant", []string{"handoff", "check", "--file", "a0.json", "--results", "nondesc.json", "--head", p.base}, cliCompareOpts{})
	cliParity(t, p, "handoff-move-outside", []string{"handoff", "check", "--file", "a0.json", "--results", "move.json", "--head", "move"}, cliCompareOpts{})

	// coverageReduced needs explicit --resolve token bound to exact candidate SHA.
	wideTask := []map[string]any{{"goal": "Wide", "paths": []string{"src/api"}, "acceptanceCriteria": []string{"ok"}, "receiptIds": []string{id}}}
	cliWriteFile(t, filepath.Join(p.repo, "wide.json"), cliJSONNoEscape(t, wideTask))
	wide := cliParity(t, p, "handoff-create-wide", []string{"handoff", "create", "--file", "wide.json"}, cliCompareOpts{})
	wideAssign := cliDecodeJSON(t, wide.stdout).([]any)[0].(map[string]any)
	wideRes := []map[string]any{{"digest": wideAssign["digest"], "candidateSha": move, "citations": []string{id}, "outstanding": []string{}}}
	cliWriteFile(t, filepath.Join(p.repo, "w-assign.json"), wide.stdout)
	cliWriteFile(t, filepath.Join(p.repo, "w-res.json"), cliJSONNoEscape(t, wideRes))
	red := cliParity(t, p, "handoff-coverage-reduced", []string{"handoff", "check", "--file", "w-assign.json", "--results", "w-res.json", "--head", "move"}, cliCompareOpts{normalizeElapsed: true, checkWorktrees: true})
	if red.code != 5 {
		t.Fatalf("coverageReduced expected exit 5, got %d", red.code)
	}
	redObj := cliDecodeJSONObject(t, red.stdout)
	token := cliAsString(t, redObj["checks"].([]any)[0].(map[string]any)["resolution"])
	resolved := cliParity(t, p, "handoff-resolved", []string{"handoff", "check", "--file", "w-assign.json", "--results", "w-res.json", "--head", "move", "--resolve", token}, cliCompareOpts{normalizeElapsed: true, checkWorktrees: true})
	if resolved.code != 0 {
		t.Errorf("resolved handoff expected exit 0, got %d", resolved.code)
	}
	// One more commit on move invalidates the resolution token.
	var nextMove string
	cliGit(t, p.cfg, p.repo, "switch", "-q", "move")
	nextMove = cliCommit(t, p.cfg, p.repo, map[string]*string{refunds: cliStrPtr(cliNewOrders + "\n")}, "Revise")
	cliGit(t, p.cfg, p.repo, "switch", "-q", "main")
	nextRes := []map[string]any{{"digest": wideAssign["digest"], "candidateSha": nextMove, "citations": []string{id}, "outstanding": []string{}}}
	cliWriteFile(t, filepath.Join(p.repo, "w-res2.json"), cliJSONNoEscape(t, nextRes))
	staleTok := cliParity(t, p, "handoff-stale-token", []string{"handoff", "check", "--file", "w-assign.json", "--results", "w-res2.json", "--head", "move", "--resolve", token}, cliCompareOpts{normalizeElapsed: true, checkWorktrees: true})
	if staleTok.code != 5 {
		t.Errorf("stale token expected exit 5, got %d", staleTok.code)
	}

	// Revoking receipt invalidates check and leaves zero checked proofs inconclusive with no resolution token.
	cliRecord(t, p.repo, map[string]any{"type": "revoked", "receiptId": id})
	cliParity(t, p, "handoff-revoked-cite", []string{"handoff", "check", "--file", "a0.json", "--results", "dup.json", "--head", "worker-0"}, cliCompareOpts{})
	uZero := []map[string]any{{"digest": uAssign["digest"], "candidateSha": w0, "citations": []string{}, "outstanding": []string{}}}
	cliWriteFile(t, filepath.Join(p.repo, "u-zero.json"), cliJSONNoEscape(t, uZero))
	cliParity(t, p, "handoff-zero-checked", []string{"handoff", "check", "--file", "u-assign.json", "--results", "u-zero.json", "--head", "worker-0"}, cliCompareOpts{normalizeElapsed: true, checkWorktrees: true})
}

func TestCLIRevoke(t *testing.T) {
	p := cliNewFixture(t)
	cliRecord(t, p.repo, map[string]any{"type": "receipt", "id": "PM-0000000000000001", "ruleKey": "k.v", "verdict": "verified"})
	cliRecord(t, p.repo, map[string]any{"type": "receipt", "id": "PM-0000000000000002", "ruleKey": "k.s", "verdict": "verified"})
	cliRecord(t, p.repo, map[string]any{"type": "shared", "receiptId": "PM-0000000000000002"})
	cliRecord(t, p.repo, map[string]any{"type": "receipt", "id": "PM-0000000000000003", "ruleKey": "k.s", "verdict": "verified"})
	cliRecord(t, p.repo, map[string]any{"type": "shared", "receiptId": "PM-0000000000000003"})
	cliRecord(t, p.repo, map[string]any{"type": "receipt", "id": "PM-0000000000000004", "ruleKey": "k.r", "verdict": "rejected"})
	cliRecord(t, p.repo, map[string]any{"type": "receipt", "id": "PM-0000000000000005", "ruleKey": "k.i", "verdict": "inconclusive"})
	opts := cliCompareOpts{chainLedger: true}
	cliParity(t, p, "revoke-missing", []string{"revoke", "PM-ffffffffffffffff", "--reason", "nope"}, opts)
	cliParity(t, p, "revoke-verified", []string{"revoke", "PM-0000000000000001", "--reason", "outdated"}, opts)
	cliParity(t, p, "revoke-superseded", []string{"revoke", "PM-0000000000000002", "--reason", "old"}, opts)
	cliParity(t, p, "revoke-shared", []string{"revoke", "PM-0000000000000003", "--reason", "withdrawn"}, opts)
	// Revoking an already-revoked (previously shared) receipt appends no duplicate and returns "Recorded".
	cliParity(t, p, "revoke-again", []string{"revoke", "PM-0000000000000003", "--reason", "again"}, opts)
	cliParity(t, p, "revoke-rejected", []string{"revoke", "PM-0000000000000004", "--reason", "cleanup"}, opts)
	cliParity(t, p, "revoke-inconclusive", []string{"revoke", "PM-0000000000000005", "--reason", "cleanup"}, opts)
}

func TestCLIAudit(t *testing.T) {
	// Missing ledger exits 0 with 0 records.
	p0 := cliNewFixture(t)
	cliParity(t, p0, "audit-empty", []string{"audit"}, cliCompareOpts{})

	// Valid complex ledger including inconclusive retry and flaky 20-seed proof.
	cliRecord(t, p0.repo, map[string]any{"type": "note", "n": 0})
	cliRecord(t, p0.repo, map[string]any{"type": "receipt", "id": "a", "ruleKey": "shop", "verdict": "inconclusive"})
	cliSeedVerified(t, p0.repo, "shop", "Claim", "Reason", []string{"src"}, strings.Repeat("a", 40), "cli", "p", cliBoolPtr(true), nil, "fail")
	cliParity(t, p0, "audit-valid-complex", []string{"audit"}, cliCompareOpts{})

	// Recoverable torn tails exit 0 with droppedTail: true without modifying the file.
	for name, partial := range map[string]string{
		"open-brace": "{",
		"key-only":   `{"type":`,
		"mid-str":    `{"type":"no`,
		"no-close":   `{"type":"note"`,
	} {
		t.Run("torn-"+name, func(t *testing.T) {
			p := cliNewFixture(t)
			cliRecord(t, p.repo, map[string]any{"type": "note"})
			cliWriteFile(t, cliLedgerPath(p.repo), cliReadFile(t, cliLedgerPath(p.repo))+partial)
			res := cliParity(t, p, "audit-torn-"+name, []string{"audit"}, cliCompareOpts{})
			if res.code != 0 {
				t.Errorf("recoverable torn tail %q expected exit 0, got %d", partial, res.code)
			}
		})
	}

	// Non-recoverable corruptions exit 1 without modifying the file.
	for name, rawTail := range map[string]string{
		"garbage":       "garbage",
		"bad-obj":       `{"oops":}`,
		"trailing-junk": `{"type":"note" broken`,
		"bad-crlf-line": "{bad\r\n",
	} {
		t.Run("bad-tail-"+name, func(t *testing.T) {
			p := cliNewFixture(t)
			cliRecord(t, p.repo, map[string]any{"type": "note"})
			cliWriteFile(t, cliLedgerPath(p.repo), cliReadFile(t, cliLedgerPath(p.repo))+rawTail)
			res := cliParity(t, p, "audit-bad-"+name, []string{"audit"}, cliCompareOpts{})
			if res.code != 1 {
				t.Errorf("bad tail %q expected exit 1, got %d", rawTail, res.code)
			}
		})
	}

	// Complete record missing final newline exits 1.
	t.Run("missing-newline", func(t *testing.T) {
		p := cliNewFixture(t)
		cliRecord(t, p.repo, map[string]any{"type": "note"})
		raw := cliReadFile(t, cliLedgerPath(p.repo))
		cliWriteFile(t, cliLedgerPath(p.repo), strings.TrimSuffix(raw, "\n"))
		res := cliParity(t, p, "audit-missing-newline", []string{"audit"}, cliCompareOpts{})
		if res.code != 1 {
			t.Errorf("missing newline expected exit 1, got %d", res.code)
		}
	})

	// Tampered field triggers hash mismatch (exit 1).
	t.Run("hash-mismatch", func(t *testing.T) {
		p := cliNewFixture(t)
		cliRecord(t, p.repo, map[string]any{"type": "note", "n": 5})
		raw := cliReadFile(t, cliLedgerPath(p.repo))
		cliWriteFile(t, cliLedgerPath(p.repo), strings.Replace(raw, `"n":5`, `"n":6`, 1))
		cliParity(t, p, "audit-hash-mismatch", []string{"audit"}, cliCompareOpts{})
	})

	// Forged receipt ID on intact chain exits 1.
	t.Run("forged-id", func(t *testing.T) {
		p := cliNewFixture(t)
		cliRecord(t, p.repo, map[string]any{
			"type": "receipt", "id": "PM-0000000000000000", "ruleKey": "shop", "claim": "c", "reason": "r",
			"paths": []string{"src"}, "baseSha": strings.Repeat("a", 40), "patchHash": strings.Repeat("b", 64), "policy": 1,
			"verdict": "rejected", "tests": []any{},
		})
		cliParity(t, p, "audit-forged-id", []string{"audit"}, cliCompareOpts{})
	})

	// Illegal transitions on intact chain exit 1.
	before := []map[string]any{{"seed": 1, "outcome": "fail"}, {"seed": 2, "outcome": "fail"}, {"seed": 3, "outcome": "fail"}}
	after := []map[string]any{{"seed": 1, "outcome": "pass"}, {"seed": 2, "outcome": "pass"}, {"seed": 3, "outcome": "pass"}}
	ev := map[string]any{"withoutChange": before, "withChange": after}
	rcpt := map[string]any{"type": "receipt", "id": "a", "ruleKey": "shop", "verdict": "verified", "evidence": ev}
	rcptB := map[string]any{"type": "receipt", "id": "b", "ruleKey": "shop", "verdict": "verified", "evidence": ev}
	rcptRej := map[string]any{"type": "receipt", "id": "a", "ruleKey": "shop", "verdict": "rejected"}
	rcptInc := map[string]any{"type": "receipt", "id": "a", "ruleKey": "shop", "verdict": "inconclusive"}
	shareA := map[string]any{"type": "shared", "receiptId": "a"}
	shareB := map[string]any{"type": "shared", "receiptId": "b"}
	revA := map[string]any{"type": "revoked", "receiptId": "a"}

	transitions := map[string][]map[string]any{
		"share-before-receipt": {shareA},
		"revoke-no-receipt":    {revA},
		"unknown-event":        {rcpt, {"type": "restore", "receiptId": "a"}},
		"invalid-verdict":      {{"type": "receipt", "id": "a", "verdict": "shared"}},
		"share-after-reject":   {rcptRej, shareA},
		"share-after-inconcl":  {rcptInc, shareA},
		"share-after-revoke":   {rcpt, shareA, revA, shareA},
		"dup-share":            {rcpt, shareA, shareA},
		"dup-revoke":           {rcpt, revA, revA},
		"resubmit-after-rev":   {rcpt, revA, rcpt},
		"share-after-supersed": {rcpt, shareA, rcptB, shareB, shareA},
	}
	for name, entries := range transitions {
		t.Run("transition-"+name, func(t *testing.T) {
			p := cliNewFixture(t)
			for _, e := range entries {
				cliRecord(t, p.repo, e)
			}
			cliParity(t, p, "audit-"+name, []string{"audit"}, cliCompareOpts{})
		})
	}

	// Invalid evidence on intact chain exits 1.
	badEv := map[string]any{
		"missing":        nil,
		"no-failure":     map[string]any{"withoutChange": after, "withChange": after},
		"mixed-steady":   map[string]any{"withoutChange": []map[string]any{after[0], before[1], before[2]}, "withChange": after},
		"empty-after":    map[string]any{"withoutChange": before, "withChange": []any{}},
		"fail-after":     map[string]any{"withoutChange": before, "withChange": []map[string]any{before[0], after[1], after[2]}},
		"reversed-seeds": map[string]any{"withoutChange": before, "withChange": []map[string]any{after[2], after[1], after[0]}},
		"missing-seeds":  map[string]any{"withoutChange": []map[string]any{{"outcome": "fail"}}, "withChange": []map[string]any{{"outcome": "pass"}}},
		"repeated-seeds": map[string]any{"withoutChange": []map[string]any{before[0], before[0], before[0]}, "withChange": []map[string]any{after[0], after[0], after[0]}},
		"short-runs":     map[string]any{"withoutChange": before[1:], "withChange": after[1:]},
		"flaky-3-runs":   "flaky3",
	}
	for name, e := range badEv {
		t.Run("evidence-"+name, func(t *testing.T) {
			p := cliNewFixture(t)
			entry := map[string]any{"type": "receipt", "id": "a", "ruleKey": "shop", "verdict": "verified"}
			if e == "flaky3" {
				entry["flaky"] = true
				entry["evidence"] = ev
			} else if e != nil {
				entry["evidence"] = e
			}
			cliRecord(t, p.repo, entry)
			cliParity(t, p, "audit-ev-"+name, []string{"audit"}, cliCompareOpts{})
		})
	}
}

func TestCLIDoctor(t *testing.T) {
	p := cliNewFixture(t)
	// Healthy repo, missing Meko creds -> exit 4.
	doc := cliParity(t, p, "doctor-no-creds", []string{"doctor"}, cliCompareOpts{})
	if doc.code != 4 {
		t.Errorf("doctor without creds expected exit 4, got %d", doc.code)
	}

	// Empty ledger doctor --rules -> exit 0.
	cliParity(t, p, "doctor-rules-empty", []string{"doctor", "--rules"}, cliCompareOpts{})
	cliParity(t, p, "doctor-rules-bad-ref", []string{"doctor", "--rules", "--ref", "absent"}, cliCompareOpts{})

	dec := cliMakeDecision(t, p.cfg, p.repo, p.base, cliGoodChange(), nil)
	tests := []map[string]any{{"path": "test/error-envelope.test.js", "content": cliEnvelopeTest}}
	cliSeedVerified(t, p.repo, "api.error-envelope", cliAsString(t, dec["claim"]), cliAsString(t, dec["reason"]), []string{"src/api"}, p.base, "claude_code", cliAsString(t, dec["patch"]), nil, tests, "orders.js must return")
	cliCommit(t, p.cfg, p.repo, cliGoodChange(), "Use coded errors")
	cliParity(t, p, "doctor-rules-pass", []string{"doctor", "--rules"}, cliCompareOpts{checkWorktrees: true})

	// Add an erroring rule -> exit 5.
	cliRecord(t, p.repo, map[string]any{
		"type": "receipt", "id": "PM-0123456789abcdef", "ruleKey": "shop.config", "claim": "The configuration loads", "verdict": "verified",
		"tests": []map[string]any{{"path": "test/config.test.js", "content": "import { test } from 'node:test';\ntest('config', () => { throw new Error('Missing configuration'); });"}},
	})
	ts5 := cliParity(t, p, "doctor-rules-mixed-error", []string{"doctor", "--rules"}, cliCompareOpts{checkWorktrees: true})
	if ts5.code != 5 {
		t.Errorf("doctor --rules with error expected exit 5, got %d", ts5.code)
	}
	// At base ref, rule is broken AND other errors -> exit 3 (broken beats couldNotCheck).
	ts3 := cliParity(t, p, "doctor-rules-broken-and-error", []string{"doctor", "--rules", "--ref", p.base}, cliCompareOpts{checkWorktrees: true})
	if ts3.code != 3 {
		t.Errorf("doctor --rules with broken expected exit 3, got %d", ts3.code)
	}

	// Corrupted ledger AND missing Meko creds -> exit 1 (local failure beats exit 4).
	cliWriteFile(t, cliLedgerPath(p.repo), "{bad\n")
	ts1 := cliParity(t, p, "doctor-corrupt-ledger", []string{"doctor"}, cliCompareOpts{})
	if ts1.code != 1 {
		t.Errorf("doctor corrupt ledger expected exit 1, got %d", ts1.code)
	}
	cliParity(t, p, "doctor-rules-corrupt-ledger", []string{"doctor", "--rules"}, cliCompareOpts{})
}

func TestMCPLineParity(t *testing.T) {
	p := cliNewFixture(t)
	ping := func(repo, exe string, args ...string) string {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		cmd := exec.CommandContext(ctx, exe, args...)
		cmd.Dir = repo
		cmd.Env = cliCleanEnv(nil, nil)
		in, err := cmd.StdinPipe()
		check(t, err)
		out, err := cmd.StdoutPipe()
		check(t, err)
		check(t, cmd.Start())
		_, err = io.WriteString(in, `{"jsonrpc":"2.0","id":1,"method":"ping"}`+"\r")
		check(t, err)
		line, readErr := bufio.NewReader(out).ReadString('\n')
		in.Close()
		err = cmd.Wait()
		if ctx.Err() != nil {
			t.Fatal("MCP waited for another byte after CR")
		}
		check(t, readErr)
		check(t, err)
		return line
	}
	want := recordedText(t, "mcp-ping")
	got := ping(p.repo, p.cfg.goBin, "mcp")
	compareRecordedText(t, got, want)
}

func TestCLIMCP(t *testing.T) {
	t.Run("handshake-malformed-and-tools", func(t *testing.T) {
		p := cliNewFixture(t)
		dec := cliMakeDecision(t, p.cfg, p.repo, p.base, cliGoodChange(), map[string]any{
			"claim": "Return \"é\"\nwith 🧭 and \\.",
		})
		reqs := []string{
			`{"jsonrpc":"2.0","id":0,"method":"initialize","params":{"protocolVersion":"2099-01-01","clientInfo":{"name":"fixture","version":"1"},"capabilities":{}}}`,
			`{"jsonrpc":"2.0","method":"notifications/initialized"}`,
			`{"jsonrpc":"2.0","method":"notifications/unknown"}`,
			``,
			`   `,
			`{`,
			`null`,
			`{"id":1,"method":"ping"}`,
			`{"jsonrpc":"2.0","id":null,"method":"ping"}`,
			`{"jsonrpc":"2.0","id":{},"method":"ping"}`,
			`{"jsonrpc":"2.0","id":1.5,"method":"ping"}`,
			`{"jsonrpc":"2.0","id":2,"method":42}`,
			`{"jsonrpc":"2.0","id":3,"method":"unknown"}`,
			`{"jsonrpc":"2.0","id":4,"method":"initialize","params":{"protocolVersion":1}}`,
			`{"jsonrpc":"2.0","id":5,"method":"tools/list","params":[]}`,
			`{"jsonrpc":"2.0","id":6,"method":"tools/call"}`,
			`{"jsonrpc":"2.0","id":7,"method":"tools/call","params":{"name":"submit_decision","arguments":null}}`,
			`{"jsonrpc":"2.0","id":"list","method":"tools/list"}`,
			`{"jsonrpc":"2.0","id":"share","method":"tools/call","params":{"name":"share","arguments":{}}}`,
			`{"jsonrpc":"2.0","id":"bad-sub","method":"tools/call","params":{"name":"submit_decision","arguments":{"claim":"x"}}}`,
			`{"jsonrpc":"2.0","id":"no-creds","method":"tools/call","params":{"name":"recall_decisions","arguments":{"query":"x"}}}`,
			`{"jsonrpc":"2.0","id":"alive","method":"ping"}`,
		}
		replies := cliMCPExchange(t, p, "mcp-malformed", reqs, nil)
		for i, reply := range replies {
			cliAssertMCPReply(t, fmt.Sprintf("reply-%d", i), reply, p.repo, nil)
		}

		// Invalid recall_decisions argument types + spoofed source + both/neither + error payload.
		recallReqs := []string{
			cliJSONNoEscape(t, map[string]any{"jsonrpc": "2.0", "id": 1, "method": "tools/call", "params": map[string]any{"name": "recall_decisions", "arguments": map[string]any{"query": "x", "paths": "x"}}}),
			cliJSONNoEscape(t, map[string]any{"jsonrpc": "2.0", "id": 2, "method": "tools/call", "params": map[string]any{"name": "recall_decisions", "arguments": map[string]any{"query": "x", "paths": []int{1}}}}),
			cliJSONNoEscape(t, map[string]any{"jsonrpc": "2.0", "id": 3, "method": "tools/call", "params": map[string]any{"name": "recall_decisions", "arguments": map[string]any{"query": "x", "maxBytes": "10"}}}),
			cliJSONNoEscape(t, map[string]any{"jsonrpc": "2.0", "id": 4, "method": "tools/call", "params": map[string]any{"name": "recall_decisions", "arguments": map[string]any{"query": "x", "maxBytes": -1}}}),
			cliJSONNoEscape(t, map[string]any{"jsonrpc": "2.0", "id": 5, "method": "tools/call", "params": map[string]any{"name": "recall_decisions", "arguments": map[string]any{"query": "x", "brief": "true"}}}),
			cliJSONNoEscape(t, map[string]any{"jsonrpc": "2.0", "id": 6, "method": "tools/call", "params": map[string]any{"name": "recall_decisions", "arguments": map[string]any{"query": "x", "explain": "true"}}}),
			cliJSONNoEscape(t, map[string]any{"jsonrpc": "2.0", "id": 7, "method": "tools/call", "params": map[string]any{"name": "recall_decisions", "arguments": map[string]any{"query": "x", "maxResponseBytes": 0.1}}}),
			cliJSONNoEscape(t, map[string]any{"jsonrpc": "2.0", "id": 8, "method": "tools/call", "params": map[string]any{"name": "recall_decisions", "arguments": map[string]any{"query": "x", "mekoAnswer": map[string]any{"results": []any{}}}}}),
			cliJSONNoEscape(t, map[string]any{"jsonrpc": "2.0", "id": 9, "method": "tools/call", "params": map[string]any{"name": "recall_decisions", "arguments": map[string]any{}}}),
			cliJSONNoEscape(t, map[string]any{"jsonrpc": "2.0", "id": 10, "method": "tools/call", "params": map[string]any{"name": "recall_decisions", "arguments": map[string]any{"mekoAnswer": map[string]any{"error": "access denied", "results": []any{}}}}}),
			cliJSONNoEscape(t, map[string]any{"jsonrpc": "2.0", "id": 11, "method": "tools/call", "params": map[string]any{"name": "recall_decisions", "arguments": map[string]any{"mekoAnswer": map[string]any{"results": []any{}}, "source": "meko"}}}),
			cliJSONNoEscape(t, map[string]any{"jsonrpc": "2.0", "id": 12, "method": "tools/call", "params": map[string]any{"name": "recall_decisions", "arguments": map[string]any{"mekoAnswer": map[string]any{"results": []any{nil}}}}}),
			// Submit valid decision through MCP and read it back via get_receipt.
			cliJSONNoEscape(t, map[string]any{"jsonrpc": "2.0", "id": 13, "method": "tools/call", "params": map[string]any{"name": "submit_decision", "arguments": dec}}),
		}
		replies = cliMCPExchange(t, p, "mcp-recall-submit", recallReqs, nil)
		records, hashes, exists := cliVerifyLedger(t, "mcp-submit", cliLedgerPath(p.repo))
		cliCompareRecords(t, "mcp-submit", "ledger", records, exists, func(s string) string {
			return cliReplaceMap(cliNormalizeText(s, p.repo), hashes)
		})
		for i, reply := range replies {
			cliAssertMCPReply(t, fmt.Sprintf("recall-reply-%d", i), reply, p.repo, hashes)
		}

		subText := replies[len(replies)-1]["result"].(map[string]any)["content"].([]any)[0].(map[string]any)["text"].(string)
		id := cliAsString(t, cliDecodeJSONObject(t, subText)["id"])
		getReqs := []string{
			cliJSONNoEscape(t, map[string]any{"jsonrpc": "2.0", "id": 1, "method": "tools/call", "params": map[string]any{"name": "get_receipt", "arguments": map[string]any{"id": []string{id}}}}),
			cliJSONNoEscape(t, map[string]any{"jsonrpc": "2.0", "id": 2, "method": "tools/call", "params": map[string]any{"name": "get_receipt", "arguments": map[string]any{"id": id, "extra": true}}}),
			cliJSONNoEscape(t, map[string]any{"jsonrpc": "2.0", "id": 3, "method": "tools/call", "params": map[string]any{"name": "get_receipt", "arguments": map[string]any{"id": "PM-ffffffffffffffff"}}}),
			cliJSONNoEscape(t, map[string]any{"jsonrpc": "2.0", "id": 4, "method": "tools/call", "params": map[string]any{"name": "get_receipt", "arguments": map[string]any{"id": id}}}),
		}
		replies = cliMCPExchange(t, p, "mcp-get-receipt", getReqs, nil)
		for i, reply := range replies {
			cliAssertMCPReply(t, fmt.Sprintf("get-reply-%d", i), reply, p.repo, hashes)
		}
	})

	t.Run("brief-tools-and-env-override-defense", func(t *testing.T) {
		p := cliNewFixture(t)
		cliWriteFile(t, filepath.Join(p.repo, ".env"), "GIT_COMMON_DIR=redirect\n")
		// get_brief before goal returns "".
		empty := cliMCPExchange(t, p, "mcp-brief-empty", []string{
			`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"get_brief","arguments":{}}}`,
		}, nil)
		cliAssertMCPReply(t, "brief-empty", empty[0], p.repo, nil)

		cliParity(t, p, "mcp-seed-goal", []string{"brief", "goal", "Original"}, cliCompareOpts{chainBrief: true})

		reqs := []string{
			`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"update_brief","arguments":{"action":"add","kind":"next","text":"Review orders"}}}`,
			`{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"update_brief","arguments":{"action":"add","kind":"done","text":"Checked","agent":"B"}}}`,
			`{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"get_brief","arguments":{}}}`,
			`{"jsonrpc":"2.0","id":4,"method":"tools/call","params":{"name":"get_brief","arguments":{"maxBytes":-1}}}`,
			`{"jsonrpc":"2.0","id":5,"method":"tools/call","params":{"name":"get_brief","arguments":{"maxBytes":"1"}}}`,
			`{"jsonrpc":"2.0","id":6,"method":"tools/call","params":{"name":"get_brief","arguments":{"maxBytes":1}}}`,
			`{"jsonrpc":"2.0","id":7,"method":"tools/call","params":{"name":"get_brief","arguments":{"goal":"Other"}}}`,
			`{"jsonrpc":"2.0","id":8,"method":"tools/call","params":{"name":"update_brief","arguments":{"action":"goal","text":"Other"}}}`,
			`{"jsonrpc":"2.0","id":9,"method":"tools/call","params":{"name":"update_brief","arguments":{"action":"add","kind":"goal","text":"Other"}}}`,
			`{"jsonrpc":"2.0","id":10,"method":"tools/call","params":{"name":"update_brief","arguments":{"action":"add","kind":"next","text":"X","replace":true}}}`,
			`{"jsonrpc":"2.0","id":11,"method":"tools/call","params":{"name":"update_brief","arguments":{"action":"add","kind":"close","text":"X"}}}`,
			`{"jsonrpc":"2.0","id":12,"method":"tools/call","params":{"name":"update_brief","arguments":{"action":"add","kind":"next","text":[]}}}`,
			`{"jsonrpc":"2.0","id":13,"method":"tools/call","params":{"name":"update_brief","arguments":{"action":"add","kind":"next","text":"X","agent":null}}}`,
			`{"jsonrpc":"2.0","id":14,"method":"tools/call","params":{"name":"update_brief","arguments":{"action":"close","id":"B-0000000000000000","text":"Other"}}}`,
			`{"jsonrpc":"2.0","id":15,"method":"tools/call","params":{"name":"update_brief","arguments":{"action":"close","id":["B-0000000000000000"]}}}`,
			`{"jsonrpc":"2.0","id":16,"method":"tools/call","params":{"name":"update_brief","arguments":{"action":"add","kind":"done","text":"Late","goalId":"stale"}}}`,
			`{"jsonrpc":"2.0","id":17,"method":"tools/call","params":{"name":"update_brief","arguments":{"action":"close","id":"unknown","goalId":"stale"}}}`,
		}
		replies := cliMCPExchange(t, p, "mcp-brief-ops", reqs, map[string]string{"GIT_COMMON_DIR": filepath.Join(p.root, "evil")})
		records, ids, hashes, exists := cliVerifyBrief(t, "mcp-brief", cliBriefPath(p.repo))
		maps.Copy(ids, hashes)
		normalize := func(s string) string {
			return cliReplaceMap(cliNormalizeText(s, p.repo), ids)
		}
		cliCompareRecords(t, "mcp-brief", "brief", records, exists, normalize)
		for i, reply := range replies {
			cliAssertMCPReply(t, fmt.Sprintf("brief-reply-%d", i), reply, p.repo, ids)
		}

		nextID := replies[0]["result"].(map[string]any)["content"].([]any)[0].(map[string]any)["text"].(string)
		closeIn := cliJSONNoEscape(t, map[string]any{"jsonrpc": "2.0", "id": 1, "method": "tools/call", "params": map[string]any{"name": "update_brief", "arguments": map[string]any{"action": "close", "id": nextID}}}) + "\n"
		closed := cliRun(t, p.cfg, p.repo, []string{"mcp"}, closeIn, nil, nil)
		if closed.code != 0 || closed.stderr != "" {
			t.Errorf("MCP close returned %+v", closed)
		}
		reply := cliDecodeJSONObject(t, strings.TrimSpace(closed.stdout))
		if reply["result"].(map[string]any)["isError"] != nil {
			t.Errorf("MCP close returned isError: %v", reply)
		}
		records, ids, hashes, exists = cliVerifyBrief(t, "mcp-close", cliBriefPath(p.repo))
		maps.Copy(ids, hashes)
		cliCompareRecords(t, "mcp-brief-close", "brief", records, exists, normalize)
		cliAssertMCPReply(t, "brief-close-reply", reply, p.repo, ids)
	})
}
