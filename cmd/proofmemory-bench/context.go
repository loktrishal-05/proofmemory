package main

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	contextfit "github.com/loktrishal-05/proofmemory/internal/context"
	"github.com/loktrishal-05/proofmemory/internal/jsjson"
	"github.com/loktrishal-05/proofmemory/internal/ledger"
	"github.com/loktrishal-05/proofmemory/internal/memory"
	"github.com/loktrishal-05/proofmemory/internal/run"
)

var sessionFileRE = regexp.MustCompile(`^\d+-.*\.json$`)

// runContextReplay ports benchmark/context.ts: offline replay of saved search answers.
func runContextReplay(repo string, stdout io.Writer) error {
	sessions := filepath.Join(repo, "results", "transfer")
	commit, err := run.ResolveCommit(repo, "HEAD")
	if err != nil {
		return err
	}
	// The saved sessions cite the first error rule, so replay them in a
	// temporary clone with the ledger from before it was replaced.
	clone, err := os.MkdirTemp("", "context-replay-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(clone)
	if _, err := run.Git(repo, []string{"clone", "-q", "--", repo, clone}, nil); err != nil {
		return err
	}
	data, err := os.ReadFile(filepath.Join(repo, ".proofmemory", "ledger.jsonl"))
	if err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(clone, ".proofmemory", "ledger.jsonl"), ledger.BeforeReplacement(data), 0644); err != nil {
		return err
	}
	repo = clone
	entries, err := os.ReadDir(sessions)
	if err != nil {
		return err
	}
	fullBytes := 0
	briefBytes := 0
	rulesCount := 0
	excerpts := 0
	cancelled := 0
	responses := []any{}
	recordedProviderUsage := []any{}

	for _, entry := range entries {
		name := entry.Name()
		if !sessionFileRE.MatchString(name) {
			continue
		}
		raw, err := os.ReadFile(filepath.Join(sessions, name))
		if err != nil {
			return err
		}
		parsed, err := jsjson.Parse(jsjson.DecodeBytes(raw))
		if err != nil {
			return err
		}
		session, ok := parsed.(*jsjson.Object)
		if !ok || session == nil {
			return fmt.Errorf("expected JSON object in %s", name)
		}
		usageEntry := jsjson.New("file", name)
		if u, ok := session.Get("usage").(*jsjson.Object); ok && u != nil {
			for _, k := range u.Keys(false) {
				usageEntry.Set(k, u.Get(k))
			}
		}
		recordedProviderUsage = append(recordedProviderUsage, usageEntry)

		toolCalls, _ := session.Get("toolCalls").([]any)
		for _, tcRaw := range toolCalls {
			call, ok := tcRaw.(*jsjson.Object)
			if !ok || call == nil {
				continue
			}
			if !strings.HasSuffix(call.String("tool"), "recall_decisions") {
				continue
			}
			if call.String("status") == "failed" {
				cancelled++
				continue
			}
			input, _ := call.Get("input").(*jsjson.Object)
			mekoAnswer := input.Get("mekoAnswer")
			full, err := memory.Recall(repo, mekoAnswer, "HEAD", memory.RecallOpts{})
			if err != nil {
				return err
			}
			brief, err := memory.Recall(repo, mekoAnswer, "HEAD", memory.RecallOpts{Brief: true})
			if err != nil {
				return err
			}
			fullRules, _ := full.Get("rules").([]any)
			briefExpectedRules := make([]any, len(fullRules))
			fullIDs := make([]any, len(fullRules))
			for i, rRaw := range fullRules {
				r := rRaw.(*jsjson.Object)
				briefExpectedRules[i] = jsjson.New(
					"id", r.Get("id"),
					"ruleKey", r.Get("ruleKey"),
					"claim", r.Get("claim"),
					"paths", r.Get("paths"),
				)
				fullIDs[i] = r.Get("id")
			}
			expectedBrief := jsjson.New()
			for _, k := range full.Keys(false) {
				expectedBrief.Set(k, full.Get(k))
			}
			expectedBrief.Set("commit", commit)
			expectedBrief.Set("rules", briefExpectedRules)
			if jsjson.CanonicalJSON(brief) != jsjson.CanonicalJSON(expectedBrief) {
				return fmt.Errorf("brief recall mismatch for %s", name)
			}
			if omitted, ok := full.Get("omitted").([]any); !ok || len(omitted) != 0 {
				return fmt.Errorf("expected empty omitted list for %s", name)
			}
			if omittedStd, ok := full.Get("omittedStandards").(float64); !ok || omittedStd != 0 {
				return fmt.Errorf("expected omittedStandards 0 for %s", name)
			}
			outParsed, err := jsjson.Parse(call.String("output"))
			if err != nil {
				return err
			}
			outObj, ok := outParsed.(*jsjson.Object)
			if !ok || outObj == nil {
				return fmt.Errorf("expected JSON object in tool output for %s", name)
			}
			outRules, _ := outObj.Get("rules").([]any)
			outIDs := make([]any, len(outRules))
			for i, rRaw := range outRules {
				outIDs[i] = rRaw.(*jsjson.Object).Get("id")
			}
			if jsjson.CanonicalJSON(fullIDs) != jsjson.CanonicalJSON(outIDs) {
				return fmt.Errorf("rule ID mismatch for %s", name)
			}
			fullSize := len(jsjson.UTF8(contextfit.SerializeRecall(full)))
			briefSize := len(jsjson.UTF8(contextfit.SerializeRecall(brief)))
			responses = append(responses, jsjson.New("file", name, "fullBytes", float64(fullSize), "briefBytes", float64(briefSize)))
			fullBytes += fullSize
			briefBytes += briefSize
			rulesCount += len(fullRules)
			approved, _ := full.Get("approvedStandards").([]any)
			unverified, _ := full.Get("unverifiedGuidance").([]any)
			excerpts += len(approved) + len(unverified)
		}
	}
	if fullBytes <= 0 {
		return errors.New("expected positive fullBytes")
	}
	reductionPercent := 100 * (1 - float64(briefBytes)/float64(fullBytes))
	summary := jsjson.New(
		"commit", commit,
		"recallResponseTraffic", jsjson.New(
			"responses", responses,
			"cancelled", float64(cancelled),
			"rules", float64(rulesCount),
			"excerpts", float64(excerpts),
			"fullBytes", float64(fullBytes),
			"briefBytes", float64(briefBytes),
			"reductionPercent", reductionPercent,
		),
		"recordedProviderUsage", recordedProviderUsage,
		"newProviderUsage", nil,
	)
	if _, err := fmt.Fprintln(stdout, jsjson.Stringify(summary, 2)); err != nil {
		return err
	}
	if reductionPercent < 25 {
		return errors.New("Combined recall responses must be at least 25% smaller")
	}
	return nil
}
