package cli

import (
	"bytes"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"testing"

	"github.com/loktrishal-05/proofmemory/internal/jsjson"
	"github.com/loktrishal-05/proofmemory/internal/run"
	"github.com/loktrishal-05/proofmemory/internal/stats"
	"github.com/loktrishal-05/proofmemory/internal/store"
)

func newReportRepo(t *testing.T) string {
	t.Helper()
	repo := t.TempDir()
	if _, err := run.Git(repo, []string{"init", "--quiet"}, nil); err != nil {
		t.Fatal(err)
	}
	return repo
}

func TestExportReceipts(t *testing.T) {
	t.Setenv(stats.EnvVar, "")
	repo := newReportRepo(t)
	const secret = "synthetic-report-credential"
	const id = "PM-export-test"
	for _, entry := range []*jsjson.Object{
		jsjson.New("type", "receipt", "id", id, "verdict", "rejected", "claim", "Contains "+secret),
		jsjson.New("type", "revoked", "receiptId", id),
	} {
		if _, err := store.Record(repo, entry, nil); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("FIXTURE_API_KEY", secret)
	var stderr bytes.Buffer
	args := []string{"export", "--out", "bundle.json"}
	if code := RunInDir(repo, args, nil, io.Discard, &stderr); code != 0 {
		t.Fatalf("export exit %d: %s", code, stderr.String())
	}
	path := filepath.Join(repo, "bundle.json")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var bundle struct {
		Receipts []struct {
			Status  string
			Receipt struct{ ID, Claim string }
		}
	}
	if err := json.Unmarshal(data, &bundle); err != nil {
		t.Fatal(err)
	}
	if len(bundle.Receipts) != 1 || bundle.Receipts[0].Status != "revoked" ||
		bundle.Receipts[0].Receipt.ID != id || bundle.Receipts[0].Receipt.Claim != "Contains [REDACTED]" {
		t.Fatalf("unexpected bundle: %s", data)
	}
	if code := RunInDir(repo, args, nil, io.Discard, &stderr); code == 0 {
		t.Fatal("export replaced an existing file")
	}
	after, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(after, data) {
		t.Fatalf("existing bundle changed: %v", err)
	}
}
