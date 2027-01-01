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
		"card":   shared("Keep only last4Digits"),
		"ids":    {Status: "shared", Receipt: jsjson.New("ruleKey", "shop.trimmed-ids", "claim", "Trim every id")},
	}
	for query, want := range map[string][]string{
		"format rupees":           {},
		"store rupees safely":     {"money"},
		"add tenantid filter":     {"tenant"},
		"what is last4Digits":     {"card"},
		"apply shop.trimmed-ids.": {"ids"},
	} {
		got := discoverLocal(known, nil, nil, query)
		if !slices.Equal(got, want) {
			t.Errorf("discoverLocal(%q) = %v, want %v", query, got, want)
		}
	}
}
