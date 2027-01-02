package mcp

import (
	"io"
	"strings"
	"testing"
)

func TestRequestLineLimit(t *testing.T) {
	input := strings.NewReader(strings.Repeat(" ", (4<<20)+1))
	if err := ServeWithEnv("", input, io.Discard, nil); err == nil || !strings.Contains(err.Error(), "exceeds 4 MiB") {
		t.Fatalf("expected request line size error, got %v", err)
	}
}
