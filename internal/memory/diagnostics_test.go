package memory

import (
	"strings"
	"testing"
)

func TestMissingReceiptDiagnosticOmitsSecret(t *testing.T) {
	const secret = "PM-1234567890abcdef"
	t.Setenv("MEKO_API_KEY", secret)
	_, err := ReceiptDetails(t.TempDir(), secret)
	if err == nil || !strings.Contains(err.Error(), "proofmemory list") || strings.Contains(err.Error(), secret) {
		t.Fatalf("expected a safe receipt diagnostic, got %v", err)
	}
}
