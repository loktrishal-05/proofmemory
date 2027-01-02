package store

import (
	"testing"

	"github.com/loktrishal-05/proofmemory/internal/jsjson"
)

func TestReceiptStateJSON(t *testing.T) {
	state := State{Receipt: jsjson.New("id", "PM-fixture"), Status: "verified"}
	if got := jsjson.Stringify(state.JSON(), 0); got != `{"receipt":{"id":"PM-fixture"},"status":"verified"}` {
		t.Fatalf("unexpected receipt state: %s", got)
	}
	state.Status = "superseded"
	state.ConfirmedBy = "reported"
	state.Successor = "PM-successor"
	if got := jsjson.Stringify(state.JSON(), 0); got != `{"receipt":{"id":"PM-fixture"},"status":"superseded","confirmedBy":"reported","successor":"PM-successor"}` {
		t.Fatalf("unexpected receipt state: %s", got)
	}
}
