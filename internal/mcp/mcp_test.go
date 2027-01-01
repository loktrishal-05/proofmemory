package mcp

import (
	"strings"
	"testing"

	"github.com/loktrishal-05/proofmemory/internal/jsjson"
)

func TestCloseBriefNamesInvalidID(t *testing.T) {
	_, err := callTool("", "update_brief", jsjson.New("action", "close"))
	if err == nil || !strings.HasPrefix(err.Error(), "id must be text") {
		t.Fatalf("expected an id validation error, got %v", err)
	}
}
