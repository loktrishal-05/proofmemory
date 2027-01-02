package store

import (
	"crypto/ed25519"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/loktrishal-05/proofmemory/internal/jsjson"
	"github.com/loktrishal-05/proofmemory/internal/safepath"
)

func SignaturePath(repo string) string {
	return filepath.Join(repo, ".proofmemory", "signatures.json")
}

func ReadSignatures(path string) (map[string][]byte, error) {
	f, err := safepath.Open(path, os.O_RDONLY)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	data, err := io.ReadAll(f)
	if err != nil {
		return nil, err
	}
	var signatures map[string][]byte
	if json.Unmarshal(data, &signatures) != nil || signatures == nil {
		return nil, errors.New("invalid signature file")
	}
	return signatures, nil
}

func readPublicKey(pub string) (ed25519.PublicKey, error) {
	f, err := safepath.Open(pub, os.O_RDONLY)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	public, err := io.ReadAll(io.LimitReader(f, ed25519.PublicKeySize+1))
	if err != nil {
		return nil, err
	}
	if len(public) != ed25519.PublicKeySize {
		return nil, errors.New("invalid Ed25519 public key")
	}
	return public, nil
}

func verifyReceiptSignature(public ed25519.PublicKey, signatures map[string][]byte, receipt *jsjson.Object) error {
	id := receipt.String("id")
	if !ed25519.Verify(public, []byte(receipt.String("hash")), signatures[id]) {
		return fmt.Errorf("missing or invalid signature for %s", id)
	}
	return nil
}

// VerifyReceiptSignature checks a receipt already loaded from the verified chain.
func VerifyReceiptSignature(repo, pub string, receipt *jsjson.Object) error {
	public, err := readPublicKey(pub)
	if err != nil {
		return fmt.Errorf("could not read trusted public key: %w", err)
	}
	signatures, err := ReadSignatures(SignaturePath(repo))
	if errors.Is(err, os.ErrNotExist) {
		return verifyReceiptSignature(public, nil, receipt)
	}
	if err != nil {
		return fmt.Errorf("could not read receipt signatures: %w", err)
	}
	return verifyReceiptSignature(public, signatures, receipt)
}

func VerifySignatures(repo string, found History, pub string) error {
	public, err := readPublicKey(pub)
	if err != nil {
		return err
	}
	signatures, err := ReadSignatures(SignaturePath(repo))
	if err != nil {
		return err
	}
	for _, state := range found {
		if err := verifyReceiptSignature(public, signatures, state.Receipt); err != nil {
			return err
		}
	}
	if len(signatures) != len(found) {
		return errors.New("signature for unknown receipt")
	}
	return nil
}
