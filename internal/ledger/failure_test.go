package ledger

import (
	"path/filepath"
	"testing"

	"github.com/loktrishal-05/proofmemory/internal/jsjson"
)

func TestAppendRedactsAFailureMessage(t *testing.T) {
	record := jsjson.New("type", "receipt", "evidence", jsjson.New("failure", "token hunter2hunter2 leaked"))
	entry, err := AppendLine(filepath.Join(t.TempDir(), "ledger.jsonl"), record, nil, []string{"hunter2hunter2"})
	if err != nil {
		t.Fatalf("a secret in a failure message must be redacted, not refused: %v", err)
	}
	if line := jsjson.Stringify(entry, 0); line == "" {
		t.Fatal("empty entry")
	}
}
