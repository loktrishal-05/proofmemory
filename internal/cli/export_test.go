package cli

import (
	"bytes"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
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

func TestExportIgnoresGitOverrides(t *testing.T) {
	t.Setenv(stats.EnvVar, "")
	repo, other := newReportRepo(t), newReportRepo(t)
	const secret = "synthetic-export-dotenv-credential"
	for dir, id := range map[string]string{repo: "PM-local", other: "PM-other"} {
		if _, err := store.Record(dir, jsjson.New("type", "receipt", "id", id, "verdict", "rejected", "claim", "Contains "+secret), nil); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(repo, ".env"), []byte("FIXTURE_EXPORT_TOKEN="+secret), 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("GIT_DIR", filepath.Join(other, ".git"))
	t.Setenv("GIT_WORK_TREE", other)
	var stderr bytes.Buffer
	if code := RunInDir(repo, []string{"export", "--out", "bundle.json"}, nil, io.Discard, &stderr); code != 0 {
		t.Fatalf("export exit %d: %s", code, stderr.String())
	}
	data, err := os.ReadFile(filepath.Join(repo, "bundle.json"))
	if err != nil {
		t.Fatal(err)
	}
	bundle := string(data)
	if !strings.Contains(bundle, "PM-local") || strings.Contains(bundle, "PM-other") ||
		!strings.Contains(bundle, "Contains [REDACTED]") || strings.Contains(bundle, secret) {
		t.Fatalf("unexpected bundle: %s", bundle)
	}
}

func TestReportsRejectLinkedEnv(t *testing.T) {
	t.Setenv(stats.EnvVar, "")
	for _, command := range []string{"export", "dashboard"} {
		t.Run(command, func(t *testing.T) {
			for _, link := range testLinks {
				t.Run(link.name, func(t *testing.T) {
					repo := newReportRepo(t)
					outside := filepath.Join(t.TempDir(), "env")
					if err := os.WriteFile(outside, []byte("FIXTURE_LINKED_TOKEN=synthetic-outside-credential"), 0600); err != nil {
						t.Fatal(err)
					}
					linkFile(t, link.create, outside, filepath.Join(repo, ".env"))
					var stderr bytes.Buffer
					if code := RunInDir(repo, []string{command, "--out", "report"}, nil, io.Discard, &stderr); code == 0 || !strings.Contains(stderr.String(), link.want.Error()) {
						t.Fatalf("%s with linked .env exited %d: %s", command, code, stderr.String())
					}
				})
			}
		})
	}
}
