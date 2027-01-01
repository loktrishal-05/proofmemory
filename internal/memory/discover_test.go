package memory

import (
	"slices"
	"testing"

	"github.com/loktrishal-05/proofmemory/internal/jsjson"
	"github.com/loktrishal-05/proofmemory/internal/store"
)

func TestDiscoverLocalNeedsMoreThanOnePlainWord(t *testing.T) {
	shared := func(claim string) *store.State {
		return &store.State{Status: "shared", Receipt: jsjson.New("claim", claim)}
	}
	known := store.History{
		"money":  shared("Store rupees as paise"),
		"tenant": shared("Filter by tenantId"),
	}
	for query, want := range map[string][]string{
		"format rupees":       {},
		"store rupees safely": {"money"},
		"add tenantid filter": {"tenant"},
	} {
		got := discoverLocal(known, nil, nil, query)
		if !slices.Equal(got, want) {
			t.Errorf("discoverLocal(%q) = %v, want %v", query, got, want)
		}
	}
}
