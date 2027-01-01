package parity

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/loktrishal-05/proofmemory/internal/jsjson"
	"github.com/loktrishal-05/proofmemory/internal/ledger"
	"github.com/loktrishal-05/proofmemory/internal/security"
	"github.com/loktrishal-05/proofmemory/internal/store"
)

func buildLedgerWriter(t *testing.T) string {
	t.Helper()
	binary := filepath.Join(t.TempDir(), "ledgerwriter.exe")
	cmd := exec.Command("go", "build", "-o", binary, "./testdata/ledgerwriter")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("build ledger writer: %v\n%s", err, out)
	}
	return binary
}

// The frozen TypeScript ledger checks both Go's reader and the exact writer bytes.
func TestCrossLanguageReceipts(t *testing.T) {
	clearEnvironmentSecrets(t)
	const source = `{"type":"receipt","ruleKey":"rule","claim":"\ud800💡<>&\u2029","reason":"why","paths":["b","a"],"baseSha":"cafebabe","patchHash":"ab","policy":1,"verdict":"verified","evidence":{"withoutChange":[{"seed":1,"outcome":"fail"},{"seed":2,"outcome":"fail"},{"seed":3,"outcome":"fail"}],"withChange":[{"seed":1,"outcome":"pass"},{"seed":2,"outcome":"pass"},{"seed":3,"outcome":"pass"}]},"secret":"dummy","other":{"10":0,"2":1,"🦋":1e-7,"￿":1e21}}`
	repo, reference := t.TempDir(), t.TempDir()
	item := parse(t, source).(*jsjson.Object)
	id := store.ReceiptID(item)
	item.Set("id", id)
	_, err := store.Record(repo, item, nil)
	check(t, err)
	want := recordedText(t, "ledger")
	writeFixture(t, reference, ".proofmemory/ledger.jsonl", want)
	found := store.History{}
	result, err := store.Audit(reference, found)
	check(t, err)
	if !result.OK || result.DroppedTail || found[id] == nil || found[id].Status != "verified" {
		t.Fatalf("Go could not verify TypeScript receipt: %s", result.Reason)
	}
	a, err := os.ReadFile(store.LedgerPath(repo))
	check(t, err)
	compareRecordedText(t, string(a), want)
	if bytes.Contains(a, []byte("dummy")) {
		t.Fatal("failed secret redaction")
	}
	assertCanonicalLedger(t, reference, result.Records)
	got, err := store.Audit(repo, nil)
	check(t, err)
	if !got.OK || got.DroppedTail || len(got.Records) != 1 {
		t.Fatalf("Go receipt audit: %+v", got)
	}
	assertCanonicalLedger(t, repo, got.Records)
}

func TestRedactGoContainers(t *testing.T) {
	clearEnvironmentSecrets(t)
	var decoded any
	check(t, json.Unmarshal([]byte(`{"password":"dummy","nested":[{"token":"dummy"}]}`), &decoded))
	input := []any{decoded, []string{"password=dummy"}, map[string]string{"cookie": "dummy"}}
	want := recordedText(t, "redacted")
	got, err := security.Redact(input, security.Options{Secrets: []string{}})
	check(t, err)
	if jsjson.CanonicalJSON(got) != want {
		t.Errorf("got %s, recording contains %s", jsjson.CanonicalJSON(got), want)
	}
	message := recordedText(t, "diagnostic")
	if got := ledger.Diagnostic(input); got != message {
		t.Errorf("diagnostic got %q, recording contains %q", got, message)
	}
}

// Independent Go processes and goroutines contend for the same on-disk lock.
func TestMixedWriters(t *testing.T) {
	clearEnvironmentSecrets(t)
	repo := t.TempDir()
	path := store.LedgerPath(repo)
	binary := buildLedgerWriter(t)
	results := make(chan error, 4)
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	// Hold the lock until the subprocess writers are ready, so the
	// contention test does not depend on process startup time.
	err := store.WithFileLock(path, func() error {
		for _, name := range []string{"process1", "process2"} {
			go func() {
				cmd := exec.CommandContext(ctx, binary, repo, name)
				if out, err := cmd.CombinedOutput(); err != nil {
					results <- fmt.Errorf("writer %s: %w\n%s", name, err, out)
					return
				}
				results <- nil
			}()
		}
		deadline := time.Now().Add(20 * time.Second)
		for _, name := range []string{"process1", "process2"} {
			for {
				if _, err := os.Stat(filepath.Join(repo, name+".ready")); err == nil {
					break
				}
				select {
				case err := <-results:
					return fmt.Errorf("writer exited while lock held: %v", err)
				case <-time.After(10 * time.Millisecond):
				}
				if time.Now().After(deadline) {
					return fmt.Errorf("timeout waiting for %s", name)
				}
			}
		}
		for _, name := range []string{"go1", "go2"} {
			go func() {
				for i := range 10 {
					_, err := store.Record(repo, jsjson.New("type", "note", "writer", name, "i", i), nil)
					if err != nil {
						results <- err
						return
					}
				}
				results <- nil
			}()
		}
		time.Sleep(50 * time.Millisecond)
		if _, err := os.Stat(path); !os.IsNotExist(err) {
			return fmt.Errorf("writer bypassed lock")
		}
		return nil
	})
	check(t, err)
	for range 4 {
		if err := <-results; err != nil {
			t.Error(err)
		}
	}
	result, err := store.Audit(repo, nil)
	check(t, err)
	if !result.OK || result.DroppedTail || len(result.Records) != 40 {
		t.Fatalf("mixed audit: %d records, %s", len(result.Records), result.Reason)
	}
	counts := map[string]int{}
	for _, v := range result.Records {
		o := v.(*jsjson.Object)
		name := o.String("writer")
		if o.Get("i") != float64(counts[name]) {
			t.Fatal("missing or duplicated write", name)
		}
		counts[name]++
	}
	for _, name := range []string{"process1", "process2", "go1", "go2"} {
		if counts[name] != 10 {
			t.Fatal("wrong writer count", name, counts[name])
		}
	}
	assertCanonicalLedger(t, repo, result.Records)
	// These ASCII notes also round-trip losslessly through encoding/json.
	data, err := os.ReadFile(path)
	check(t, err)
	var records []any
	for line := range bytes.Lines(data) {
		var record map[string]any
		check(t, json.Unmarshal(line, &record))
		records = append(records, record)
	}
	if chain := ledger.VerifyChain(records); !chain.OK {
		t.Fatalf("Go rejected line %d of the replayed chain: %s", chain.FirstBadSeq, chain.Reason)
	}
}
