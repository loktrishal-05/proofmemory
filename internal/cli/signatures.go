package cli

import (
	"crypto/ed25519"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"

	"github.com/loktrishal-05/proofmemory/internal/safepath"
	"github.com/loktrishal-05/proofmemory/internal/store"
)

func generateKeys(repo, key, pub string) error {
	key, err := filepath.Abs(key)
	if err != nil {
		return err
	}
	if err := safepath.Check(key); err != nil {
		return err
	}
	if err := safepath.Check(pub); err != nil {
		return err
	}
	if err := checkPrivateKeyLocation(repo, key); err != nil {
		return err
	}
	public, private, err := ed25519.GenerateKey(nil)
	if err != nil {
		return err
	}
	if err := writeNewKey(key, private); err != nil {
		return err
	}
	if err := writeNewKey(pub, public); err != nil {
		return errors.Join(err, os.Remove(key))
	}
	return nil
}

func checkPrivateKeyLocation(repo, key string) error {
	root, err := os.Stat(repo)
	if err != nil {
		return err
	}
	// Compare directory identities to catch case and short-name aliases.
	for dir := filepath.Dir(key); ; dir = filepath.Dir(dir) {
		info, err := os.Stat(dir)
		if err != nil {
			return err
		}
		if os.SameFile(root, info) {
			return errors.New("private key must be outside the repository")
		}
		if filepath.Dir(dir) == dir {
			break
		}
	}
	return nil
}

func writeNewKey(path string, data []byte) error {
	f, err := createKeyFile(path)
	if err != nil {
		return err
	}
	_, err = f.Write(data)
	if err := errors.Join(err, f.Close()); err != nil {
		return errors.Join(err, os.Remove(path))
	}
	return nil
}

func signReceipt(repo, id, key string) error {
	key, err := filepath.Abs(key)
	if err != nil {
		return err
	}
	if err := checkPrivateKeyLocation(repo, key); err != nil {
		return err
	}
	f, err := safepath.Open(key, os.O_RDONLY)
	if err != nil {
		return err
	}
	defer f.Close()
	if runtime.GOOS != "windows" {
		info, err := f.Stat()
		if err != nil {
			return err
		}
		if info.Mode().Perm()&0077 != 0 {
			return errors.New("private key must be accessible only by its owner")
		}
	}
	private, err := io.ReadAll(f)
	if err != nil {
		return err
	}
	if len(private) != ed25519.PrivateKeySize {
		return errors.New("invalid Ed25519 private key")
	}
	if !ed25519.NewKeyFromSeed(private[:ed25519.SeedSize]).Equal(ed25519.PrivateKey(private)) {
		return errors.New("invalid Ed25519 private key")
	}
	path := store.SignaturePath(repo)
	return store.WithFileLock(path, func() error {
		found := store.History{}
		result, err := store.Audit(repo, found)
		if err != nil {
			return err
		}
		if !result.OK {
			return errors.New(result.Reason)
		}
		if found[id] == nil {
			return fmt.Errorf("unknown receipt %s", id)
		}
		signatures, err := store.ReadSignatures(path)
		if errors.Is(err, os.ErrNotExist) {
			signatures = make(map[string][]byte)
		} else if err != nil {
			return err
		}
		hash := found[id].Receipt.String("hash")
		signatures[id] = ed25519.Sign(private, []byte(hash))
		if shareHash := found[id].ShareHash; shareHash != "" {
			signatures[store.ShareSignatureKey(shareHash)] = ed25519.Sign(private, []byte(shareHash))
		}
		temp, err := os.CreateTemp(filepath.Dir(path), "signatures-*")
		if err != nil {
			return err
		}
		defer os.Remove(temp.Name())
		err = json.NewEncoder(temp).Encode(signatures)
		if err := errors.Join(err, temp.Close()); err != nil {
			return err
		}
		return os.Rename(temp.Name(), path)
	})
}
