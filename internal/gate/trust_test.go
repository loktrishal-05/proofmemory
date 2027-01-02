package gate

import (
	"crypto/ed25519"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/loktrishal-05/proofmemory/internal/jsjson"
	"github.com/loktrishal-05/proofmemory/internal/run"
	"github.com/loktrishal-05/proofmemory/internal/store"
)

func TestSavedProofRequiresTrustedSignature(t *testing.T) {
	repo := t.TempDir()
	for _, args := range [][]string{
		{"init", "--quiet"},
		{"-c", "user.name=Test", "-c", "user.email=test@example.org", "commit", "--quiet", "--allow-empty", "-m", "base"},
	} {
		if _, err := run.Git(repo, args, nil); err != nil {
			t.Fatal(err)
		}
	}
	public, private, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	pub := filepath.Join(t.TempDir(), "public.key")
	if err := os.WriteFile(pub, public, 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PROOFMEMORY_PUB", pub)
	const id = "PM-0000000000000001"
	_, err = store.Record(repo, jsjson.New("type", "receipt", "id", id, "verdict", "verified",
		"tests", []any{jsjson.New("path", "proof.test.cjs", "content", "require('node:test')('proof', () => {});")}), nil)
	if err != nil {
		t.Fatal(err)
	}
	receipt, err := store.FindReceipt(repo, id)
	if err != nil || receipt == nil {
		t.Fatalf("could not load receipt: %v", err)
	}
	// An unsigned proof must be rejected even before trying to create its checkout.
	result, err := RunProof(repo, "absent", receipt, ReplayNormally, nil)
	if err != nil || result.Outcome != "error" || !strings.Contains(result.Detail, "missing or invalid signature") {
		t.Fatalf("unsigned proof: %+v, %v", result, err)
	}
	signature, err := json.Marshal(map[string][]byte{id: ed25519.Sign(private, []byte(receipt.String("hash")))})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(store.SignaturePath(repo), signature, 0600); err != nil {
		t.Fatal(err)
	}
	result, err = RunProof(repo, "HEAD", receipt, ReplayNormally, nil)
	if err != nil || result.Outcome != "pass" {
		t.Fatalf("signed proof: %+v, %v", result, err)
	}
}
