// Package handoff creates and verifies disjoint, digest-bound worker assignments.
package handoff

import (
	"errors"
	"regexp"
	"slices"
	"strings"

	"github.com/loktrishal-05/proofmemory/internal/gate"
	"github.com/loktrishal-05/proofmemory/internal/jsjson"
	"github.com/loktrishal-05/proofmemory/internal/memory"
	"github.com/loktrishal-05/proofmemory/internal/run"
	"github.com/loktrishal-05/proofmemory/internal/store"
)

var (
	receiptIDPattern   = regexp.MustCompile(`^PM-[0-9a-f]{16}$`)
	trailingDotOrSpace = regexp.MustCompile(`[. ](?:/|$)`)
)

type task struct {
	goal               string
	baseSha            string
	paths              []string
	acceptanceCriteria []string
	receiptIds         []string
}

type scopedTask struct {
	task   task
	digest any
}

func batch(input any, fields []string) ([]*jsjson.Object, error) {
	items, ok := jsjson.ValueOf(input).([]any)
	if !ok || len(items) == 0 {
		return nil, &gate.InvalidInput{Message: "Expected a non-empty JSON array"}
	}
	out := make([]*jsjson.Object, len(items))
	for i, raw := range items {
		item, ok := jsjson.ValueOf(raw).(*jsjson.Object)
		if !ok || item == nil {
			return nil, &gate.InvalidInput{Message: "Expected a JSON object for each worker"}
		}
		for _, key := range item.Keys(false) {
			if !slices.Contains(fields, key) {
				return nil, &gate.InvalidInput{Message: "Unknown field: " + key}
			}
		}
		out[i] = item
	}
	return out, nil
}

func isText(v any) bool {
	s, ok := v.(string)
	return ok && jsjson.TrimSpace(s) != "" && !strings.ContainsRune(s, 0)
}

func stringList(v any, field string, allowEmpty bool) ([]string, error) {
	items, ok := jsjson.ValueOf(v).([]any)
	if !ok || (!allowEmpty && len(items) == 0) {
		return nil, &gate.InvalidInput{Message: "Expected a list of strings for " + field}
	}
	out := make([]string, len(items))
	for i, item := range items {
		if !isText(item) {
			return nil, &gate.InvalidInput{Message: "Expected a list of strings for " + field}
		}
		out[i] = item.(string)
	}
	return out, nil
}

func stringSlice(v any) []string {
	items, _ := v.([]any)
	if items == nil {
		if s, ok := v.([]string); ok {
			return s
		}
		return []string{}
	}
	out := make([]string, len(items))
	for i, item := range items {
		out[i], _ = item.(string)
	}
	return out
}

func scope(input any, baseSha string, checking bool) ([]scopedTask, error) {
	fields := []string{"goal", "paths", "acceptanceCriteria", "receiptIds", "baseSha"}
	if checking {
		fields = append(fields, "digest")
	}
	items, err := batch(input, fields)
	if err != nil {
		return nil, err
	}
	var assigned []string
	out := make([]scopedTask, len(items))
	for i, item := range items {
		goalVal := item.Get("goal")
		if !isText(goalVal) {
			return nil, &gate.InvalidInput{Message: "A goal is required"}
		}
		baseVal := item.Get("baseSha")
		if (checking || baseVal != jsjson.Undefined) && baseVal != baseSha {
			return nil, &memory.PolicyError{Message: "Stale assignment base"}
		}
		rawPaths, err := stringList(item.Get("paths"), "paths", false)
		if err != nil {
			return nil, err
		}
		paths := make([]string, len(rawPaths))
		for j, p := range rawPaths {
			clean, err := gate.NormalPath(p)
			if err != nil {
				return nil, err
			}
			if slices.Contains(strings.Split(p, "/"), "..") || gate.IsProtected(clean) || trailingDotOrSpace.MatchString(clean) {
				return nil, &gate.InvalidInput{Message: "Unsafe assignment path: " + p}
			}
			key := gate.LowerPath(clean)
			for _, other := range assigned {
				if gate.MatchesPath([]string{key}, other) || gate.MatchesPath([]string{other}, key) {
					return nil, &memory.PolicyError{Message: "Overlapping assignment paths: " + clean}
				}
			}
			assigned = append(assigned, key)
			paths[j] = clean
		}
		slices.SortFunc(paths, jsjson.Compare)
		criteria, err := stringList(item.Get("acceptanceCriteria"), "acceptanceCriteria", false)
		if err != nil {
			return nil, err
		}
		receiptIds, err := stringList(item.Get("receiptIds"), "receiptIds", true)
		if err != nil {
			return nil, err
		}
		out[i] = scopedTask{
			task: task{
				goal:               goalVal.(string),
				baseSha:            baseSha,
				paths:              paths,
				acceptanceCriteria: criteria,
				receiptIds:         receiptIds,
			},
			digest: item.Get("digest"),
		}
	}
	return out, nil
}

func seal(t task, suggested []string) *jsjson.Object {
	seen := make(map[string]bool, len(t.receiptIds)+len(suggested))
	receiptIds := make([]string, 0, len(t.receiptIds)+len(suggested))
	for _, id := range t.receiptIds {
		if !seen[id] {
			seen[id] = true
			receiptIds = append(receiptIds, id)
		}
	}
	for _, id := range suggested {
		if !seen[id] {
			seen[id] = true
			receiptIds = append(receiptIds, id)
		}
	}
	slices.SortFunc(receiptIds, jsjson.Compare)
	assignment := jsjson.New(
		"goal", t.goal,
		"baseSha", t.baseSha,
		"paths", t.paths,
		"acceptanceCriteria", t.acceptanceCriteria,
		"receiptIds", receiptIds,
	)
	assignment.Set("digest", gate.Digest(jsjson.CanonicalJSON(assignment)))
	return assignment
}

func activeProofs(repo string, assignments []*jsjson.Object) (string, error) {
	states, err := store.ReceiptsOrdered(repo)
	if err != nil {
		return "", err
	}
	active := make([]any, 0)
	activeSet := make(map[string]bool)
	for _, item := range states {
		if item.Status == "verified" || item.Status == "shared" {
			id := item.Receipt.String("id")
			activeSet[id] = true
			active = append(active, []any{id, item.Receipt.Get("hash")})
		}
	}
	for _, a := range assignments {
		for _, id := range stringSlice(a.Get("receiptIds")) {
			if !receiptIDPattern.MatchString(id) || !activeSet[id] {
				return "", &memory.PolicyError{Message: "Invalid or inactive citation: " + id}
			}
		}
	}
	return jsjson.CanonicalJSON(active), nil
}

func CreateHandoff(repo string, input any, base string, query *string) ([]*jsjson.Object, error) {
	return CreateHandoffWith(repo, nil, input, base, query)
}

func CreateHandoffWith(repo string, client memory.Searcher, input any, base string, query *string) ([]*jsjson.Object, error) {
	baseSha, err := run.ResolveCommit(repo, base)
	if err != nil {
		return nil, err
	}
	tasks, err := scope(input, baseSha, false)
	if err != nil {
		return nil, err
	}
	var rules []any
	if query != nil {
		// One search and one base replay for the entire batch. Workers only need their assignment.
		var paths []string
		for _, st := range tasks {
			paths = append(paths, st.task.paths...)
		}
		answer, err := memory.RecallFrom(repo, client, memory.RecallRequest{
			Query: query,
			Ref:   &baseSha,
			Brief: true,
			Paths: paths,
		})
		if err != nil {
			return nil, err
		}
		missing, _ := answer.Get("missingReceiptIds").([]any)
		couldNot, _ := answer.Get("couldNotCheck").([]any)
		if len(missing) > 0 || len(couldNot) > 0 {
			detail := jsjson.New(
				"missingReceiptIds", answer.Get("missingReceiptIds"),
				"couldNotCheck", answer.Get("couldNotCheck"),
				"nextSteps", answer.Get("nextSteps"),
			)
			return nil, &memory.PolicyError{Message: "Resolve recall before assigning work: " + jsjson.Stringify(detail, 0)}
		}
		rules, _ = answer.Get("rules").([]any)
	}
	assignments := make([]*jsjson.Object, len(tasks))
	for i, st := range tasks {
		var suggested []string
		for _, raw := range rules {
			rule, ok := raw.(*jsjson.Object)
			if !ok || rule == nil {
				continue
			}
			paths, ok := rule.Get("paths").([]any)
			if ok && (len(paths) == 0 || memory.ReceiptPathsOverlap(paths, st.task.paths, true)) {
				suggested = append(suggested, rule.String("id"))
			}
		}
		assignments[i] = seal(st.task, suggested)
	}
	if _, err := activeProofs(repo, assignments); err != nil {
		return nil, err
	}
	return assignments, nil
}

func changedPaths(repo string, assignment *jsjson.Object, head string) ([]string, error) {
	baseSha := assignment.String("baseSha")
	paths := stringSlice(assignment.Get("paths"))
	if _, err := run.Git(repo, []string{"merge-base", "--is-ancestor", baseSha, head}, nil); err != nil {
		var cmdErr *run.CommandError
		if errors.As(err, &cmdErr) && cmdErr.ExitCode == 1 {
			return nil, &memory.PolicyError{Message: "Candidate does not descend from the assignment base"}
		}
		return nil, err
	}
	// Account for both sides of moves, including a deletion outside the assigned folder.
	diff, err := run.Git(repo, []string{"diff", "--name-only", "-z", "--no-renames", "--ignore-submodules=none", baseSha, head, "--"}, nil)
	if err != nil {
		return nil, err
	}
	var changed []string
	for _, p := range strings.Split(diff, "\x00") {
		if p != "" {
			changed = append(changed, p)
		}
	}
	if len(changed) == 0 {
		return nil, &memory.PolicyError{Message: "No changes for " + assignment.String("goal")}
	}
	for _, p := range changed {
		if gate.IsProtected(p) {
			return nil, &memory.PolicyError{Message: "Unexpected path: " + p}
		}
		clean, err := gate.NormalPath(p)
		if err != nil {
			return nil, err
		}
		if !gate.MatchesPath(paths, clean) {
			return nil, &memory.PolicyError{Message: "Unexpected path: " + p}
		}
	}
	return changed, nil
}

func CheckHandoff(repo string, input, results any, heads []string, base string, resolutions []string) (*jsjson.Object, error) {
	baseSha, err := run.ResolveCommit(repo, base)
	if err != nil {
		return nil, err
	}
	scoped, err := scope(input, baseSha, true)
	if err != nil {
		return nil, err
	}
	assignments := make([]*jsjson.Object, len(scoped))
	for i, entry := range scoped {
		a := seal(entry.task, nil)
		if a.Get("digest") != entry.digest {
			return nil, &memory.PolicyError{Message: "Assignment digest mismatch"}
		}
		assignments[i] = a
	}
	workers, err := batch(results, []string{"digest", "candidateSha", "citations", "outstanding"})
	if err != nil {
		return nil, err
	}
	if len(workers) != len(assignments) || len(heads) != len(assignments) {
		return nil, &gate.InvalidInput{Message: "Supply one result and one current head per assignment"}
	}
	proofs, err := activeProofs(repo, assignments)
	if err != nil {
		return nil, err
	}
	candidates := make([]*jsjson.Object, len(assignments))
	for index, a := range assignments {
		d := a.String("digest")
		receiptIds := stringSlice(a.Get("receiptIds"))
		var worker *jsjson.Object
		for _, candidateWorker := range workers {
			if candidateWorker.Get("digest") == d {
				worker = candidateWorker
				break
			}
		}
		if worker == nil {
			return nil, &memory.PolicyError{Message: "Missing result for " + d}
		}
		outstanding, err := stringList(worker.Get("outstanding"), "outstanding", true)
		if err != nil {
			return nil, err
		}
		if len(outstanding) > 0 {
			return nil, &memory.PolicyError{Message: "Outstanding work for " + d}
		}
		citations, err := stringList(worker.Get("citations"), "citations", true)
		if err != nil {
			return nil, err
		}
		slices.SortFunc(citations, jsjson.Compare)
		if jsjson.CanonicalJSON(citations) != jsjson.CanonicalJSON(receiptIds) {
			return nil, &memory.PolicyError{Message: "Citations do not match assignment " + d}
		}
		candidateSha, err := run.ResolveCommit(repo, heads[index])
		if err != nil {
			return nil, err
		}
		if worker.Get("candidateSha") != candidateSha {
			return nil, &memory.PolicyError{Message: "Candidate changed for " + d}
		}
		changed, err := changedPaths(repo, a, candidateSha)
		if err != nil {
			return nil, err
		}
		candidates[index] = jsjson.New("digest", d, "candidateSha", candidateSha, "paths", changed, "receiptIds", receiptIds)
	}

	checks := make([]any, len(candidates))
	for index, candidate := range candidates {
		report, err := memory.Review(repo, baseSha, candidate.String("candidateSha"), false)
		if err != nil {
			return nil, err
		}
		findings, _ := report.Get("findings").([]any)
		checked, _ := report.Get("checked").(float64)
		couldNotCheck, _ := report.Get("couldNotCheck").([]any)
		coverageReduced, _ := report.Get("coverageReduced").([]any)
		notTrueAtBase, _ := report.Get("notTrueAtBase").([]any)
		citedIDs := stringSlice(candidate.Get("receiptIds"))
		hasCited := func(items []any) bool {
			for _, raw := range items {
				if item, ok := raw.(*jsjson.Object); ok && slices.Contains(citedIDs, item.String("id")) {
					return true
				}
			}
			return false
		}
		rejected := len(findings) > 0 || hasCited(notTrueAtBase)
		incomplete := checked == 0 || hasCited(couldNotCheck)
		// Only the orchestrator can acknowledge specific warnings on this exact revision.
		resolution := any(jsjson.Undefined)
		if !rejected && !incomplete && (len(couldNotCheck) > 0 || len(coverageReduced) > 0) {
			resolution = gate.Digest(jsjson.CanonicalJSON(jsjson.New(
				"candidate", candidate,
				"couldNotCheck", couldNotCheck,
				"coverageReduced", coverageReduced,
			)))
		}
		resStr, isResolvedStr := resolution.(string)
		pending := incomplete || (resolution != jsjson.Undefined && (!isResolvedStr || !slices.Contains(resolutions, resStr)))
		verdict := "verified"
		if rejected {
			verdict = "rejected"
		} else if pending {
			verdict = "inconclusive"
		}
		checks[index] = jsjson.New(
			"digest", candidate.Get("digest"),
			"candidateSha", candidate.Get("candidateSha"),
			"paths", candidate.Get("paths"),
			"receiptIds", candidate.Get("receiptIds"),
			"verdict", verdict,
			"resolution", resolution,
			"review", report,
		)
	}

	nowProofs, err := activeProofs(repo, assignments)
	if err != nil {
		return nil, err
	}
	nowBase, err := run.ResolveCommit(repo, base)
	if err != nil {
		return nil, err
	}
	if proofs != nowProofs || baseSha != nowBase {
		return nil, &memory.PolicyError{Message: "Proofs or base changed during review"}
	}
	for index, raw := range checks {
		check := raw.(*jsjson.Object)
		nowHead, err := run.ResolveCommit(repo, heads[index])
		if err != nil {
			return nil, err
		}
		if check.String("candidateSha") != nowHead {
			return nil, &memory.PolicyError{Message: "Candidate changed during review"}
		}
	}
	verdict := "verified"
	for _, raw := range checks {
		check := raw.(*jsjson.Object)
		if check.String("verdict") == "rejected" {
			verdict = "rejected"
			break
		}
		if check.String("verdict") == "inconclusive" {
			verdict = "inconclusive"
		}
	}
	return jsjson.New("verdict", verdict, "checks", checks), nil
}
