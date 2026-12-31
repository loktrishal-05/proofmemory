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

func node(repo, command, arg string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "node", "bridge.mjs", repo, command, arg)
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("node %s: %w\n%s", command, err, out)
	}
	return nil
}

func TestCrossLanguageReceipts(t *testing.T) {
	clearEnvironmentSecrets(t)
	const source = `{"type":"receipt","ruleKey":"rule","claim":"\ud800💡<>&\u2029","reason":"why","paths":["b","a"],"baseSha":"cafebabe","patchHash":"ab","policy":1,"verdict":"verified","evidence":{"withoutChange":[{"seed":1,"outcome":"fail"},{"seed":2,"outcome":"fail"},{"seed":3,"outcome":"fail"}],"withChange":[{"seed":1,"outcome":"pass"},{"seed":2,"outcome":"pass"},{"seed":3,"outcome":"pass"}]},"secret":"dummy","other":{"10":0,"2":1,"🦋":1e-7,"￿":1e21}}`
	goRepo, tsRepo := t.TempDir(), t.TempDir()
	item := parse(t, source).(*jsjson.Object)
	id := store.ReceiptID(item)
	item.Set("id", id)
	_, err := store.Record(goRepo, item, nil)
	check(t, err)
	check(t, node(goRepo, "verify", "1"))

	check(t, os.WriteFile(filepath.Join(tsRepo, "input.json"), []byte(source), 0600))
	check(t, node(tsRepo, "receipt", ""))
	found := store.History{}
	result, err := store.Audit(tsRepo, found)
	check(t, err)
	if !result.OK || result.DroppedTail || found[id] == nil || found[id].Status != "verified" {
		t.Fatalf("Go could not verify TypeScript receipt: %s", result.Reason)
	}
	a, err := os.ReadFile(store.LedgerPath(goRepo))
	check(t, err)
	b, err := os.ReadFile(store.LedgerPath(tsRepo))
	check(t, err)
	if !bytes.Equal(a, b) || bytes.Contains(a, []byte("dummy")) {
		t.Fatal("different ledger bytes or failed secret redaction")
	}
	t.Logf("both writers produced identical %d-byte receipt %s", len(a), id)
}

func TestRedactGoContainers(t *testing.T) {
	clearEnvironmentSecrets(t)
	repo := t.TempDir()
	var decoded any
	check(t, json.Unmarshal([]byte(`{"password":"dummy","nested":[{"token":"dummy"}]}`), &decoded))
	input := []any{decoded, []string{"password=dummy"}, map[string]string{"cookie": "dummy"}}
	check(t, os.WriteFile(filepath.Join(repo, "input.json"), []byte(jsjson.Stringify(input, 0)), 0600))
	check(t, node(repo, "redact", ""))
	want, err := os.ReadFile(filepath.Join(repo, "expected.json"))
	check(t, err)
	got, err := security.Redact(input, security.Options{Secrets: []string{}})
	check(t, err)
	if jsjson.CanonicalJSON(got) != string(want) {
		t.Errorf("got %s, TypeScript produced %s", jsjson.CanonicalJSON(got), want)
	}
	message, err := os.ReadFile(filepath.Join(repo, "diagnostic.txt"))
	check(t, err)
	if got := ledger.Diagnostic(input); got != string(message) {
		t.Errorf("diagnostic got %q, TypeScript produced %q", got, message)
	}
}

func TestMixedWriters(t *testing.T) {
	clearEnvironmentSecrets(t)
	repo := t.TempDir()
	path := store.LedgerPath(repo)
	results := make(chan error, 4)
	// Hold the same lock the TypeScript processes will contend for, so
	// startup time cannot let one implementation finish before the other.
	err := store.WithFileLock(path, func() error {
		for _, name := range []string{"ts1", "ts2"} {
			go func() { results <- node(repo, "race", name) }()
		}
		deadline := time.Now().Add(20 * time.Second)
		for _, name := range []string{"ts1", "ts2"} {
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
	for _, name := range []string{"ts1", "ts2", "go1", "go2"} {
		if counts[name] != 10 {
			t.Fatal("wrong writer count", name, counts[name])
		}
	}
	check(t, node(repo, "verify", "40"))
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
		t.Fatalf("TypeScript verified the chain, Go rejected line %d: %s", chain.FirstBadSeq, chain.Reason)
	}
	t.Log("both readers verified all 40 writes from two Node and two Go writers")
}
