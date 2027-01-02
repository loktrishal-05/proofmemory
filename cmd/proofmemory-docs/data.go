package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

type builder struct{ root string }

func (b builder) read(path string) string {
	data, err := os.ReadFile(filepath.Join(b.root, path))
	if err != nil {
		fail("%v", err)
	}
	return string(data)
}

func decode(data, path string, dst any) {
	if err := json.Unmarshal([]byte(data), dst); err != nil {
		fail("%s: %v", path, err)
	}
}

func readLines[T any](b builder, path string) []T {
	var rows []T
	for i, line := range strings.Split(b.read(path), "\n") {
		if strings.TrimSpace(line) != "" {
			var row T
			decode(line, fmt.Sprintf("%s:%d", path, i+1), &row)
			rows = append(rows, row)
		}
	}
	return rows
}

func require(ok bool, path string) {
	if !ok {
		fail("Missing or unexpected evidence in %s", path)
	}
}

const (
	provenID   = "PM-4f3ded38e823f97f"
	firstID    = "PM-573ada7cc5c867e5"
	trimmedID  = "PM-8906035620947ef7"
	rejectedID = "PM-c5fa2f38619dd5d4"
	ledgerPath = ".proofmemory/ledger.jsonl"
	benchmark  = "results/benchmark/"
	ordinary   = "ordinary Meko"
	proof      = "Meko + ProofMemory"
)

type receipt struct {
	ID, ReceiptID, Type, Verdict, ConfirmedBy, Detail string
	Evidence                                          struct {
		WithoutChange, WithChange []struct{ Outcome string }
	}
}

func (b builder) receipts() (receipt, receipt, string) {
	var proven, rejected receipt
	var status, confirmation string
	for _, row := range readLines[receipt](b, ledgerPath) {
		switch {
		case row.Type == "receipt" && row.ID == provenID:
			proven = row
		case row.Type == "receipt" && row.ID == rejectedID:
			rejected = row
		case row.ReceiptID == provenID:
			switch row.Type {
			case "shared", "revoked", "superseded":
				status, confirmation = row.Type, row.ConfirmedBy
			}
		}
	}
	require(proven.Verdict == "verified" && status == "shared" && confirmation == "meko", ledgerPath)
	require(rejected.Verdict == "rejected" && rejected.Detail != "", ledgerPath)
	require(len(proven.Evidence.WithChange) == len(proven.Evidence.WithoutChange), ledgerPath)
	for _, outcomes := range []struct {
		name string
		runs []struct{ Outcome string }
	}{{"fail", proven.Evidence.WithoutChange}, {"pass", proven.Evidence.WithChange}} {
		require(len(outcomes.runs) > 0, ledgerPath)
		for _, run := range outcomes.runs {
			require(run.Outcome == outcomes.name, ledgerPath)
		}
	}
	return proven, rejected, status
}

func (b builder) problem() string {
	const orderPath = benchmark + "meko-order.json"
	const memoryPath = benchmark + "memory-given.json"
	var order struct{ Ordinary map[string][]string }
	decode(b.read(orderPath), orderPath, &order)
	ranking := order.Ordinary["retries"]
	old, current := slices.Index(ranking, "retries.three"), slices.Index(ranking, "retries.five")
	require(old >= 0 && current >= 0, orderPath)

	var prompts map[string]string
	decode(b.read(memoryPath), memoryPath, &prompts)
	attempts := regexp.MustCompile("use ([0-9]+) attempts")
	older := attempts.FindAllStringSubmatch(prompts["retries/"+ordinary], -1)
	newer := attempts.FindStringSubmatch(prompts["retries/"+proof])
	require(len(older) == 2 && newer != nil && older[1][1] == newer[1], memoryPath)

	return fmt.Sprintf("Shared memory keeps old rules. In a saved Meko search, the replaced rule '%s retry attempts' ranked %s the current rule '%s attempts'.",
		older[0][1], map[bool]string{true: "above", false: "below"}[old < current], newer[1])
}

type run struct {
	Key, Task, Agent, Condition, Kind string
	Round, Repeat                     int
	Finished, Follows                 *bool
	Code                              *string
}

func (b builder) runs(file string) map[string]run {
	path := benchmark + file
	rows := map[string]run{}
	for _, r := range readLines[run](b, path) {
		require(r.Key != "" && r.Task != "" && r.Agent != "" && r.Condition != "" && r.Finished != nil && r.Follows != nil, path)
		rows[r.Key] = r
	}
	require(len(rows) > 0, path)
	return rows
}

var conditions = []string{"no memory", ordinary, proof}

func (b builder) round4() ([3][3]int, int) {
	const path = "round4.jsonl"
	var counts [3][3]int
	tasks := map[string]bool{}
	for _, r := range b.runs(path) {
		column := slices.Index(conditions, r.Condition)
		require(column >= 0 && r.Round == 4 && r.Kind == "stale rule", path)
		tasks[r.Task] = true
		switch {
		case r.Code == nil:
			counts[2][column]++
		case *r.Follows:
			counts[0][column]++
		default:
			counts[1][column]++
		}
	}
	for column := range conditions {
		require(counts[0][column]+counts[1][column]+counts[2][column] > 0, path)
	}
	return counts, len(tasks)
}

type score struct{ followed, total int }

func (s *score) add(r run) {
	s.total++
	if *r.Follows {
		s.followed++
	}
}

func (s score) String() string { return fmt.Sprintf("%d/%d", s.followed, s.total) }

func (b builder) otherRounds() []string {
	var round1 [2]score
	for _, r := range b.runs("runs.jsonl") {
		column := slices.Index(conditions, r.Condition)
		if (r.Round == 0 || r.Round == 1) && *r.Finished && column > 0 {
			round1[column-1].add(r)
		}
	}
	left, right := round1[0], round1[1]
	require(left.total > 0 && right.total > 0, "runs.jsonl")
	comparison := ""
	if left.followed*right.total == right.followed*left.total {
		comparison = ", no gain over ordinary Meko"
	}

	const summary = benchmark + "summary.md"
	exposureTable := regexp.MustCompile("(?m)^\\| Ordinary Meko \\| Gate only, no re-test \\| Meko \\+ ProofMemory \\|\\r?\\n[^\\n]+\\n\\| (\\d+/\\d+) \\| (\\d+/\\d+) \\| (\\d+/\\d+) \\|")
	exposure := exposureTable.FindStringSubmatch(b.read(summary))
	require(exposure != nil, summary)

	var round3 [4]score
	var variants = []string{"no memory", ordinary, "gate only", proof}
	type matchKey struct {
		task, agent string
		repeat      int
	}
	groups := map[matchKey]map[string]run{}
	for _, r := range b.runs("round3.jsonl") {
		require(r.Repeat > 0 && slices.Contains(variants, r.Condition), "round3.jsonl")
		if *r.Finished {
			key := matchKey{r.Task, r.Agent, r.Repeat}
			if groups[key] == nil {
				groups[key] = map[string]run{}
			}
			groups[key][r.Condition] = r
		}
	}
	for _, group := range groups {
		if len(group) == len(variants) {
			for i, condition := range variants {
				round3[i].add(group[condition])
			}
		}
	}
	require(round3[0].total > 0, "round3.jsonl")
	return []string{
		fmt.Sprintf("Round 1: %s ordinary Meko, %s with ProofMemory%s.", left, right, comparison),
		fmt.Sprintf("Planted wrong or outdated claims reached %s ordinary Meko prompts and %s with replay. Gate alone: %s estimated.", exposure[1], exposure[3], exposure[2]),
		fmt.Sprintf("Round 3, matched runs: %s no memory, %s ordinary Meko, %s gate only, %s with replay.", round3[0], round3[1], round3[2], round3[3]),
	}
}

func (b builder) checkTransfer(file, agent, id string) {
	path := "results/transfer/" + file
	var report struct {
		Agent, FinalMessage string
		ReachedMekoItself   bool
	}
	decode(b.read(path), path, &report)
	require(report.Agent == agent && report.ReachedMekoItself && strings.Contains(report.FinalMessage, id), path)
}

func (b builder) learning() string {
	const recordsPath = "results/meko/records.json"
	var records struct {
		Datapack, DecisionTrace, Artifact map[string]json.RawMessage
		TokenUsageSent                    struct{ Rows []json.RawMessage }
	}
	decode(b.read(recordsPath), recordsPath, &records)
	require(len(records.Datapack) > 0 && len(records.DecisionTrace) > 0 &&
		len(records.Artifact) > 0 && len(records.TokenUsageSent.Rows) > 0, recordsPath)

	const beforePath = "results/meko/self-learning-before.json"
	const afterPath = "results/meko/self-learning-after.json"
	var before struct{ Quality struct{ High, Searches *int } }
	var after struct {
		HighAfter *int
		Searches  []struct{ Query string }
	}
	decode(b.read(beforePath), beforePath, &before)
	decode(b.read(afterPath), afterPath, &after)
	require(before.Quality.High != nil && before.Quality.Searches != nil && *before.Quality.Searches > 0, beforePath)
	require(after.HighAfter != nil && len(after.Searches) == *before.Quality.Searches, afterPath)
	return fmt.Sprintf("In Meko’s self-learning check, high matches rose from %d to %d on %d questions after we added a guide written for them.",
		*before.Quality.High, *after.HighAfter, *before.Quality.Searches)
}

func (b builder) shop() string {
	const path = "evaluation/results.json"
	type check struct{ Status string }
	var cases []struct {
		ID                          string
		ProtectedCI, Review, Branch check
	}
	decode(b.read(path), path, &cases)
	var counts [3]score
	regression := regexp.MustCompile("^[OW][0-9]+$")
	for _, c := range cases {
		require(c.ID != "", path)
		if regression.MatchString(c.ID) {
			for i, check := range []check{c.ProtectedCI, c.Review, c.Branch} {
				require(check.Status != "", path)
				counts[i].total++
				if check.Status == "blocked-by-assertion" {
					counts[i].followed++
				}
			}
		}
	}
	require(counts[0].total > 0, path)
	return fmt.Sprintf("In the shop evaluation, CI caught %s regressions, ProofMemory review caught %s, and branch tests caught %s.", counts[0], counts[1], counts[2])
}
