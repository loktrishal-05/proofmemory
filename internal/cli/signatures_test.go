package cli

import (
	"bytes"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/loktrishal-05/proofmemory/internal/jsjson"
	"github.com/loktrishal-05/proofmemory/internal/run"
	"github.com/loktrishal-05/proofmemory/internal/store"
)

func TestDetachedReceiptSignature(t *testing.T) {
	dir := t.TempDir()
	repo := filepath.Join(dir, "repo")
	if _, err := run.Git(dir, []string{"init", "-q", "repo"}, nil); err != nil {
		t.Fatal(err)
	}
	cli := func(success bool, args ...string) {
		t.Helper()
		var output bytes.Buffer
		code := RunInDir(repo, args, nil, &output, &output)
		if (code == 0) != success {
			t.Fatalf("%v exited %d: %s", args, code, output.String())
		}
	}
	read := func(path string) []byte {
		t.Helper()
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		return data
	}
	key := filepath.Join(dir, "private")
	pub := filepath.Join(dir, "public")
	cli(false, "keygen", "--key", filepath.Join(repo, "secret"), "--pub", pub)
	cli(true, "keygen", "--key", key, "--pub", pub)
	info, err := os.Stat(key)
	if err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS != "windows" && info.Mode().Perm() != 0600 {
		t.Fatal(info.Mode())
	}
	cli(false, "keygen", "--key", key, "--pub", pub)
	entry := jsjson.New("type", "receipt", "id", "PM-old", "verdict", "rejected")
	if _, err := store.Record(repo, entry, nil); err != nil {
		t.Fatal(err)
	}
	before := read(store.LedgerPath(repo))
	audit := []string{"audit", "--signatures", "--pub", pub}
	cli(false, audit...)
	cli(true, "sign", "PM-old", "--key", key)
	cli(true, audit...)
	if !bytes.Equal(before, read(store.LedgerPath(repo))) {
		t.Fatal("sign changed the ledger")
	}
	if err := os.WriteFile(signaturePath(repo), []byte(`{"PM-old":"AA=="}`), 0600); err != nil {
		t.Fatal(err)
	}
	cli(false, audit...)
	cli(true, "audit")
}
