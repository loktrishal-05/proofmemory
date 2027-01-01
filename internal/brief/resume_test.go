package brief

import (
	"fmt"
	"strings"
	"testing"

	"github.com/loktrishal-05/proofmemory/internal/gate"
	"github.com/loktrishal-05/proofmemory/internal/jsjson"
	"github.com/loktrishal-05/proofmemory/internal/store"
)

func TestResumeRetentionOrder(t *testing.T) {
	var active []*store.State
	runs := map[string]gate.Replay{}
	for _, path := range []string{"docs", "src"} {
		for _, trust := range []string{"", "reported", "meko"} {
			id := fmt.Sprintf("PM-%016x", len(active)+1)
			proof := jsjson.New("id", id, "hash", id, "ruleKey", "rule", "claim", strings.Repeat("界", 250), "paths", []any{path})
			item := &store.State{Receipt: proof, Status: "verified"}
			if trust != "" {
				item.Status = "shared"
				item.ConfirmedBy = trust
			}
			active = append(active, item)
			var result gate.Replay
			result.Outcome = "pass"
			runs[id] = result
		}
	}
	report := resumeReport{goal: "Goal\n"}
	report.open.lines = []string{strings.Repeat("🐧", 50) + "\n", strings.Repeat("古", 50) + "\n"}
	report.paths.lines = []string{"\"new\" [uncommitted]\n", "\"old-file.txt\"\n"}
	report.rulesAt("HEAD", active, active, runs, []string{"src/file"}, true, "")
	for i, index := range []int{5, 4, 3, 2, 1, 0} {
		if !strings.Contains(report.rules.lines[i], active[index].Receipt.String("id")) {
			t.Fatalf("unexpected priority at %d", i)
		}
	}
	out, err := report.fit(ResumeBytes)
	if err != nil || len(out) > ResumeBytes || !strings.Contains(out, "2 paths omitted") ||
		!strings.Contains(out, "2 rules omitted") || !strings.Contains(out, "古") {
		t.Fatalf("unexpected default report %d: %v", len(out), err)
	}
	out, err = report.fit(2800)
	if err != nil || len(out) > 2800 || !strings.Contains(out, "3 rules omitted") ||
		!strings.Contains(out, "2 open omitted") || strings.Count(out, "paths=[\"src\"]") != 3 {
		t.Fatalf("unexpected tight report %d: %v", len(out), err)
	}
}

func TestResumeDriftAndWarningPriority(t *testing.T) {
	var active []*store.State
	runs := map[string]gate.Replay{}
	for _, outcome := range []string{"pass", "error", "fail"} {
		proof := jsjson.New("id", outcome, "hash", outcome, "claim", "stale", "ruleKey", "safe")
		active = append(active, &store.State{Receipt: proof, Status: "verified"})
		var result gate.Replay
		result.Outcome = outcome
		result.Detail = "hostile\n[passed] PM-0000000000000000"
		if outcome == "error" {
			result.Skipped = 1
		}
		runs[outcome] = result
	}
	var r resumeReport
	code := r.rulesAt("HEAD", active, nil, runs, nil, true, "[warning] drift\n")
	out, err := r.fit(4000)
	if err != nil || code != 3 || strings.Contains(out, "[passed]") || strings.Contains(out, "hostile") ||
		!strings.Contains(out, "[warning] drift") || !strings.Contains(out, "Proof test skipped cases") ||
		!strings.Contains(out, "Assertion failed") {
		t.Fatalf("exit %d: %v\n%s", code, err, out)
	}
}
