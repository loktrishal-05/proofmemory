package gate

import (
	"os"
	"path/filepath"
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
	for _, name := range []string{"style", "contract"} {
		patch, err := os.ReadFile(filepath.Join(showcase, "proofs", name+".patch"))
		if err != nil {
			t.Fatal(err)
		}
		receipt, err := Submit(dir, jsjson.New(
			"ruleKey", "showcase."+name, "claim", name, "reason", "Showcase proof",
			"paths", []any{"showcase/src/api"}, "agent", "test", "baseSha", base, "patch", string(patch),
		))
		if err != nil {
			t.Fatal(err)
		}
		if receipt.String("verdict") != "verified" {
			t.Errorf("%s: %s", name, receipt.String("detail"))
		}
	}
}
