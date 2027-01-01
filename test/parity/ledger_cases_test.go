package parity

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/loktrishal-05/proofmemory/internal/jsjson"
	"github.com/loktrishal-05/proofmemory/internal/memory"
	"github.com/loktrishal-05/proofmemory/internal/store"
)

func TestConcurrentRevocationAppendsOnce(t *testing.T) {
	repo := t.TempDir()
	recordEvent(t, repo, "type", "receipt", "id", "r", "verdict", "rejected")
	start := make(chan struct{})
	done := make(chan error, 2)
	for _, reason := range []string{"Replaced", "Withdrawn"} {
		go func() {
			<-start
			_, err := memory.Revoke(repo, "r", reason)
			done <- err
		}()
	}
	close(start)
	first, second := <-done, <-done
	check(t, first)
	check(t, second)
	audit, err := store.Audit(repo, nil)
	check(t, err)
	if !audit.OK || len(audit.Records) != 2 ||
		audit.Records[1].(*jsjson.Object).String("type") != "revoked" {
		t.Fatalf("expected one revocation: %+v", audit)
	}
}

func TestLedgerRefusesAppendAfterUnterminatedRevocation(t *testing.T) {
	repo := t.TempDir()
	path := store.LedgerPath(repo)
	recordEvent(t, repo, "type", "receipt", "id", "r1", "verdict", "verified")
	recordEvent(t, repo, "type", "revoked", "receiptId", "r1")
	unterminated := strings.TrimSuffix(cliReadFile(t, path), "\n")
	cliWriteFile(t, path, unterminated)
	_, readErr := store.Receipts(repo)
	_, appendErr := store.Record(repo, jsjson.New("type", "note"), nil)
	for _, err := range []error{readErr, appendErr} {
		if err == nil || !strings.Contains(err.Error(), "newline") {
			t.Fatalf("unterminated revocation: %v", err)
		}
	}
	if got := cliReadFile(t, path); got != unterminated {
		t.Fatal("append modified the unterminated revocation")
	}
}

func TestLedgerDistinguishesInvalidAndTornJSON(t *testing.T) {
	repo := t.TempDir()
	path := store.LedgerPath(repo)
	recordEvent(t, repo, "type", "note")
	for _, invalid := range []string{"garbage", `{"oops":}`, `{"type":"note" broken`} {
		cliWriteFile(t, path, invalid)
		audit, err := store.Audit(repo, nil)
		check(t, err)
		if audit.OK {
			t.Errorf("audit accepted %q", invalid)
		}
		_, err = store.Record(repo, jsjson.New("type", "note"), nil)
		if err == nil || !strings.Contains(err.Error(), "line 1") || cliReadFile(t, path) != invalid {
			t.Fatalf("append mishandled %q: %v", invalid, err)
		}
	}
	for _, partial := range []string{"{", `{"type":`, `{"type":"no`, `{"type":"note"`} {
		cliWriteFile(t, path, partial)
		audit, err := store.Audit(repo, nil)
		check(t, err)
		if !audit.OK || !audit.DroppedTail {
			t.Errorf("audit rejected torn prefix %q: %+v", partial, audit)
		}
		row, err := store.Record(repo, jsjson.New("type", "note"), nil)
		check(t, err)
		compareJSON(t, row.Get("seq"), 1)
	}
}

func TestLedgerRecoversTornTailWithFourWriterProcesses(t *testing.T) {
	repo := t.TempDir()
	path := store.LedgerPath(repo)
	recordEvent(t, repo, "type", "note", "i", 0)
	appendBytes(t, path, []byte(`{"type":"no`))
	binary := buildLedgerWriter(t)
	ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
	defer cancel()
	done := make(chan error, 4)
	for i := range 4 {
		go func() {
			name := fmt.Sprintf("writer-%d", i)
			out, err := exec.CommandContext(ctx, binary, repo, name).CombinedOutput()
			if err != nil {
				err = fmt.Errorf("%s: %w: %s", name, err, out)
			}
			done <- err
		}()
	}
	for range 4 {
		if err := <-done; err != nil {
			t.Error(err)
		}
	}
	audit, err := store.Audit(repo, nil)
	check(t, err)
	if !audit.OK || audit.DroppedTail || len(audit.Records) != 41 {
		t.Fatalf("expected 41 intact ledger rows: %+v", audit)
	}
	data, err := os.ReadFile(path)
	check(t, err)
	edited := bytes.Replace(data, []byte(`"i":5`), []byte(`"i":6`), 1)
	if bytes.Equal(data, edited) {
		t.Fatal("fixture did not edit a recorded note")
	}
	check(t, os.WriteFile(path, edited, 0600))
	audit, err = store.Audit(repo, nil)
	check(t, err)
	if audit.OK {
		t.Fatal("audit accepted the edited note")
	}
}
