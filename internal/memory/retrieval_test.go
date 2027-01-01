package memory

import (
	"encoding/json"
	"os"
	"slices"
	"testing"

	"github.com/loktrishal-05/proofmemory/internal/jsjson"
	"github.com/loktrishal-05/proofmemory/internal/store"
)

func readRetrieval(t *testing.T, name string, into any) {
	t.Helper()
	data, err := os.ReadFile("testdata/retrieval/" + name)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(data, into); err != nil {
		t.Fatalf("%s: %v", name, err)
	}
}

// Scores local discovery on the saved test set. A rule whose saved proof outcome
// is not "pass" is left out, as replay would leave it out. The limits are the
// measured values: a change that does worse must fail here.
func TestRetrievalScore(t *testing.T) {
	var set struct {
		Receipts []struct {
			ID, RuleKey, Claim, Status, ReplayOutcome string
			Paths                                     []any
		}
	}
	readRetrieval(t, "receipts.json", &set)
	known := store.History{}
	fails := map[string]bool{}
	for _, r := range set.Receipts {
		known[r.ID] = &store.State{Status: r.Status, Receipt: jsjson.New("ruleKey", r.RuleKey, "claim", r.Claim, "paths", r.Paths)}
		fails[r.ID] = r.ReplayOutcome != "pass"
	}
	limits := []struct {
		file            string
		minFound, wrong int
	}{
		{"queries-dev.json", 64, 1},
		{"queries-heldout.json", 29, 0},
		{"queries-hard.json", 24, 11},
	}
	for _, limit := range limits {
		var queries struct {
			Queries []struct {
				Query                             string
				Paths                             []string
				ExpectedRuleIds, MustNotReturnIds []string
			}
		}
		readRetrieval(t, limit.file, &queries)
		found, expected, wrong := 0, 0, 0
		for _, q := range queries.Queries {
			for _, id := range discoverLocal(known, nil, q.Paths, q.Query) {
				if fails[id] {
					continue
				}
				if slices.Contains(q.ExpectedRuleIds, id) {
					found++
				}
				if slices.Contains(q.MustNotReturnIds, id) {
					wrong++
				}
			}
			expected += len(q.ExpectedRuleIds)
		}
		t.Logf("%s: right rules found %d of %d, wrong rules returned %d", limit.file, found, expected, wrong)
		if found < limit.minFound || wrong > limit.wrong {
			t.Errorf("%s got worse: found %d (min %d), wrong %d (max %d)", limit.file, found, limit.minFound, wrong, limit.wrong)
		}
	}
}
