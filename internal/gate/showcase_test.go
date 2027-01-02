package gate

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/loktrishal-05/proofmemory/internal/jsjson"
)

func TestShowcaseProofs(t *testing.T) {
	dir, git := submissionRepo(t)
	showcase := filepath.Join("..", "..", "showcase")
	source := os.DirFS(filepath.Join(showcase, "src"))
	if err := os.CopyFS(filepath.Join(dir, "showcase", "src"), source); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "package.json"), []byte(`{"type":"module"}`), 0644); err != nil {
		t.Fatal(err)
	}
	git("add", ".")
	git("commit", "-qm", "showcase base")
	base := git("rev-parse", "HEAD")
	for _, tc := range []struct {
		name, verdict, detail string
	}{
		{"style", "rejected", "did not execute"},
		{"contract", "verified", ""},
	} {
		patch, err := os.ReadFile(filepath.Join(showcase, "proofs", tc.name+".patch"))
		if err != nil {
			t.Fatal(err)
		}
		receipt, err := Submit(dir, jsjson.New(
			"ruleKey", "showcase."+tc.name, "claim", tc.name, "reason", "Showcase proof",
			"paths", []any{"showcase/src/api"}, "agent", "test", "baseSha", base, "patch", string(patch),
		))
		if err != nil {
			t.Fatal(err)
		}
		if receipt.String("verdict") != tc.verdict || !strings.Contains(receipt.String("detail"), tc.detail) {
			t.Errorf("%s: got %s: %s", tc.name, receipt.String("verdict"), receipt.String("detail"))
		}
	}
}
