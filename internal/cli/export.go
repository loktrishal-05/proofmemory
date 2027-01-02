package cli

import (
	"errors"
	"io"
	"os"
	"path/filepath"

	"github.com/loktrishal-05/proofmemory/internal/jsjson"
	"github.com/loktrishal-05/proofmemory/internal/ledger"
	"github.com/loktrishal-05/proofmemory/internal/safepath"
	"github.com/loktrishal-05/proofmemory/internal/store"
)

func exportReceipts(repo, path string) error {
	secrets, err := repoEnvSecrets(repo)
	if err != nil {
		return err
	}
	states, err := store.ReceiptsOrdered(repo)
	if err != nil {
		return err
	}
	receipts := make([]any, len(states))
	for i, state := range states {
		receipts[i] = formatReceiptState(state)
	}
	data, err := ledger.RedactedJSON(jsjson.New("receipts", receipts), 2, secrets)
	if err != nil {
		return err
	}
	return writeNewReport(path, data+"\n")
}

func fromDir(dir, path string) string {
	if filepath.IsAbs(path) {
		return filepath.Clean(path)
	}
	return filepath.Join(dir, path)
}

func writeNewReport(path, data string) error {
	f, err := safepath.Open(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL)
	if err != nil {
		return err
	}
	_, writeErr := io.WriteString(f, data)
	if err := errors.Join(writeErr, f.Close()); err != nil {
		// A partial report would block the retry, since the file must be new.
		return errors.Join(err, os.Remove(path))
	}
	return nil
}
