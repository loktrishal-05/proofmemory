package cli

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"github.com/loktrishal-05/proofmemory/internal/codemap"
	"github.com/loktrishal-05/proofmemory/internal/counter"
	"github.com/loktrishal-05/proofmemory/internal/gate"
	"github.com/loktrishal-05/proofmemory/internal/jsjson"
	"github.com/loktrishal-05/proofmemory/internal/meko"
	"github.com/loktrishal-05/proofmemory/internal/memory"
	"github.com/loktrishal-05/proofmemory/internal/run"
	"github.com/loktrishal-05/proofmemory/internal/store"
)

func commandMap(repo, id string, values parsedArgs, stdout io.Writer) (int, error) {
	file, err := required(id, "FILE")
	if err != nil {
		return 0, err
	}
	ref := "HEAD"
	if values.hasRef {
		ref = values.ref
	}
	mapped, err := codemap.CodeMap(repo, file, ref)
	if err != nil {
		return 0, err
	}
	if _, err := fmt.Fprintln(stdout, jsjson.Stringify(codeMapJSON(mapped), 0)); err != nil {
		return 1, err
	}
	return 0, nil
}

func commandCounter(repo, id string, values parsedArgs, stdout io.Writer) (int, error) {
	firstPatch := ""
	if len(values.patches) > 0 {
		firstPatch = values.patches[0]
	}
	if _, err := required(firstPatch, "--patch"); err != nil {
		return 0, err
	}
	reqID, err := required(id, "ID")
	if err != nil {
		return 0, err
	}
	ref := "HEAD"
	if values.hasRef {
		ref = values.ref
	}
	report, err := counter.Counter(repo, reqID, values.patches, ref)
	if err != nil {
		return 0, err
	}
	if err := printJSON(stdout, counterJSON(report)); err != nil {
		return 1, err
	}
	hasUnchecked := false
	for _, item := range report.Results {
		if item.Outcome == "survived" {
			return 3, nil
		}
		if item.Outcome == "unchecked" {
			hasUnchecked = true
		}
	}
	if hasUnchecked {
		return 5, nil
	}
	return 0, nil
}

func commandReview(repo string, values parsedArgs, stdout, stderr io.Writer) (int, error) {
	if values.staged && (values.hasBase || len(values.heads) > 0 || values.strict) {
		return 0, &gate.InvalidInput{Message: "Use --staged without --base, --head or --strict"}
	}
	var base, head string
	var err error
	if values.staged {
		base, err = run.ResolveCommit(repo, "HEAD")
		if err != nil {
			return 0, err
		}
		head, err = run.StagedCommit(repo, base)
		if err != nil {
			return 0, err
		}
	} else {
		base, err = required(values.base, "--base")
		if err != nil {
			return 0, err
		}
		headArg := ""
		if len(values.heads) > 0 {
			headArg = values.heads[0]
		}
		head, err = required(headArg, "--head")
		if err != nil {
			return 0, err
		}
	}
	// The hook's index belongs to the pending commit. Review worktrees need their own.
	_ = os.Unsetenv("GIT_INDEX_FILE")
	report, err := memory.Review(repo, base, head, values.strict)
	if err != nil {
		return 0, err
	}
	if err := printJSON(stdout, report); err != nil {
		return 1, err
	}
	findings, _ := report.Get("findings").([]any)
	inconclusive := report.Get("inconclusive") == true
	if values.strict {
		if len(findings) > 0 {
			return 3, nil
		}
		if inconclusive {
			return 5, nil
		}
		return 0, nil
	}
	if inconclusive {
		_, _ = fmt.Fprintln(stderr, "Review inconclusive. No rule reached the second check. See couldNotCheck for base test errors or skips.")
		return 5, nil
	}
	if len(findings) == 0 {
		return 0, nil
	}
	return 3, nil
}

func commandDoctor(repo string, values parsedArgs, stdout io.Writer) (int, error) {
	if !values.rules {
		return runDoctor(repo, stdout)
	}
	ref := "HEAD"
	if values.hasRef {
		ref = values.ref
	}
	states, err := store.ReceiptsOrdered(repo)
	if err != nil {
		return 0, err
	}
	active := memory.ActiveProofs(states)
	runs, err := memory.ReplayProofs(repo, ref, active)
	if err != nil {
		return 0, err
	}
	holds := []any{}
	broken := []any{}
	couldNotCheck := []any{}
	for _, state := range active {
		rid := state.Receipt.String("id")
		ruleKey := state.Receipt.Get("ruleKey")
		claim := state.Receipt.Get("claim")
		result := runs[rid]
		why := result.Detail
		if result.Outcome == "pass" {
			why = "Proof test passed"
		}
		rule := jsjson.New("id", rid, "ruleKey", ruleKey, "claim", claim, "why", why)
		if result.Outcome == "pass" {
			holds = append(holds, rule)
		} else if result.Outcome == "error" {
			couldNotCheck = append(couldNotCheck, rule)
		} else {
			ruleKeyStr := state.Receipt.String("ruleKey")
			rule.Set("nextSteps", []any{
				fmt.Sprintf(`proofmemory revoke %s --reason "Rule no longer holds"`, rid),
				fmt.Sprintf("For a replacement, run proofmemory submit --file decision.json with the same ruleKey (%s).", ruleKeyStr),
			})
			broken = append(broken, rule)
		}
	}
	if err := printJSON(stdout, jsjson.New("ref", ref, "holds", holds, "broken", broken, "couldNotCheck", couldNotCheck)); err != nil {
		return 1, err
	}
	if len(broken) > 0 {
		return 3, nil
	}
	if len(couldNotCheck) > 0 {
		return 5, nil
	}
	return 0, nil
}

func codeMapJSON(r codemap.Result) *jsjson.Object {
	receipts := make([]any, len(r.Receipts))
	for i, rc := range r.Receipts {
		receipts[i] = jsjson.New("id", rc.ID, "ruleKey", rc.RuleKey, "status", rc.Status)
	}
	return jsjson.New(
		"file", r.File,
		"ref", r.Ref,
		"imports", r.Imports,
		"importers", r.Importers,
		"tests", r.Tests,
		"receipts", receipts,
		"note", r.Note,
	)
}

func counterJSON(r counter.Result) *jsjson.Object {
	results := make([]any, len(r.Results))
	for i, item := range r.Results {
		results[i] = jsjson.New("patch", item.Patch, "outcome", item.Outcome, "why", item.Why)
	}
	return jsjson.New("id", r.ID, "ref", r.Ref, "results", results, "note", r.Note)
}

// Runs a real test that tries to break out, instead of trusting that the flags exist.
func checkLimits() (string, error) {
	parent, err := os.MkdirTemp("", "proofmemory-doctor-")
	if err != nil {
		return "", err
	}
	parent, err = filepath.EvalSymlinks(parent)
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(parent)
	probe := `
      import { test } from 'node:test';
      import assert from 'node:assert/strict';
      import { readFileSync, writeFileSync } from 'node:fs';
      import { spawnSync } from 'node:child_process';
      const denied = { code: 'ERR_ACCESS_DENIED' };
      test('limits', () => {
        assert.throws(() => readFileSync(process.execPath), denied);
        assert.throws(() => writeFileSync('x', 'x'), denied);
        assert.throws(() => spawnSync(process.execPath), denied);
      });`
	if err := os.WriteFile(filepath.Join(parent, "probe.test.mjs"), []byte(probe), 0666); err != nil {
		return "", err
	}
	result := run.RunTests(parent, []string{"probe.test.mjs"}, 1)
	if result.Outcome == "pass" {
		return "ok", nil
	}
	return "failed: " + result.Detail, nil
}

const nodeInstallHint = "Install Node.js 22.18+ and make sure it is on PATH."

var nodeVersionPattern = regexp.MustCompile(`^v([0-9]+)\.([0-9]+)\.[0-9]+(?:[-+].*)?$`)

func supportedNodeVersion(version string) bool {
	parts := nodeVersionPattern.FindStringSubmatch(version)
	if parts == nil {
		return false
	}
	major, majorErr := strconv.Atoi(parts[1])
	minor, minorErr := strconv.Atoi(parts[2])
	return majorErr == nil && minorErr == nil && (major > 22 || major == 22 && minor >= 18)
}

func runDoctor(repo string, out io.Writer) (int, error) {
	chain, err := store.Audit(repo, nil)
	if err != nil {
		return 0, err
	}
	nodeVer, nodeErr := run.NodeVersion()
	nodeOK := nodeErr == nil && supportedNodeVersion(nodeVer)
	network := run.TestNetworkState(nodeVer)
	if nodeErr != nil {
		nodeVer = "failed: Could not run node --version. " + nodeInstallHint
	} else if !nodeOK {
		nodeVer = "failed: Node.js version is unsupported or could not be determined. " + nodeInstallHint
	}
	ledgerText := fmt.Sprintf("ok, %d records", len(chain.Records))
	if !chain.OK {
		ledgerText = fmt.Sprintf("failed at line %d: %s", chain.FirstBadSeq, chain.Reason)
	}
	limits := "not checked"
	if nodeOK {
		limits, err = checkLimits()
		if err != nil {
			return 0, err
		}
		if limits != "ok" {
			limits += ". " + nodeInstallHint
		}
	}
	report := jsjson.New(
		"node", nodeVer,
		"repository", "ok",
		"ledger", ledgerText,
		"testLimits", limits,
		"network", network,
	)
	code := 0
	if !nodeOK || !chain.OK || limits != "ok" {
		code = 1
	}
	mekoText := "ok"
	client, err := meko.FromEnvironment()
	if err != nil {
		mekoText = "failed: " + err.Error()
	} else {
		problems, checkErr := client.CheckTools()
		if checkErr != nil {
			mekoText = "failed: " + checkErr.Error()
		} else if len(problems) > 0 {
			mekoText = "failed: " + strings.Join(problems, "; ")
		}
	}
	report.Set("meko", mekoText)
	if mekoText != "ok" && code == 0 {
		code = 4
	}
	if err := printJSON(out, report); err != nil {
		return 1, err
	}
	return code, nil
}
