package cli

import (
	"bytes"
	"path/filepath"
	"strings"
	"testing"
)

func TestGoRunExecutablePaths(t *testing.T) {
	root := t.TempDir()
	for path, want := range map[string]bool{
		filepath.Join(root, "go-build123", "b001", "exe", "proofmemory.exe"):                 true,
		filepath.Join(root, "cache", "ab", strings.Repeat("ab", 32)+"-d", "proofmemory.exe"): true,
		filepath.Join(root, "go-build-tools", "proofmemory.exe"):                             false,
	} {
		if got := goRunExecutable.MatchString(filepath.ToSlash(path)); got != want {
			t.Errorf("go run path %q: got %t, want %t", path, got, want)
		}
	}
}

func TestDoctorNodeVersionMinimum(t *testing.T) {
	for version, want := range map[string]bool{
		"v22.17.9": false,
		"v22.18.0": true,
		"v24.0.0":  true,
		"invalid":  false,
	} {
		if got := supportedNodeVersion(version); got != want {
			t.Errorf("supportedNodeVersion(%q) = %t, want %t", version, got, want)
		}
	}
}

func TestStandardsRejectsInvalidUTF8(t *testing.T) {
	err := standardsSecret("style.md", []byte{0xff})
	if err == nil || exitCode(err) != 2 || !strings.Contains(err.Error(), "UTF-8") {
		t.Fatalf("expected a UTF-8 input error, got %v", err)
	}
}

func TestByteBudgetOverflowNamesCLIFlag(t *testing.T) {
	for _, flag := range []string{"max-bytes", "max-response-bytes"} {
		_, err := byteBudget(flag, "99999999999999999999", true)
		if err == nil || !strings.HasPrefix(err.Error(), "--"+flag+" ") {
			t.Errorf("overflow for %s: %v", flag, err)
		}
	}
}

func TestRetiredYesFlag(t *testing.T) {
	_, err := parseArgs([]string{"share", "ID", "--yes"})
	if err == nil || !strings.Contains(err.Error(), "--yes is retired") || !strings.Contains(err.Error(), "--confirm") {
		t.Fatalf("expected confirmation instructions, got %v", err)
	}
}

func TestDoctorRefHint(t *testing.T) {
	var stderr bytes.Buffer
	code := Run([]string{"doctor", "--ref", "HEAD"}, nil, &bytes.Buffer{}, &stderr)
	if code != 2 || !strings.Contains(stderr.String(), "doctor --rules --ref REF") {
		t.Fatalf("exit %d, stderr %q", code, stderr.String())
	}
}
