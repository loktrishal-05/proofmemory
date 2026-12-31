package parity

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/loktrishal-05/proofmemory/internal/jsjson"
	"github.com/loktrishal-05/proofmemory/internal/ledger"
	"github.com/loktrishal-05/proofmemory/internal/security"
	"github.com/loktrishal-05/proofmemory/internal/store"
)

// Inputs containing lone surrogates are JSON source strings inside the
// envelope, so encoding/json never decodes their UTF-16 escapes.
type vector struct {
	Kind, Input, Canonical, Pretty, Expected string
	Mode, Bits, Run, Effect, ID, Reason      string
	Env, Secrets                             []string
	Value                                    float64
	OK, Dropped                              bool
	BadSeq                                   int
}

func check(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func parse(t *testing.T, s string) any {
	t.Helper()
	v, err := jsjson.Parse(s)
	check(t, err)
	return v
}

func clearEnvironmentSecrets(t *testing.T) {
	t.Helper()
	for _, item := range os.Environ() {
		if len(security.EnvironmentSecrets([]string{item})) != 0 {
			key, _, _ := strings.Cut(item, "=")
			t.Setenv(key, "")
		}
	}
}

func TestReferenceVectors(t *testing.T) {
	clearEnvironmentSecrets(t)
	fixture, err := os.ReadFile("vectors.jsonl")
	check(t, err)
	reference, err := exec.Command("node", "generate.mjs", "--stdout").Output()
	check(t, err)
	if !bytes.Equal(fixture, reference) {
		t.Fatal("vectors.jsonl differs from the TypeScript reference, run node test/parity/generate.mjs and review the diff")
	}
	scan := bufio.NewScanner(bytes.NewReader(reference))
	repo := t.TempDir()
	path := store.LedgerPath(repo)
	check(t, os.MkdirAll(filepath.Dir(path), 0755))
	chain := filepath.Join(repo, "chain.jsonl")
	var wantLines strings.Builder
	count := 0
	for scan.Scan() {
		count++
		var v vector
		check(t, json.Unmarshal(scan.Bytes(), &v))
		equal := func(got, want string) {
			t.Helper()
			if got != want {
				t.Errorf("line %d (%s) got %q, want %q", count, v.Kind, got, want)
			}
		}
		switch v.Kind {
		case "json":
			value := parse(t, v.Input)
			equal(jsjson.CanonicalJSON(value), v.Canonical)
			equal(jsjson.Stringify(value, 2), v.Pretty)
		case "undefined":
			value := jsjson.New("z", jsjson.Undefined, "a", []any{jsjson.Undefined, jsjson.New("x", jsjson.Undefined)}, "b", nil)
			equal(jsjson.CanonicalJSON(value), v.Canonical)
			equal(jsjson.Stringify(value, 12), v.Pretty)
		case "number":
			bits, err := strconv.ParseUint(v.Bits, 16, 64)
			check(t, err)
			equal(jsjson.Stringify(math.Float64frombits(bits), 0), v.Expected)
			equal(jsjson.Stringify(parse(t, v.Expected), 0), v.Expected)
		case "keys":
			args := parse(t, v.Input).([]any)
			equal(ledger.RunKey("a", "test", args[0], args[1]), v.Run)
			hostile := parse(t, `"💡\ud800!\udfff <>&\u2028\u2029\u0000\t\\/\""`).(string)
			equal(ledger.EffectKey("x", hostile, "y"), v.Effect)
		case "entropy":
			bits := security.Entropy(parse(t, v.Input).(string))
			if math.IsNaN(bits) || math.Abs(bits-v.Value) > 1e-14 {
				t.Errorf("line %d entropy %g, want %g", count, bits, v.Value)
			}
		case "env":
			equal(jsjson.Stringify(security.EnvironmentSecrets(v.Env), 0), v.Expected)
		case "redact":
			opts := security.Options{Secrets: v.Secrets, Legacy: v.Mode == "legacy", ProvidersOnly: v.Mode == "providersOnly"}
			got, err := security.Redact(parse(t, v.Input), opts)
			check(t, err)
			equal(jsjson.Stringify(got, 0), v.Expected)
		case "redactError":
			_, err := security.Redact("synthetic", security.Options{Secrets: []string{parse(t, v.Input).(string)}})
			if !errors.Is(err, security.ErrMalformedURI) {
				t.Fatalf("redact with malformed URI: %v", err)
			}
			equal(err.Error(), v.Expected)
		case "redactedJson":
			got, err := ledger.RedactedJSON(parse(t, v.Input), 2, v.Secrets)
			check(t, err)
			equal(got, v.Expected)
		case "diagnostic":
			got := ledger.Diagnostic(parse(t, v.Input))
			equal(jsjson.Stringify(got, 0), v.Expected)
		case "receipt":
			receipt := parse(t, v.Input).(*jsjson.Object)
			equal(store.ReceiptID(receipt), v.ID)
			equal(store.CheckReceipt(receipt), v.Reason)
			// Decode just the evidence with encoding/json so the receipt's
			// unpaired surrogates in identity fields stay intact.
			var native struct {
				Evidence map[string][]map[string]any
			}
			check(t, json.Unmarshal([]byte(v.Input), &native))
			if native.Evidence != nil {
				receipt.Set("evidence", native.Evidence)
				equal(store.CheckReceipt(receipt), v.Reason)
			}
		case "line":
			_, err := ledger.AppendLine(chain, parse(t, v.Input), nil, v.Secrets)
			check(t, err)
			wantLines.WriteString(v.Expected)
			data, err := os.ReadFile(chain)
			check(t, err)
			equal(string(data), wantLines.String())
		case "tail":
			check(t, os.WriteFile(path, []byte(v.Input), 0600))
			result, err := store.Audit(repo, nil)
			check(t, err)
			equal(result.Reason, v.Reason)
			if result.OK != v.OK || result.DroppedTail != v.Dropped {
				t.Errorf("line %d unexpected tail result %+v", count, result)
			}
		case "history":
			check(t, os.WriteFile(path, nil, 0600))
			for _, entry := range parse(t, v.Input).([]any) {
				_, err := store.Record(repo, entry, nil)
				check(t, err)
			}
			found := store.History{}
			result, err := store.Audit(repo, found)
			check(t, err)
			equal(result.Reason, v.Reason)
			if result.OK != v.OK || result.FirstBadSeq != v.BadSeq {
				t.Errorf("line %d unexpected history result %+v", count, result)
			}
			equal(historyJSON(found), v.Canonical)
			replayed, err := store.Receipts(repo)
			check(t, err)
			equal(historyJSON(replayed), v.Expected)
		default:
			t.Fatalf("unknown vector kind %q", v.Kind)
		}
	}
	check(t, scan.Err())
	t.Logf("checked %d TypeScript vectors", count)
}

func historyJSON(found store.History) string {
	out := jsjson.New()
	for id, state := range found {
		entry := jsjson.New("status", state.Status)
		if state.ConfirmedBy != "" {
			entry.Set("confirmedBy", state.ConfirmedBy)
		}
		if state.Successor != "" {
			entry.Set("successor", state.Successor)
		}
		out.Set(id, entry)
	}
	return jsjson.CanonicalJSON(out)
}

func TestProjectLedgerReadOnly(t *testing.T) {
	repo := filepath.Join("..", "..")
	before, err := os.ReadFile(store.LedgerPath(repo))
	check(t, err)
	found := store.History{}
	result, err := store.Audit(repo, found)
	check(t, err)
	if !result.OK || result.DroppedTail || len(found) == 0 {
		t.Fatalf("audit failed at %d: %s", result.FirstBadSeq, result.Reason)
	}
	var replay strings.Builder
	for _, v := range result.Records {
		replay.WriteString(jsjson.CanonicalJSON(v))
		replay.WriteByte('\n')
	}
	if replay.String() != string(before) {
		t.Fatal("canonical replay changed project ledger bytes")
	}
	t.Logf("verified %d records, %d receipts, %d bytes", len(result.Records), len(found), len(before))
}
