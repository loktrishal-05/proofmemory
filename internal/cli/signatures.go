package cli

import (
	"crypto/ed25519"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"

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

func signaturePath(repo string) string {
	return filepath.Join(repo, ".proofmemory", "signatures.json")
}

func readSignatures(path string) (map[string][]byte, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var signatures map[string][]byte
	if json.Unmarshal(data, &signatures) != nil || signatures == nil {
		return nil, errors.New("invalid signature file")
	}
	return signatures, nil
}

func signReceipt(repo, id, key string) error {
	private, err := os.ReadFile(key)
	if err != nil {
		return err
	}
	if len(private) != ed25519.PrivateKeySize {
		return errors.New("invalid Ed25519 private key")
	}
	if !ed25519.NewKeyFromSeed(private[:ed25519.SeedSize]).Equal(ed25519.PrivateKey(private)) {
		return errors.New("invalid Ed25519 private key")
	}
	path := signaturePath(repo)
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
		signatures, err := readSignatures(path)
		if errors.Is(err, os.ErrNotExist) {
			signatures = make(map[string][]byte)
		} else if err != nil {
			return err
		}
		hash := found[id].Receipt.String("hash")
		signatures[id] = ed25519.Sign(private, []byte(hash))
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

func verifySignatures(repo string, found store.History, pub string) error {
	public, err := os.ReadFile(pub)
	if err != nil {
		return err
	}
	if len(public) != ed25519.PublicKeySize {
		return errors.New("invalid Ed25519 public key")
	}
	path := signaturePath(repo)
	if err := safepath.Check(path); err != nil {
		return err
	}
	signatures, err := readSignatures(path)
	if err != nil {
		return err
	}
	for id, state := range found {
		if !ed25519.Verify(public, []byte(state.Receipt.String("hash")), signatures[id]) {
			return fmt.Errorf("missing or invalid signature for %s", id)
		}
	}
	if len(signatures) != len(found) {
		return errors.New("signature for unknown receipt")
	}
	return nil
}
