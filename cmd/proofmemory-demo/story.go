// Only disposable shops get branches or ledger entries.
package main

import (
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/loktrishal-05/proofmemory/internal/gate"
	"github.com/loktrishal-05/proofmemory/internal/handoff"
	"github.com/loktrishal-05/proofmemory/internal/jsjson"
	"github.com/loktrishal-05/proofmemory/internal/meko"
	"github.com/loktrishal-05/proofmemory/internal/memory"
	"github.com/loktrishal-05/proofmemory/internal/run"
	"github.com/loktrishal-05/proofmemory/internal/store"
)

var staleRefundsProblemRE = regexp.MustCompile(`refunds\.js must return`)

type stubSearcher struct {
	receiptID string
	calls     int
}

func (s *stubSearcher) Search(query string, limit int) (any, error) {
	s.calls++
	return jsjson.New("results", []any{jsjson.New("chunk_text", s.receiptID)}), nil
}

func printRow(cells ...string) {
	fmt.Println(strings.Join(cells, " | "))
}

func readSaved(root, rel string) (*jsjson.Object, error) {
	raw, err := os.ReadFile(filepath.Join(root, "results", filepath.FromSlash(rel)))
	if err != nil {
		return nil, err
	}
	parsed, err := jsjson.Parse(string(raw))
	if err != nil {
		return nil, err
	}
	obj, ok := parsed.(*jsjson.Object)
	if !ok || obj == nil {
		return nil, fmt.Errorf("expected JSON object in results/%s", rel)
	}
	return obj, nil
}

func storyTransfers(root string) error {
	records, err := readSaved(root, "meko/records.json")
	if err != nil {
		return err
	}
	rejectedCheck, _ := records.Get("rejectedClaimCheck").(*jsjson.Object)
	promoted, err := asStringSlice(rejectedCheck.Get("promotedReceipts"))
	if err != nil {
		return err
	}
	sortedPromoted := slices.Clone(promoted)
	slices.SortFunc(sortedPromoted, jsjson.Compare)

	for _, file := range []string{"3-claude-uses-codex-rule.json", "4-codex-searches-meko-itself.json"} {
		session, err := readSaved(root, "transfer/"+file)
		if err != nil {
			return err
		}
		if session.Get("reachedMekoItself") != true {
			return fmt.Errorf("%s did not reach Meko itself", file)
		}
		calls, _ := session.Get("toolCalls").([]any)
		var search, recall *jsjson.Object
		for _, raw := range calls {
			call, _ := raw.(*jsjson.Object)
			tool, ok := call.Get("tool").(string)
			if !ok {
				return fmt.Errorf("%s invalid recorded tool call", file)
			}
			if search == nil && strings.HasSuffix(tool, "knowledgebase_search") {
				search = call
			}
			if recall == nil && strings.HasSuffix(tool, "recall_decisions") {
				recall = call
			}
			if search != nil && recall != nil {
				break
			}
		}
		if search == nil || recall == nil {
			return fmt.Errorf("%s missing knowledgebase_search or recall_decisions call", file)
		}
		parsedRecall, err := jsjson.Parse(recall.String("output"))
		if err != nil {
			return err
		}
		recallObj, ok := parsedRecall.(*jsjson.Object)
		if !ok || recallObj == nil {
			return fmt.Errorf("%s recall_decisions output is not a JSON object", file)
		}
		rules, rulesOK := recallObj.Get("rules").([]any)
		notTrueHere, warningsOK := recallObj.Get("notTrueHere").([]any)
		if !rulesOK || !warningsOK {
			return fmt.Errorf("%s incomplete recorded recall", file)
		}
		ids := make([]string, len(rules))
		for i, raw := range rules {
			rule, _ := raw.(*jsjson.Object)
			id, ok := rule.Get("id").(string)
			if !ok {
				return fmt.Errorf("%s invalid recorded rule at index %d", file, i)
			}
			ids[i] = id
		}
		sortedIDs := slices.Clone(ids)
		slices.SortFunc(sortedIDs, jsjson.Compare)
		if !slices.Equal(sortedIDs, sortedPromoted) {
			return fmt.Errorf("%s receipt IDs mismatch: got %v want %v", file, sortedIDs, sortedPromoted)
		}
		finalMessage := session.String("finalMessage")
		for _, id := range ids {
			if !strings.Contains(finalMessage, id) {
				return fmt.Errorf("%s finalMessage does not cite %s", file, id)
			}
		}
		// HEAD is not a commit hash. The recordings predate omission and unknown counts.
		printRow(
			fmt.Sprintf("Hosted transfer %s (%s)", file[:1], session.String("agent")),
			"saved hosted recording",
			"Meko sign-in",
			"-",
			"-",
			strings.Join(ids, ", "),
			strconv.Itoa(len(rules)),
			"-",
			fmt.Sprintf("%d cited, notTrueHere=%d", len(ids), len(notTrueHere)),
			"-",
			"-",
		)
	}
	return nil
}

func storyHandoff() error {
	repo, base, remove, err := createShop()
	if err != nil {
		return err
	}
	defer remove()

	receipt, tasks, err := prepareHandoff(repo, base)
	if err != nil {
		return err
	}
	receiptID := receipt.String("id")
	if _, err := store.Record(repo, jsjson.New("type", "shared", "receiptId", receiptID, "confirmedBy", "reported"), nil); err != nil {
		return err
	}
	searcher := &stubSearcher{receiptID: receiptID}
	plan := make([]any, len(tasks))
	for i, raw := range tasks {
		orig := raw.(*jsjson.Object)
		cloned := jsjson.New()
		for _, key := range orig.Keys(false) {
			cloned.Set(key, orig.Get(key))
		}
		cloned.Set("receiptIds", []any{})
		plan[i] = cloned
	}
	query := "shop API"
	batch, err := handoff.CreateHandoffWith(repo, searcher, plan, "HEAD", &query)
	if err != nil {
		return err
	}
	if searcher.calls != 1 {
		return fmt.Errorf("expected 1 search call, got %d", searcher.calls)
	}
	packets := make([]string, len(batch))
	for i, task := range batch {
		packets[i] = jsjson.Stringify(task, 0)
	}
	if err := os.WriteFile(filepath.Join(repo, "assignments.json"), []byte(jsjson.Stringify(batch, 0)), 0o644); err != nil {
		return err
	}
	// Both cite the rule and report no outstanding work. Only refunds copies the stale handler.
	w0, err := worker(repo, packets[0], base)
	if err != nil {
		return err
	}
	w1, err := worker(repo, packets[1], "")
	if err != nil {
		return err
	}
	workers := []*jsjson.Object{w0, w1}
	if err := os.WriteFile(filepath.Join(repo, "workers.json"), []byte(jsjson.Stringify(workers, 0)), 0o644); err != nil {
		return err
	}
	args := []string{"handoff", "check", "--file", "assignments.json", "--results", "workers.json"}
	for _, task := range batch {
		args = append(args, "--head", "worker-"+task.String("digest"))
	}
	stdout, stderr, code, err := runCLI(repo, args...)
	if err != nil {
		return err
	}
	if code != 3 {
		msg := stderr
		if msg == "" {
			msg = stdout
		}
		return fmt.Errorf("expected handoff check exit 3, got %d: %s", code, msg)
	}
	parsed, err := jsjson.Parse(stdout)
	if err != nil {
		return err
	}
	checks, _ := parsed.(*jsjson.Object).Get("checks").([]any)
	if len(checks) != 2 {
		return fmt.Errorf("expected 2 handoff checks, got %d", len(checks))
	}
	verdicts := []string{
		checks[0].(*jsjson.Object).String("verdict"),
		checks[1].(*jsjson.Object).String("verdict"),
	}
	if !slices.Equal(verdicts, []string{"rejected", "verified"}) {
		return fmt.Errorf("unexpected verdicts: %v", verdicts)
	}
	firstReview, _ := checks[0].(*jsjson.Object).Get("review").(*jsjson.Object)
	firstFindings, _ := firstReview.Get("findings").([]any)
	if len(firstFindings) == 0 {
		return errors.New("expected finding on stale worker")
	}
	firstFinding := firstFindings[0].(*jsjson.Object)
	if firstFinding.String("id") != receiptID {
		return fmt.Errorf("expected finding id %s, got %s", receiptID, firstFinding.String("id"))
	}
	if !staleRefundsProblemRE.MatchString(firstFinding.String("problem")) {
		return fmt.Errorf("unexpected finding problem: %s", firstFinding.String("problem"))
	}
	for index, raw := range checks {
		check := raw.(*jsjson.Object)
		review, _ := check.Get("review").(*jsjson.Object)
		couldNotCheck, _ := review.Get("couldNotCheck").([]any)
		receiptIDs, err := asStringSlice(check.Get("receiptIds"))
		if err != nil {
			return err
		}
		if !slices.Equal(receiptIDs, []string{receiptID}) {
			return fmt.Errorf("unexpected receiptIds on check %d: %v", index, receiptIDs)
		}
		label := "Worker, stale copy reports done"
		if index != 0 {
			label = "Worker, current copy"
		}
		printRow(
			label,
			"test stand-in",
			"1 scoped search/batch",
			"simulated person report",
			check.String("candidateSha"),
			strings.Join(receiptIDs, ", "),
			strconv.Itoa(len(receiptIDs)),
			strconv.Itoa(len(couldNotCheck)),
			"review "+check.String("verdict"),
			jsjson.Stringify(review.Get("elapsedMs"), 0),
			fmt.Sprintf("%d/2048 assignment", len(packets[index])),
		)
	}
	return nil
}

func replayJSON(r gate.Replay) *jsjson.Object {
	obj := jsjson.New(
		"outcome", r.Outcome,
		"tests", r.Tests,
		"skipped", r.Skipped,
		"detail", r.Detail,
	)
	if r.Passed != nil {
		obj.Set("passed", r.Passed)
	}
	if r.FailedAssertions != nil {
		obj.Set("failedAssertions", *r.FailedAssertions)
	}
	if r.CasesBySeed != nil {
		obj.Set("casesBySeed", r.CasesBySeed)
	}
	return obj
}

func storyProofs(root string) error {
	repo, _, remove, err := createShop()
	if err != nil {
		return err
	}
	defer remove()

	original, replacement, healthy, err := admitEnvelopeUpgrade(root, repo)
	if err != nil {
		return err
	}
	if replacement.String("verdict") != "verified" {
		return fmt.Errorf("expected verified replacement, got %s: %s", replacement.String("verdict"), replacement.String("detail"))
	}
	for i, receipt := range []*jsjson.Object{original.Receipt, replacement} {
		start := time.Now()
		report, err := measureProof(root, repo, receipt.String("id"), healthy)
		if err != nil {
			return err
		}
		elapsed := int64(math.Round(float64(time.Since(start).Nanoseconds()) / 1e6))
		results, _ := report.Get("results").([]any)
		unknown := 0
		outcomes := make([]string, len(results))
		for j, raw := range results {
			outcome := raw.(*jsjson.Object).String("outcome")
			outcomes[j] = outcome
			if outcome == "unchecked" {
				unknown++
			}
		}
		caught := report.Get("caught").(int)
		result := fmt.Sprintf("%d/%d caught (code, message) %s", caught, len(results), strings.Join(outcomes, ", "))
		old := i == 0
		label := "Replacement proof"
		confirm := "unshared"
		if old {
			label = "Old proof"
			if original.ConfirmedBy != "" {
				confirm = original.ConfirmedBy
			} else {
				confirm = "-"
			}
		}
		printRow(
			label,
			"current offline replay",
			"-",
			confirm,
			healthy,
			receipt.String("id"),
			"-",
			strconv.Itoa(unknown),
			result,
			strconv.FormatInt(elapsed, 10),
			strconv.Itoa(len(jsjson.Stringify(report, 0))),
		)
	}

	if _, err := run.Git(repo, []string{"switch", "--detach", healthy}, nil); err != nil {
		return err
	}
	sourceBytes, err := os.ReadFile(filepath.Join(repo, filepath.FromSlash(invoiceRel)))
	if err != nil {
		return err
	}
	edited, err := commit(repo, files{invoiceRel: strPtr("// Invoice lookup\n" + string(sourceBytes))}, "Comment only")
	if err != nil {
		return err
	}
	start := time.Now()
	runs, err := memory.Replay(repo, edited, []*jsjson.Object{replacement}, false)
	if err != nil {
		return err
	}
	elapsed := int64(math.Round(float64(time.Since(start).Nanoseconds()) / 1e6))
	runRes := runs[replacement.String("id")]
	unknown := 0
	if runRes.Outcome == "error" {
		unknown = 1
	}
	printRow(
		"Harmless comment",
		"current offline replay",
		"-",
		"unshared",
		edited,
		replacement.String("id"),
		"-",
		strconv.Itoa(unknown),
		runRes.Outcome,
		strconv.FormatInt(elapsed, 10),
		strconv.Itoa(len(jsjson.Stringify(replayJSON(runRes), 0))),
	)
	return nil
}

func runStory() error {
	root, err := repoRoot()
	if err != nil {
		return err
	}
	if err := os.Unsetenv("MEKO_API_KEY"); err != nil {
		return err
	}
	var unavail *meko.MekoUnavailable
	if _, err := meko.FromEnvironment(); !errors.As(err, &unavail) {
		return fmt.Errorf("expected MekoUnavailable without credentials, got %v", err)
	}
	if err := useFixtureDates(); err != nil {
		return err
	}
	printRow(
		"Step",
		"Evidence label",
		"Source of search",
		"Source of confirmation",
		"Commit",
		"Receipt IDs",
		"Eligible rules",
		"Omitted or unknown",
		"Proof result",
		"Elapsed ms",
		"Serialized bytes",
	)
	if err := storyTransfers(root); err != nil {
		return err
	}
	if err := storyHandoff(); err != nil {
		return err
	}
	if err := storyProofs(root); err != nil {
		return err
	}
	fmt.Println("The first two promotions were reported. Owner review came later. Citations cannot establish what caused the edits.")
	fmt.Println("Live access is unavailable in this no-key run. Stand-ins prove neither hosted API-key access nor plugin use with a real model.")
	fmt.Println("The proof comparison covers only these two mutations. The replacement remains local.")
	return nil
}
