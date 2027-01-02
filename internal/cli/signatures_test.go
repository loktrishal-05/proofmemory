package cli

import (
	"bytes"
	"crypto/ed25519"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"syscall"
	"testing"

	"github.com/loktrishal-05/proofmemory/internal/jsjson"
	"github.com/loktrishal-05/proofmemory/internal/run"
	"github.com/loktrishal-05/proofmemory/internal/safepath"
	"github.com/loktrishal-05/proofmemory/internal/store"
)

var testLinks = []struct {
	name   string
	create func(string, string) error
	want   error
}{
	{"symlink", os.Symlink, safepath.ErrSymlink},
	{"hard link", os.Link, safepath.ErrHardLink},
}

func linkFile(t *testing.T, create func(string, string) error, target, link string) {
	t.Helper()
	if err := create(target, link); err != nil {
		if runtime.GOOS == "windows" && errors.Is(err, syscall.Errno(1314)) {
			t.Skipf("symlink privilege unavailable: %v", err)
		}
		t.Fatal(err)
	}
}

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
	if err := os.WriteFile(store.SignaturePath(repo), []byte(`{"PM-old":"AA=="}`), 0600); err != nil {
		t.Fatal(err)
	}
	cli(false, audit...)
	cli(true, "audit")
}

func TestSignatureInputsRejectLinks(t *testing.T) {
	repo := newReportRepo(t)
	dir := t.TempDir()
	key, pub := filepath.Join(dir, "private"), filepath.Join(dir, "public")
	public, private, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	for path, data := range map[string][]byte{key: private, pub: public} {
		if err := os.WriteFile(path, data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	const id = "PM-link-test"
	if _, err := store.Record(repo, jsjson.New("type", "receipt", "id", id, "verdict", "rejected"), nil); err != nil {
		t.Fatal(err)
	}
	if err := signReceipt(repo, id, key); err != nil {
		t.Fatal(err)
	}
	found := store.History{}
	if result, err := store.Audit(repo, found); err != nil || !result.OK {
		t.Fatalf("audit: %+v, %v", result, err)
	}
	for _, input := range []struct {
		name, path string
		read       func(string) error
	}{
		{"private key", key, func(path string) error { return signReceipt(repo, id, path) }},
		{"public key", pub, func(path string) error { return store.VerifySignatures(repo, found, path) }},
		{"signatures", store.SignaturePath(repo), func(path string) error {
			_, err := store.ReadSignatures(path)
			return err
		}},
	} {
		for _, link := range testLinks {
			t.Run(input.name+"/"+link.name, func(t *testing.T) {
				path := filepath.Join(t.TempDir(), "linked")
				linkFile(t, link.create, input.path, path)
				if err := input.read(path); !errors.Is(err, link.want) {
					t.Fatalf("got %v, want %v", err, link.want)
				}
			})
		}
	}
}

func TestSigningEnforcesPrivateKeyPolicy(t *testing.T) {
	repo := newReportRepo(t)
	dir := t.TempDir()
	key := filepath.Join(dir, "private")
	if err := generateKeys(repo, key, filepath.Join(dir, "public")); err != nil {
		t.Fatal(err)
	}
	const id = "PM-key-policy"
	if _, err := store.Record(repo, jsjson.New("type", "receipt", "id", id, "verdict", "rejected"), nil); err != nil {
		t.Fatal(err)
	}
	t.Run("inside checkout", func(t *testing.T) {
		inside := filepath.Join(repo, "private")
		if err := os.Rename(key, inside); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err := os.Rename(inside, key); err != nil {
				t.Error(err)
			}
		})
		if err := signReceipt(repo, id, inside); err == nil {
			t.Fatal("signed with a key inside the checkout")
		}
	})
	t.Run("permissive mode", func(t *testing.T) {
		if runtime.GOOS == "windows" {
			t.Skip("requires Unix file permissions")
		}
		if err := os.Chmod(key, 0640); err != nil {
			t.Fatal(err)
		}
		if err := signReceipt(repo, id, key); err == nil {
			t.Fatal("signed with a group-readable key")
		}
	})
}

func TestKeygenRejectsLinkedPublicKeyParent(t *testing.T) {
	repo := newReportRepo(t)
	dir, target := t.TempDir(), t.TempDir()
	link := filepath.Join(dir, "linked")
	linkFile(t, os.Symlink, target, link)
	key := filepath.Join(dir, "private")
	if err := generateKeys(repo, key, filepath.Join(link, "public")); !errors.Is(err, safepath.ErrSymlink) {
		t.Errorf("keygen with linked public-key parent: %v", err)
	}
	for _, path := range []string{key, filepath.Join(target, "public")} {
		if _, err := os.Lstat(path); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("expected %s to be absent: %v", path, err)
		}
	}
}
