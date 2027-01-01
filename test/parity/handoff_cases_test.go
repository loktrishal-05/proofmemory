package parity

import (
	"fmt"
	"path/filepath"
	"strings"
	"testing"

	"github.com/loktrishal-05/proofmemory/internal/handoff"
	"github.com/loktrishal-05/proofmemory/internal/jsjson"
)

func TestHandoffIndependentCLIProcessesReviewOneSearchOffline(t *testing.T) {
	p := cliNewFixture(t)
	const id = "PM-0000000000000001"
	recordProof(t, p.repo, id, "handoff.proof", "Keep both handlers", "Fixture reason", []any{"src"},
		testHeader+"test('proof', () => {});\n")
	recordEvent(t, p.repo, "type", "shared", "receiptId", id)
	var tasks, explicitTasks, results []any
	var heads []string
	for i, path := range []string{"src/a.js", "src/b.js"} {
		branch := fmt.Sprintf("worker-%d", i)
		cliGit(t, p.cfg, p.repo, "switch", "-qc", branch, p.base)
		sha := cliCommit(t, p.cfg, p.repo, map[string]*string{path: cliStrPtr("export const value = 1;\n")}, "Add handler")
		heads = append(heads, branch)
		tasks = append(tasks, jsjson.New("goal", "Add "+path, "paths", []any{path}, "acceptanceCriteria", []any{"Exports a value"}, "receiptIds", []any{}))
		explicitTasks = append(explicitTasks, jsjson.New("goal", "Add "+path, "paths", []any{path}, "acceptanceCriteria", []any{"Exports a value"}, "receiptIds", []any{id}))
		results = append(results, jsjson.New("candidateSha", sha, "citations", []any{id}, "outstanding", []any{}))
	}
	cliGit(t, p.cfg, p.repo, "switch", "-q", "main")
	fake := &fixtureSearch{answer: recallAnswer(id)}
	plans, err := handoff.CreateHandoffWith(p.repo, fake, tasks, "main", s3StrPtr("shop API"))
	check(t, err)
	if fake.calls != 1 || len(plans) != 2 {
		t.Fatalf("expected one search and two assignments, got %d and %d", fake.calls, len(plans))
	}
	for i, plan := range plans {
		if len(jsjson.Stringify(plan, 0)) > 2048 {
			t.Fatal("assignment exceeds byte limit")
		}
		results[i].(*jsjson.Object).Set("digest", plan.Get("digest"))
	}
	writeFixture(t, p.repo, "tasks.json", jsjson.Stringify(explicitTasks, 0))
	created := cliRun(t, p.cfg, p.repo, []string{"handoff", "create", "--file", "tasks.json"}, "", nil, nil)
	if created.code != 0 {
		t.Fatalf("offline CLI create failed: %s", created.stderr)
	}
	compareJSON(t, parse(t, created.stdout), plans)
	writeFixture(t, p.repo, "assignments.json", created.stdout)
	writeFixture(t, p.repo, "worker-results.json", jsjson.Stringify([]any{results[1], results[0]}, 0))
	args := []string{"handoff", "check", "--file", "assignments.json", "--results", "worker-results.json",
		"--head", heads[0], "--head", heads[1]}
	reports := make(chan cliResult, 2)
	for range 2 {
		go func() {
			var result cliResult
			defer func() { reports <- result }()
			result = cliRun(t, p.cfg, p.repo, args, "", nil, nil)
		}()
	}
	first, second := <-reports, <-reports
	for _, result := range []cliResult{first, second} {
		if result.code != 0 {
			t.Fatalf("offline CLI check exited %d: %s", result.code, result.stderr)
		}
		report := parse(t, result.stdout).(*jsjson.Object)
		compareJSON(t, report.Get("verdict"), "verified")
		checks := report.Get("checks").([]any)
		if len(checks) != 2 {
			t.Fatalf("unexpected checks: %s", result.stdout)
		}
		for i, entry := range checks {
			row := entry.(*jsjson.Object)
			compareJSON(t, row.Get("paths"), plans[i].Get("paths"))
			review := row.Get("review").(*jsjson.Object)
			compareJSON(t, review.Get("checked"), 1)
			if review.Get("totals") != jsjson.Undefined {
				t.Fatal("handoff used strict review")
			}
		}
	}
	if got := cliGit(t, p.cfg, p.repo, "worktree", "list"); len(strings.Split(strings.TrimSpace(got), "\n")) != 1 {
		t.Fatalf("handoff left worktrees: %s", got)
	}
}

func TestHandoffUnknownProofLeavesCandidateInconclusive(t *testing.T) {
	repo, base := newFixture(t)
	const id = "PM-0000000000000001"
	const unknown = "PM-0000000000000002"
	recordProof(t, repo, id, "active", "Keep the value", "Fixture", []any{"src"},
		testHeader+valueImport+"test('value', () => assert.ok(value > 0));\n")
	recordEvent(t, repo, "type", "shared", "receiptId", id)
	recordEvent(t, repo, "type", "receipt", "id", unknown, "ruleKey", "missing", "verdict", "verified",
		"tests", []any{jsjson.New("path", proofPath, "content", "import './absent.mjs';")})
	writeFixture(t, repo, "src/candidate.mjs", "export const candidate = 1;\n")
	head := commitFixture(t, repo, "src/candidate.mjs")
	plans, err := handoff.CreateHandoff(repo, []any{jsjson.New("goal", "Add candidate", "paths", []any{"src"},
		"acceptanceCriteria", []any{"Exports the candidate"}, "receiptIds", []any{id})}, base, nil)
	check(t, err)
	worker := jsjson.New("digest", plans[0].Get("digest"), "candidateSha", head, "citations", []any{id}, "outstanding", []any{})
	assignments := []any{plans[0]}
	report, err := handoff.CheckHandoff(repo, assignments, []any{worker}, []string{head}, base, nil)
	check(t, err)
	compareJSON(t, report.Get("verdict"), "inconclusive")
	review := report.Get("checks").([]any)[0].(*jsjson.Object).Get("review").(*jsjson.Object)
	compareJSON(t, review.Get("checked"), 1)
	compareJSON(t, fieldValues(review, "couldNotCheck", "id"), []any{unknown})
}

func TestHandoffRejectsMissingAndFabricatedWorkerResults(t *testing.T) {
	repo, base := newFixture(t)
	id := recallProof(t, repo, 1, "valid", []any{"src"}, "assert.ok(true)")
	paths := []string{"src/a.mjs", "src/b.mjs"}
	var tasks []any
	for _, path := range paths {
		tasks = append(tasks, jsjson.New("goal", "Add "+path, "paths", []any{path},
			"acceptanceCriteria", []any{"Exports a value"}, "receiptIds", []any{id}))
	}
	plans, err := handoff.CreateHandoff(repo, tasks, base, nil)
	check(t, err)
	writeFixture(t, repo, filepath.FromSlash(paths[0]), "export const a = 1;\n")
	head := commitFixture(t, repo, paths[0])
	worker := jsjson.New("digest", plans[0].Get("digest"), "candidateSha", head, "citations", []any{id}, "outstanding", []any{})
	_, err = handoff.CheckHandoff(repo, []any{plans[0], plans[1]}, []any{worker}, []string{head, base}, base, nil)
	if err == nil || !strings.Contains(err.Error(), "one result") {
		t.Fatalf("missing worker returned %v", err)
	}
	for _, tc := range []struct {
		key, want string
		value     any
	}{
		{"candidateSha", "Candidate changed", base},
		{"citations", "Citations", []any{}},
		{"citations", "Citations", []any{id, "PM-0000000000000002"}},
		{"verdict", "Unknown field", "verified"},
	} {
		changed := worker.Without(tc.key)
		changed.Set(tc.key, tc.value)
		_, err := handoff.CheckHandoff(repo, []any{plans[0]}, []any{changed}, []string{head}, base, nil)
		if err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("worker %s returned %v, want %q", tc.key, err, tc.want)
		}
	}
}
