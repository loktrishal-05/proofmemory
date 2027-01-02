package ledger

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/loktrishal-05/proofmemory/internal/jsjson"
)

func TestAppendRejectsRedactionOfEventFields(t *testing.T) {
	for _, fixture := range []struct {
		secret string
		record *jsjson.Object
	}{
		{"revoked", jsjson.New("type", "revoked", "receiptId", "PM-fixture")},
		{"PM-fixture", jsjson.New("type", "revoked", "receiptId", "PM-fixture")},
		{"B-fixture", jsjson.New("kind", "close", "id", "B-close", "text", "B-fixture")},
	} {
		t.Run(fixture.secret, func(t *testing.T) {
			t.Setenv("FIXTURE_API_KEY", fixture.secret)
			path := filepath.Join(t.TempDir(), "ledger.jsonl")
			if _, err := AppendLine(path, fixture.record, nil, nil); err == nil {
				t.Fatal("appended an event whose meaning changed")
			}
			if _, err := os.Stat(path); !os.IsNotExist(err) {
				t.Fatalf("ledger was touched: %v", err)
			}
		})
	}
}

func TestLedgerInputLimit(t *testing.T) {
	path := filepath.Join(t.TempDir(), "ledger.jsonl")
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	err = f.Truncate((64 << 20) + 1)
	closeErr := f.Close()
	if err != nil || closeErr != nil {
		t.Fatalf("prepare ledger: %v, %v", err, closeErr)
	}
	if _, err := LoadLines(path); err == nil || !strings.Contains(err.Error(), "exceeds 64 MiB") {
		t.Fatalf("expected ledger size error, got %v", err)
	}
}
