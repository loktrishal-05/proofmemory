package cli

import (
	"strings"
	"testing"
)

func TestSecretDiagnosticHidesSensitiveFilename(t *testing.T) {
	const secret = "synthetic-filename-key"
	t.Setenv("EXAMPLE_API_KEY", secret)
	err := standardsSecret(secret+".md", []byte("password="+secret))
	if err == nil || strings.Contains(err.Error(), secret) {
		t.Fatalf("unsafe document diagnostic: %v", err)
	}
}
