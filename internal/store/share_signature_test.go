package store

import (
	"crypto/ed25519"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/loktrishal-05/proofmemory/internal/jsjson"
)

func TestTrustedKeyIgnoresAnUnsignedShareButHonoursRevocation(t *testing.T) {
	repo, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	public, private, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	pub := filepath.Join(repo, "public.key")
	if err := os.WriteFile(pub, public, 0600); err != nil {
		t.Fatal(err)
	}
	const id = "PM-0000000000000001"
	record := func(entry *jsjson.Object) {
		if _, err := Record(repo, entry, nil); err != nil {
			t.Fatal(err)
		}
	}
	status := func() *State {
		found, err := Receipts(repo)
		if err != nil || found[id] == nil {
			t.Fatalf("receipt not loaded: %v", err)
		}
		return found[id]
	}
	record(jsjson.New("type", "receipt", "id", id, "verdict", "verified"))
	record(jsjson.New("type", "shared", "receiptId", id))
	shareHash := status().ShareHash

	t.Setenv("PROOFMEMORY_PUB", pub)
	if got := status().Status; got != "verified" {
		t.Fatalf("unsigned share counted: %s", got)
	}
	signatures, err := json.Marshal(map[string][]byte{ShareSignatureKey(shareHash): ed25519.Sign(private, []byte(shareHash))})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(SignaturePath(repo), signatures, 0600); err != nil {
		t.Fatal(err)
	}
	if got := status().Status; got != "shared" {
		t.Fatalf("signed share ignored: %s", got)
	}
	record(jsjson.New("type", "revoked", "receiptId", id))
	if got := status().Status; got != "revoked" {
		t.Fatalf("unsigned revocation ignored: %s", got)
	}
}
