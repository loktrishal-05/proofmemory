package gate

import (
	"errors"
	"os"
	"strings"

	"github.com/loktrishal-05/proofmemory/internal/jsjson"
	"github.com/loktrishal-05/proofmemory/internal/run"
	"github.com/loktrishal-05/proofmemory/internal/store"
)

func ReplaySeeds(receipt *jsjson.Object, strict bool) []any {
	tests, _ := receipt.Get("tests").([]any)
	// With no test files, Node would run the repository's own suite instead.
	if len(tests) == 0 || (strict && store.CheckReceipt(receipt) != "") {
		return []any{}
	}
	if strict || truthy(receipt.Get("flaky")) {
		evidence, _ := receipt.Get("evidence").(*jsjson.Object)
		runs, _ := evidence.Get("withChange").([]any)
		return runs[:min(len(runs), 20)]
	}
	return []any{jsjson.New("seed", 1)}
}

func truthy(value any) bool {
	switch v := value.(type) {
	case nil:
		return false
	case bool:
		return v
	case string:
		return v != ""
	case float64:
		return v != 0
	default:
		return value != jsjson.Undefined
	}
}

func ReceiptTests(receipt *jsjson.Object) ([]TestFile, error) {
	list, ok := receipt.Get("tests").([]any)
	if !ok {
		return nil, errors.New("tests must be an array")
	}
	tests := make([]TestFile, len(list))
	for i, entry := range list {
		o, _ := entry.(*jsjson.Object)
		path, pathOK := o.Get("path").(string)
		content, contentOK := o.Get("content").(string)
		if !pathOK || !contentOK {
			return nil, errors.New("Invalid proof test file")
		}
		tests[i] = TestFile{path, content}
	}
	return tests, nil
}

func testPaths(tests []TestFile) []string {
	files := make([]string, len(tests))
	for i, test := range tests {
		files[i] = test.Path
	}
	return files
}

func runSeed(dir string, files []string, entry any) (run.TestRun, error) {
	// Destructuring a null entry fails before the default seed applies.
	if entry == nil || entry == jsjson.Undefined {
		return run.TestRun{}, errors.New("Invalid recorded seed entry")
	}
	record, _ := entry.(*jsjson.Object)
	seed := record.Get("seed")
	if seed == jsjson.Undefined {
		seed = 1
	}
	return run.RunTestsSeed(dir, files, seedString(seed)), nil
}

func seedString(seed any) string {
	switch value := seed.(type) {
	case string:
		return value
	case *jsjson.Object:
		return "[object Object]"
	case []any:
		parts := make([]string, len(value))
		for i, item := range value {
			if item != nil && item != jsjson.Undefined {
				parts[i] = seedString(item)
			}
		}
		return strings.Join(parts, ",")
	default:
		return jsjson.Stringify(seed, 0)
	}
}

type ReplayMode int

const (
	ReplayNormally ReplayMode = iota
	ReplayCounter
	ReplayStrict
)

type ReplayAttempt struct {
	run.TestRun
	Seed any
}

type Replay struct {
	run.TestRun
	TrustError  bool
	Attempts    []ReplayAttempt
	CasesBySeed [][]string
}

func RunProof(repo, commit string, receipt *jsjson.Object, mode ReplayMode, prepare func(string) (string, error)) (Replay, error) {
	if pub := os.Getenv("PROOFMEMORY_PUB"); pub != "" {
		if err := store.VerifyReceiptSignature(repo, pub, receipt); err != nil {
			return Replay{TrustError: true, TestRun: run.TestRun{Outcome: "error", Detail: err.Error()}}, nil
		}
	}
	return run.WithWorktree(repo, commit, func(dir string) (Replay, error) {
		if prepare != nil {
			why, err := prepare(dir)
			if err != nil {
				return Replay{}, err
			}
			if why != "" {
				return Replay{TestRun: run.TestRun{Outcome: "error", Detail: why}}, nil
			}
		}
		return runProof(dir, receipt, mode)
	})
}

func runProof(dir string, receipt *jsjson.Object, mode ReplayMode) (Replay, error) {
	seeds := ReplaySeeds(receipt, mode == ReplayStrict)
	if len(seeds) == 0 {
		detail := "No recorded seeds"
		if mode == ReplayStrict {
			detail = "Missing or invalid proof evidence"
		}
		return Replay{TestRun: run.TestRun{Outcome: "error", Detail: detail}}, nil
	}
	tests, err := ReceiptTests(receipt)
	if err != nil {
		return Replay{}, err
	}
	if err := WriteTests(dir, tests); err != nil {
		return Replay{}, err
	}
	files := testPaths(tests)
	result := Replay{}
	for _, seed := range seeds {
		next, err := runSeed(dir, files, seed)
		if err != nil {
			return Replay{}, err
		}
		if mode == ReplayStrict {
			record, _ := seed.(*jsjson.Object)
			result.Attempts = append(result.Attempts, ReplayAttempt{next, record.Get("seed")})
			continue
		}
		if next.Skipped > 0 {
			next.Outcome = "error"
			next.Detail = "The proof test skips cases"
			return Replay{TestRun: next}, nil
		}
		if next.Outcome == "error" || (next.Outcome == "fail" && mode == ReplayNormally) {
			return Replay{TestRun: next}, nil
		}
		cases := next.Passed
		if cases == nil {
			cases = []string{}
		}
		result.CasesBySeed = append(result.CasesBySeed, cases)
		if result.Outcome != "fail" {
			result.TestRun = next
		}
	}
	if mode == ReplayStrict {
		result.TestRun = result.Attempts[0].TestRun
		for _, attempt := range result.Attempts {
			if attempt.Outcome == "error" || attempt.Skipped > 0 {
				result.TestRun = attempt.TestRun
				result.Outcome = "error"
				return result, nil
			}
			if result.Outcome != "fail" && attempt.Outcome == "fail" {
				result.TestRun = attempt.TestRun
			}
		}
	}
	return result, nil
}
