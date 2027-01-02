package store

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestFileLockRefreshesWhileWriting(t *testing.T) {
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "ledger")
	name := path + ".lock"
	err = WithFileLock(path, func() error {
		before, err := os.Stat(name)
		if err != nil {
			return err
		}
		deadline := time.Now().Add(8 * time.Second)
		for time.Now().Before(deadline) {
			time.Sleep(50 * time.Millisecond)
			after, err := os.Stat(name)
			if err != nil {
				return err
			}
			if after.ModTime().After(before.ModTime()) {
				return nil
			}
		}
		return errors.New("lock modification time did not advance")
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(name); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("lock still present: %v", err)
	}
}
