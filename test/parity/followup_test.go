package parity

import (
	"encoding/base64"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/loktrishal-05/proofmemory/internal/brief"
	contextfit "github.com/loktrishal-05/proofmemory/internal/context"
	"github.com/loktrishal-05/proofmemory/internal/jsjson"
	"github.com/loktrishal-05/proofmemory/internal/ledger"
	"github.com/loktrishal-05/proofmemory/internal/memory"
	"github.com/loktrishal-05/proofmemory/internal/run"
	"github.com/loktrishal-05/proofmemory/internal/store"
)

func TestQuotedBriefSecrets(t *testing.T) {
	p := cliNewPair(t)
	for _, tc := range []struct{ name, quoted, text string }{
		{"literal escape", `"synthetic\rfield"`, base64.StdEncoding.EncodeToString([]byte(`synthetic\rfield`))},
		{"multiline", "\"synthetic\r\nline\"", "synthetic\nline"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			for _, repo := range []string{p.tsRepo, p.goRepo} {
				writeFixture(t, repo, ".env", "FIXTURE_TOKEN="+tc.quoted+"\r\n")
				res := cliRun(t, p.cfg, repo, repo == p.goRepo, []string{"brief", "goal", tc.text, "--replace"}, "", nil, []string{"FIXTURE_TOKEN"})
				if res.code != 0 {
					t.Fatalf("brief goal exited %d", res.code)
				}
				lines, err := ledger.LoadLines(cliBriefPath(repo))
				check(t, err)
				entry := lines.Records[len(lines.Records)-1].(*jsjson.Object)
				if entry.String("text") != "[REDACTED]" {
					t.Errorf("quoted environment value leaked in the brief (Go=%v)", repo == p.goRepo)
				}
			}
		})
	}
}

func TestMalformedBriefScope(t *testing.T) {
	repo, base := newFixture(t)
	path := filepath.Join(repo, ".git", "proofmemory", "brief.jsonl")
	_, err := ledger.AppendLine(path, jsjson.New("kind", "goal", "commit", base, "paths", "src", "text", "Work", "agent", "cli"), nil, nil)
	check(t, err)
	writeFixture(t, repo, "outside", "changed")
	if s3Bridge(t, "brief-check", repo).String("kind") != "TypeError" {
		t.Fatal("expected Node to reject malformed scope")
	}
	if _, err := brief.CheckBrief(repo); err == nil {
		t.Fatal("malformed scope treated as unrestricted")
	}
}

func TestInvalidRecallText(t *testing.T) {
	ts := s3Bridge(t, "pack-recall", "", "diagnostics", jsjson.New("ref", "HEAD", "source", "caller"),
		"eligible", []any{jsjson.New("claim", 42)}, "standards", []any{}, "withheld", []any{}, "options", jsjson.New())
	if ts.String("kind") != "TypeError" {
		t.Fatal("Node did not reject numeric claim")
	}
	if _, err := contextfit.PackRecall(contextfit.Diagnostics{Ref: "HEAD", Source: "caller"}, []contextfit.Rule{{Claim: 42}}, nil, nil, contextfit.Options{}); err == nil {
		t.Fatal("non-text claim counted as zero bytes")
	}
}

func TestRecallPathRanking(t *testing.T) {
	repo, base := newFixture(t)
	proof := jsjson.New("path", proofPath, "content", testHeader+"test('ok',()=>assert.ok(true))")
	ids := []string{"PM-0000000000000001", "PM-0000000000000002"}
	for _, id := range ids {
		_, err := store.Record(repo, jsjson.New("type", "receipt", "id", id, "ruleKey", id, "verdict", "verified", "paths", "src", "tests", []any{proof}), nil)
		check(t, err)
		_, err = store.Record(repo, jsjson.New("type", "shared", "receiptId", id), nil)
		check(t, err)
	}
	answer := jsjson.New("results", []any{jsjson.New("chunk_text", strings.Join(ids, " "))})
	paths := []string{"src/file"}
	if s3Bridge(t, "recall", repo, "answer", answer, "ref", base, "paths", paths).String("kind") != "TypeError" {
		t.Fatal("Node did not reject malformed paths")
	}
	if _, err := memory.Recall(repo, answer, base, memory.RecallOpts{Paths: paths}); err == nil {
		t.Fatal("invalid path lists treated as no matches")
	}
}

func TestGitChildPath(t *testing.T) {
	dir := t.TempDir()
	ts := tsGate(t, "git-path", dir)
	if ts.String("code") != "ENOENT" {
		t.Fatalf("unexpected Node result %s", jsjson.Stringify(ts, 0))
	}
	if _, err := run.Git(dir, []string{"--version"}, []string{"PATH=" + dir}); err == nil || err.Error() != ts.String("message") {
		t.Fatalf("Git ran outside the supplied PATH or returned the wrong error: %v", err)
	}
}

func TestReplacedLock(t *testing.T) {
	path := store.LedgerPath(t.TempDir())
	lock := path + ".lock"
	err := store.WithFileLock(path, func() error {
		check(t, os.Rename(lock, lock+".old"))
		return os.WriteFile(lock, []byte("new owner"), 0600)
	})
	data, readErr := os.ReadFile(lock)
	if err == nil || readErr != nil || string(data) != "new owner" {
		t.Fatalf("lost lock was not reported or its successor was removed: %v, %v", err, readErr)
	}
}

func TestRelativeBriefStorage(t *testing.T) {
	// Beside the test, because a temporary directory on another drive has no relative path.
	repo, err := os.MkdirTemp(".", "relative-brief-")
	check(t, err)
	t.Cleanup(func() { _ = os.RemoveAll(repo) })
	repo, err = filepath.Abs(repo)
	check(t, err)
	t.Setenv("GIT_CEILING_DIRECTORIES", filepath.Dir(repo))
	gitFixture(t, repo, "init", "-q", "--separate-git-dir=metadata")
	cwd, err := os.Getwd()
	check(t, err)
	rel, err := filepath.Rel(cwd, repo)
	check(t, err)
	_, err = brief.ShowBrief(rel, nil)
	s3CompareErr(t, err, s3Bridge(t, "brief-show", rel))
}

func TestNullReplayEntry(t *testing.T) {
	repo, base := newFixture(t)
	proof := jsjson.New("path", proofPath, "content", testHeader+"test('ok',()=>assert.ok(true))")
	_, err := store.Record(repo, jsjson.New("type", "receipt", "id", "PM-0000000000000001",
		"verdict", "verified", "tests", []any{proof}, "flaky", true,
		"evidence", jsjson.New("withChange", []any{nil})), nil)
	check(t, err)
	ts := s3Bridge(t, "review", repo, "base", base, "head", base)
	if ts.String("kind") != "TypeError" {
		t.Fatal("expected TypeScript to reject the null entry")
	}
	if report, err := memory.Review(repo, base, base, false); err == nil {
		t.Fatalf("null seed record counted as a proof: %s", jsjson.Stringify(report, 0))
	}
}

func TestPublicationMissingPaths(t *testing.T) {
	clearEnvironmentSecrets(t)
	src, repo := t.TempDir(), t.TempDir()
	id := cliSeedVerified(t, src, "test.rule", "Example", "Reason", []string{"src"}, strings.Repeat("a", 40), "agent", "patch", nil, []map[string]any{{"path": "a.test.js", "content": "test()"}}, "failed")
	receipt, err := store.FindReceipt(src, id)
	check(t, err)
	_, err = store.Record(repo, receipt.Without("paths"), nil)
	check(t, err)
	ts := s3Bridge(t, "publication", repo, "id", id, "hasDatapackId", true, "datapackId", "d1")
	if ts.String("kind") != "TypeError" {
		t.Fatal("expected TypeScript to reject missing paths")
	}
	if _, err = memory.Publication(repo, id, s3StrPtr("d1"), nil); err == nil {
		t.Fatal("prepared an unscoped publication")
	}
}
