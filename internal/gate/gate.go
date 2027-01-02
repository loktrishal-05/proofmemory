package gate

import (
	"errors"
	"fmt"
	"path"
	"slices"
	"strings"
	"time"

	"github.com/loktrishal-05/proofmemory/internal/jsjson"
	"github.com/loktrishal-05/proofmemory/internal/run"
	"github.com/loktrishal-05/proofmemory/internal/store"
)

func Submit(repo string, input any) (*jsjson.Object, error) {
	decision, err := ParseDecision(input)
	if err != nil {
		return nil, err
	}
	if _, err := run.ResolveCommit(repo, decision.BaseSHA); err != nil {
		return nil, &InvalidInput{"baseSha is not a commit in this repository"}
	}
	patchHash := Digest(decision.Patch)
	identity := decision.fields()
	identity.Set("patchHash", patchHash)
	identity.Set("policy", policy)
	id := store.ReceiptID(identity)
	found, err := store.Receipts(repo)
	if err != nil {
		return nil, err
	}
	known := found[id]
	if known != nil && known.Status != "inconclusive" {
		return known.Receipt, nil
	}
	node, err := run.NodeVersion()
	if err != nil {
		return nil, err
	}
	// Preserve caller key order for claim fields to match src/gate.ts's
	// { type: 'receipt', id, ...claim, agent, policy, patchHash, node, platform, at, ...result }.
	facts := jsjson.New("type", "receipt", "id", id)
	if obj, ok := input.(*jsjson.Object); ok {
		for _, key := range obj.Keys(false) {
			switch key {
			case "patch", "agent":
				continue
			case "paths":
				paths := make([]any, len(decision.Paths))
				for i, p := range decision.Paths {
					paths[i] = p
				}
				facts.Set("paths", paths)
			default:
				if v := obj.Get(key); v != jsjson.Undefined {
					facts.Set(key, v)
				}
			}
		}
	}
	facts.Set("agent", decision.Agent)
	facts.Set("policy", policy)
	facts.Set("patchHash", patchHash)
	facts.Set("node", node)
	facts.Set("platform", run.NodePlatform())
	facts.Set("at", time.Now().UTC().Format("2006-01-02T15:04:05.000Z"))

	proof, warning, err := prove(repo, decision, id)
	var rejected *Rejected
	var inconclusive *Inconclusive
	switch {
	case err == nil:
		facts.Set("verdict", "verified")
		facts.Set("detail", "")
		facts.Set("tests", proof.Get("tests"))
		facts.Set("evidence", proof.Get("evidence"))
	case errors.As(err, &rejected):
		facts.Set("verdict", "rejected")
		facts.Set("detail", rejected.Error())
		facts.Set("tests", []any{})
	case errors.As(err, &inconclusive), errors.Is(err, run.ErrTrackedSymlink):
		facts.Set("verdict", "inconclusive")
		facts.Set("detail", err.Error())
		facts.Set("tests", []any{})
	default:
		return nil, err
	}
	if warning != "" {
		facts.Set("detail", strings.TrimSpace(facts.String("detail")+"\n"+warning))
	}
	return save(repo, id, facts, known)
}

func save(repo, id string, facts *jsjson.Object, known *store.State) (*jsjson.Object, error) {
	var lookupErr error
	saved, err := store.Record(repo, facts, func() bool {
		var current store.History
		current, lookupErr = store.Receipts(repo)
		if lookupErr != nil {
			return false
		}
		now := current[id]
		if now == nil || known == nil {
			return now == known
		}
		return now.Status == known.Status && now.Receipt.Get("hash") == known.Receipt.Get("hash")
	})
	if err != nil {
		return nil, err
	}
	if lookupErr != nil {
		return nil, lookupErr
	}
	if saved != nil {
		return saved, nil
	}
	return store.FindReceipt(repo, id)
}

func suiteFiles(dir string) ([]string, error) {
	tracked, err := run.Git(dir, []string{"ls-files", "-z"}, nil)
	if err != nil {
		return nil, err
	}
	var files []string
	for _, path := range strings.Split(tracked, "\x00") {
		if IsTest(path) {
			files = append(files, path)
		}
	}
	return files, nil
}

func runEach(dir string, files []string) []run.TestRun {
	runs, _ := run.MapLimit(files, func(file string) (run.TestRun, error) {
		return run.RunTests(dir, []string{file}, 1), nil
	})
	return runs
}

func runSeeds(dir string, files []string, seeds []int) []run.TestRun {
	runs, _ := run.MapLimit(seeds, func(seed int) (run.TestRun, error) {
		return run.RunTests(dir, files, seed), nil
	})
	return runs
}

func passingSeed(seeds []int, runs []run.TestRun) (int, bool) {
	i := slices.IndexFunc(runs, func(result run.TestRun) bool { return result.Outcome == "pass" && result.Skipped == 0 })
	if i < 0 {
		return 0, false
	}
	return seeds[i], true
}

func checkSeeds(before, after []run.TestRun, flaky bool) error {
	for _, side := range [][]run.TestRun{before, after} {
		for _, test := range side {
			if test.Outcome == "error" {
				return &Inconclusive{"The test did not run properly: " + test.Detail}
			}
		}
	}
	for _, side := range [][]run.TestRun{before, after} {
		for _, test := range side {
			if test.Skipped > 0 {
				return &Rejected{"The proof test skips cases"}
			}
		}
	}
	failures := countFailures(after)
	if failures != 0 {
		return &Rejected{fmt.Sprintf("The test fails with the change in %d of %d runs", failures, len(after))}
	}
	reproduced := countFailures(before)
	if reproduced == 0 {
		return &Rejected{"The test passes without the change, so it proves nothing"}
	}
	if !flaky && reproduced < len(before) {
		return &Rejected{"The test is flaky without the change. Submit it with flaky set to true"}
	}
	return nil
}

func countFailures(runs []run.TestRun) int {
	n := 0
	for _, result := range runs {
		if result.Outcome == "fail" {
			n++
		}
	}
	return n
}

func outcome(runs []run.TestRun) string {
	if len(runs) == 0 || slices.ContainsFunc(runs, func(test run.TestRun) bool {
		return test.Outcome == "error" || test.Skipped > 0
	}) {
		return "error"
	}
	if countFailures(runs) != 0 {
		return "fail"
	}
	return "pass"
}

func previousProof(repo string, decision Decision, id, after string) (any, error) {
	history, err := store.ReceiptsOrdered(repo)
	if err != nil {
		return nil, err
	}
	var previous *store.State
	for _, state := range history {
		if state.Receipt.Get("ruleKey") != decision.RuleKey || state.Receipt.Get("id") == id {
			continue
		}
		if state.Status == "shared" {
			previous = state
			break
		}
		if state.Status == "verified" {
			previous = state
		}
	}
	if previous == nil {
		return jsjson.Undefined, nil
	}
	old := previous.Receipt
	check := func(dir string) (string, error) {
		tests, err := ReceiptTests(old)
		if err != nil || len(tests) == 0 {
			return "error", err
		}
		if err := WriteTests(dir, tests); err != nil {
			return "error", err
		}
		files := testPaths(tests)
		runs, err := run.MapLimit(ReplaySeeds(old, false), func(seed any) (run.TestRun, error) {
			return runSeed(dir, files, seed)
		})
		if err != nil {
			return "error", err
		}
		return outcome(runs), nil
	}
	base, err := run.WithWorktree(repo, decision.BaseSHA, check)
	if err != nil {
		base = "error"
	}
	changed, err := check(after)
	if err != nil {
		changed = "error"
	}
	return jsjson.New("id", old.Get("id"), "base", base, "changed", changed), nil
}

func prove(repo string, decision Decision, id string) (*jsjson.Object, string, error) {
	var warning string
	result, err := run.WithWorktree(repo, decision.BaseSHA, func(before string) (*jsjson.Object, error) {
		return run.WithWorktree(repo, decision.BaseSHA, func(after string) (*jsjson.Object, error) {
			changes, err := applyPatch(after, decision.Patch)
			if err != nil {
				return nil, err
			}
			warning = dependencyWarnings(after, changes)
			return compareProof(repo, decision, id, before, after, changes)
		})
	})
	return result, warning, err
}

func compareProof(repo string, decision Decision, id, before, after string, changes []Change) (*jsjson.Object, error) {
	proof, err := checkChanges(after, changes, decision.Paths)
	if err != nil {
		return nil, err
	}
	files, err := suiteFiles(before)
	if err != nil {
		return nil, err
	}
	suiteBefore := runEach(before, files)

	tests := make([]TestFile, len(proof))
	savedTests := make([]any, len(proof))
	for i, path := range proof {
		test, err := readTest(after, path)
		if err != nil {
			return nil, err
		}
		tests[i] = test
		savedTests[i] = jsjson.New("path", test.Path, "content", test.Content)
	}
	if err := WriteTests(before, tests); err != nil {
		return nil, err
	}
	flaky := decision.Flaky != nil && *decision.Flaky
	seeds := make([]int, store.ProofRuns(flaky))
	for i := range seeds {
		seeds[i] = i + 1
	}
	runsBefore := runSeeds(before, proof, seeds)
	runsAfter := runSeeds(after, proof, seeds)
	if err := checkSeeds(runsBefore, runsAfter, flaky); err != nil {
		return nil, err
	}

	suiteAfter := runEach(after, files)
	alreadyFailing := []any{}
	for i, file := range files {
		was, now := suiteBefore[i], suiteAfter[i]
		if was.Outcome != "pass" {
			alreadyFailing = append(alreadyFailing, file)
		} else if now.Outcome != "pass" {
			return nil, &Rejected{fmt.Sprintf("The change breaks %s: %s", file, now.Detail)}
		} else if now.Skipped > was.Skipped {
			return nil, &Rejected{fmt.Sprintf("The change makes %s skip cases", file)}
		}
	}
	var sources []string
	for _, change := range changes {
		if IsTest(change.Path) || change.Status == "D" {
			continue
		}
		switch path.Ext(change.Path) {
		case ".js", ".mjs", ".cjs":
			sources = append(sources, change.Path)
		}
	}
	if len(sources) == 0 {
		return nil, &Rejected{"Admission requires a changed JavaScript source file that exists after the patch; deletions and non-JavaScript changes alone cannot be proved"}
	}
	seed, ok := passingSeed(seeds, runsAfter)
	if !ok {
		return nil, &Inconclusive{"Could not observe proof execution: no passing seed"}
	}
	observed, executed := run.ObserveExecution(after, proof, sources, seed)
	if observed.Outcome != "pass" || observed.Skipped > 0 {
		return nil, &Inconclusive{"Could not observe proof execution: " + observed.Detail}
	}
	if !executed {
		return nil, &Rejected{"The proof did not execute a changed JavaScript source module"}
	}

	old, err := previousProof(repo, decision, id, after)
	if err != nil {
		return nil, err
	}
	var recordedReplacement any = jsjson.Undefined
	if old != jsjson.Undefined {
		newProof := jsjson.New("id", id, "base", outcome(runsBefore), "changed", outcome(runsAfter))
		recordedReplacement = jsjson.New("old", old, "new", newProof)
	}
	failure := slices.IndexFunc(runsBefore, func(r run.TestRun) bool { return r.Outcome == "fail" })
	evidence := jsjson.New(
		"replacement", recordedReplacement,
		"withoutChange", summarize(runsBefore),
		"withChange", summarize(runsAfter),
		"failure", runsBefore[failure].Detail,
		"suiteFiles", len(files),
		"alreadyFailing", alreadyFailing,
	)
	return jsjson.New("tests", savedTests, "evidence", evidence), nil
}

func summarize(runs []run.TestRun) []any {
	results := make([]any, len(runs))
	for i, result := range runs {
		results[i] = jsjson.New("seed", i+1, "outcome", result.Outcome)
	}
	return results
}
