package cli

import (
	"bytes"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type brokenReportWriter struct{}

func (brokenReportWriter) Write([]byte) (int, error) {
	return 0, errors.New("output failed")
}

func TestJSONReportWriteFailure(t *testing.T) {
	var stderr bytes.Buffer
	if code := RunInDir(newReportRepo(t), []string{"list"}, nil, brokenReportWriter{}, &stderr); code != 1 || !strings.Contains(stderr.String(), "output failed") {
		t.Fatalf("exit %d, stderr %q", code, stderr.String())
	}
}

func TestDecisionAndEnvInputLimits(t *testing.T) {
	repo := newReportRepo(t)
	path := filepath.Join(repo, "oversized-fixture")
	if err := os.WriteFile(path, make([]byte, (2<<20)+1), 0600); err != nil {
		t.Fatal(err)
	}
	var stderr bytes.Buffer
	if code := RunInDir(repo, []string{"submit", "--file", path}, nil, io.Discard, &stderr); code != 2 || !strings.Contains(stderr.String(), "exceeds 2 MiB") {
		t.Fatalf("exit %d, stderr %q", code, stderr.String())
	}
	if _, err := readEnvFile(path); err == nil || !strings.Contains(err.Error(), "exceeds 1 MiB") {
		t.Fatalf("expected environment size error, got %v", err)
	}
}
