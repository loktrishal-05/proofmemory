// Only the disposable shop receives a new receipt.
package main

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/loktrishal-05/proofmemory/internal/counter"
	"github.com/loktrishal-05/proofmemory/internal/jsjson"
	"github.com/loktrishal-05/proofmemory/internal/store"
)

func measureProof(root, repo, id, healthy string) (*jsjson.Object, error) {
	found, err := store.Receipts(repo)
	if err != nil {
		return nil, err
	}
	state := found[id]
	if state == nil {
		return nil, fmt.Errorf("missing receipt %s", id)
	}
	patches := []string{removeCodePath(root), removeMessagePath(root)}
	res, err := counter.Counter(repo, id, patches, healthy)
	if err != nil {
		return nil, err
	}
	caught := 0
	results := make([]any, len(res.Results))
	for i, item := range res.Results {
		if item.Outcome == "caught" {
			caught++
		}
		results[i] = jsjson.New(
			"patch", filepath.Base(item.Patch),
			"outcome", item.Outcome,
			"why", item.Why,
		)
	}
	return jsjson.New(
		"id", id,
		"status", state.Status,
		"caught", caught,
		"results", results,
		"note", res.Note,
	), nil
}

func proofUpgrade(root string) (*jsjson.Object, error) {
	repo, _, remove, err := createShop()
	if err != nil {
		return nil, err
	}
	defer remove()

	original, replacement, healthy, err := admitEnvelopeUpgrade(root, repo)
	if err != nil {
		return nil, err
	}
	if replacement.String("verdict") != "verified" {
		return nil, fmt.Errorf("expected verified replacement, got %s: %s", replacement.String("verdict"), replacement.String("detail"))
	}
	originalReport, err := measureProof(root, repo, original.Receipt.String("id"), healthy)
	if err != nil {
		return nil, err
	}
	replacementReport, err := measureProof(root, repo, replacement.String("id"), healthy)
	if err != nil {
		return nil, err
	}
	evidence, _ := replacement.Get("evidence").(*jsjson.Object)
	return jsjson.New(
		"ruleKey", replacement.Get("ruleKey"),
		"baseline", filepath.Base(removeMessagePath(root)),
		"admission", evidence.Get("replacement"),
		"mutations", 2,
		"original", originalReport,
		"replacement", replacementReport,
	), nil
}

// Stable fixture commits make the replacement receipt ID reproducible.
func useFixtureDates() error {
	const date = "2026-12-30T00:00:00Z"
	if err := os.Setenv("GIT_AUTHOR_DATE", date); err != nil {
		return err
	}
	return os.Setenv("GIT_COMMITTER_DATE", date)
}

func runUpgrade() error {
	root, err := repoRoot()
	if err != nil {
		return err
	}
	if err := useFixtureDates(); err != nil {
		return err
	}
	reportObj, err := proofUpgrade(root)
	if err != nil {
		return err
	}
	report := jsjson.Stringify(reportObj, 2)
	outPath := filepath.Join(root, "results", "transfer", "proof-upgrade.json")
	if err := os.WriteFile(outPath, []byte(report+"\n"), 0o644); err != nil {
		return err
	}
	fmt.Println(report)
	return nil
}
