package parity

import (
	"bytes"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/loktrishal-05/proofmemory/internal/jsjson"
	"github.com/loktrishal-05/proofmemory/internal/ledger"
	"github.com/loktrishal-05/proofmemory/internal/safepath"
	"github.com/loktrishal-05/proofmemory/internal/store"
)

func appendBytes(t *testing.T, path string, data []byte) {
	t.Helper()
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_APPEND, 0)
	check(t, err)
	_, err = f.Write(data)
	closeErr := f.Close()
	check(t, err)
	check(t, closeErr)
}

// Exercise Go's repair writer and read the frozen output of TypeScript's repair writer.
func TestCrossLanguageTornWriteRecovery(t *testing.T) {
	clearEnvironmentSecrets(t)
	for _, writer := range []string{"Go", "TypeScript"} {
		t.Run(writer, func(t *testing.T) {
			repo := t.TempDir()
			path := store.LedgerPath(repo)
			_, err := store.Record(repo, jsjson.New("type", "note", "value", "猫"), nil)
			check(t, err)
			prefix, err := os.ReadFile(path)
			check(t, err)
			// A crash split a UTF-8 character inside the final JSON string.
			torn := append([]byte(`{"type":"note","value":"`), 0xf0, 0x9f, 0x90)
			appendBytes(t, path, torn)
			audit, err := store.Audit(repo, nil)
			check(t, err)
			if !audit.OK || !audit.DroppedTail || len(audit.Records) != 1 {
				t.Fatalf("torn write audit: %+v", audit)
			}
			before, err := os.ReadFile(path)
			check(t, err)
			if !bytes.Equal(before, append(bytes.Clone(prefix), torn...)) {
				t.Fatal("audit modified the ledger")
			}

			if writer == "Go" {
				_, err := store.Record(repo, jsjson.New("type", "note", "writer", "repair"), nil)
				check(t, err)
			} else {
				check(t, os.WriteFile(path, []byte(recordedText(t, "repaired")), 0600))
			}
			after, err := os.ReadFile(path)
			check(t, err)
			if writer == "Go" {
				compareRecordedText(t, string(after), readRecording(t, "TestCrossLanguageTornWriteRecovery/TypeScript", "repaired", 1))
			}
			if !bytes.HasPrefix(after, prefix) || bytes.Contains(after, torn) {
				t.Fatal("recovery failed to preserve the valid prefix and remove the torn bytes")
			}
			audit, err = store.Audit(repo, nil)
			check(t, err)
			if !audit.OK || audit.DroppedTail || len(audit.Records) != 2 {
				t.Fatalf("repaired ledger audit: %+v", audit)
			}
			assertCanonicalLedger(t, repo, audit.Records)
		})
	}
}

func TestLedgerPreservesCompleteTailAndDetectsTampering(t *testing.T) {
	repo := t.TempDir()
	path := store.LedgerPath(repo)
	item := jsjson.New("type", "note", "value", "synthetic")
	_, err := ledger.AppendLine(path, item, nil, nil)
	check(t, err)
	before, err := os.ReadFile(path)
	check(t, err)
	changed := bytes.Replace(before, []byte("synthetic"), []byte("different"), 1)
	if bytes.Equal(before, changed) || len(before) != len(changed) {
		t.Fatal("fixture did not replace bytes at the same length")
	}
	check(t, os.WriteFile(path, changed, 0600))
	_, err = ledger.AppendLine(path, item, nil, nil)
	if err == nil || !strings.Contains(err.Error(), "cached tail mismatch") {
		t.Fatalf("append after changing cached bytes: %v", err)
	}
	withoutNewline := before[:len(before)-1]
	check(t, os.WriteFile(path, withoutNewline, 0600))
	_, err = store.Record(repo, item, nil)
	if err == nil || !strings.Contains(err.Error(), "Complete ledger record missing its final newline") {
		t.Fatalf("append after complete unterminated record: %v", err)
	}
	after, err := os.ReadFile(path)
	check(t, err)
	if !bytes.Equal(after, withoutNewline) {
		t.Fatal("append discarded a complete record")
	}
}

func TestFileLockReclaimsStaleLockAndReleasesOnError(t *testing.T) {
	path := store.LedgerPath(t.TempDir())
	check(t, os.MkdirAll(filepath.Dir(path), 0755))
	lock := path + ".lock"
	check(t, os.WriteFile(lock, []byte("123"), 0600))
	old := time.Now().Add(-time.Minute)
	check(t, os.Chtimes(lock, old, old))

	callbackErr := errors.New("synthetic callback failure")
	err := store.WithFileLock(path, func() error {
		pid, err := os.ReadFile(lock)
		check(t, err)
		if string(pid) == "123" {
			t.Fatal("lock retained the stale owner")
		}
		return callbackErr
	})
	if !errors.Is(err, callbackErr) {
		t.Fatalf("lock callback error: %v", err)
	}
	if _, err := os.Lstat(lock); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("lock remains after failed callback: %v", err)
	}
}

func TestLockPreservesDirectory(t *testing.T) {
	for _, phase := range []string{"stale", "release"} {
		t.Run(phase, func(t *testing.T) {
			path := store.LedgerPath(t.TempDir())
			lock := path + ".lock"
			if phase == "stale" {
				check(t, os.MkdirAll(lock, 0755))
				old := time.Now().Add(-time.Minute)
				check(t, os.Chtimes(lock, old, old))
			}
			entered := false
			err := store.WithFileLock(path, func() error {
				entered = true
				check(t, os.Remove(lock))
				return os.Mkdir(lock, 0755)
			})
			info, statErr := os.Stat(lock)
			if err == nil || entered != (phase == "release") || statErr != nil || !info.IsDir() {
				t.Fatalf("lock directory: entered=%t err=%v stat=%v", entered, err, statErr)
			}
		})
	}
}

func TestSafePathContainment(t *testing.T) {
	parent := t.TempDir()
	base := filepath.Join(parent, "base")
	check(t, os.Mkdir(base, 0755))
	inside := filepath.Join(base, "dir", "file")
	valid := []string{".", "dir/file", inside}
	if runtime.GOOS == "windows" {
		valid = append(valid, filepath.VolumeName(base)+`dir\file`)
		valid = append(valid, strings.TrimPrefix(inside, filepath.VolumeName(base)))
	}
	for _, input := range valid {
		want := inside
		if input == "." {
			want = base
		}
		got, err := safepath.SafePath(base, input)
		if err != nil || got != want {
			t.Errorf("safe path %q: got %q, %v, want %q", input, got, err, want)
		}
	}
	invalid := []string{"\ufeff\u00a0", "a\x00b", "../outside", `a\..\b`, "..hidden", filepath.Join(parent, "base-other", "a")}
	if runtime.GOOS == "windows" {
		invalid = append(invalid, filepath.Join(parent, "BASE", "a"), "NUL")
	}
	for _, input := range invalid {
		if got, err := safepath.SafePath(base, input); err == nil {
			t.Errorf("accepted unsafe path %q as %q", input, got)
		}
	}
}

func TestLedgerRefusesLinks(t *testing.T) {
	entry := jsjson.New("type", "note")
	t.Run("hard-linked ledger and lock", func(t *testing.T) {
		repo := t.TempDir()
		path := store.LedgerPath(repo)
		check(t, os.MkdirAll(filepath.Dir(path), 0755))
		const data = `{"untouched":true`
		target := filepath.Join(repo, "target")
		check(t, os.WriteFile(target, []byte(data), 0600))
		check(t, os.Link(target, path))
		_, auditErr := store.Audit(repo, nil)
		_, recordErr := store.Record(repo, entry, nil)
		_, recoverErr := ledger.RecoverLedger(path)
		for _, err := range []error{auditErr, recordErr, recoverErr} {
			if !errors.Is(err, safepath.ErrHardLink) {
				t.Fatalf("ledger hard link: %v", err)
			}
		}
		check(t, os.Remove(path))
		check(t, os.Link(target, path+".lock"))
		_, err := store.Record(repo, entry, nil)
		if !errors.Is(err, safepath.ErrHardLink) {
			t.Fatalf("lock hard link: %v", err)
		}
		after, err := os.ReadFile(target)
		check(t, err)
		if string(after) != data {
			t.Fatal("a ledger operation changed the hard-link target")
		}
	})
	t.Run("linked ledger directory", func(t *testing.T) {
		repo, target := t.TempDir(), t.TempDir()
		if runtime.GOOS == "windows" {
			// An NTFS junction exercises directory-link refusal without
			// requiring the runner's symbolic-link privilege.
			link := filepath.Dir(store.LedgerPath(repo))
			cmd := exec.Command("node", "-e", "require('node:fs').symlinkSync(process.argv[1], process.argv[2], 'junction')", target, link)
			if out, err := cmd.CombinedOutput(); err != nil {
				t.Fatalf("create junction: %v\n%s", err, out)
			}
		} else {
			check(t, os.Symlink(target, filepath.Dir(store.LedgerPath(repo))))
		}
		_, auditErr := store.Audit(repo, nil)
		_, recordErr := store.Record(repo, entry, nil)
		for _, err := range []error{auditErr, recordErr} {
			if !errors.Is(err, safepath.ErrSymlink) {
				t.Fatalf("ledger directory link: %v", err)
			}
		}
		entries, err := os.ReadDir(target)
		check(t, err)
		if len(entries) != 0 {
			t.Fatal("a ledger operation wrote through the directory link")
		}
	})
	t.Run("ledger and lock symlinks", func(t *testing.T) {
		repo := t.TempDir()
		path := store.LedgerPath(repo)
		check(t, os.MkdirAll(filepath.Dir(path), 0755))
		target := filepath.Join(repo, "missing")
		if err := os.Symlink(target, path); err != nil {
			if runtime.GOOS == "windows" && errors.Is(err, os.ErrPermission) {
				t.Skipf("file symlink unavailable: %v", err)
			}
			t.Fatal(err)
		}
		_, err := store.Audit(repo, nil)
		if !errors.Is(err, safepath.ErrSymlink) {
			t.Fatalf("ledger symlink: %v", err)
		}
		check(t, os.Remove(path))
		check(t, os.Symlink(target, path+".lock"))
		_, err = store.Record(repo, entry, nil)
		if !errors.Is(err, safepath.ErrSymlink) {
			t.Fatalf("lock symlink: %v", err)
		}
		if _, err := os.Stat(target); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("a ledger operation accessed the dangling target: %v", err)
		}
	})
}
