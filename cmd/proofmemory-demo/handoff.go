// Only the temporary shop gets a receipt.
package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"

	"github.com/loktrishal-05/proofmemory/internal/gate"
	"github.com/loktrishal-05/proofmemory/internal/handoff"
	"github.com/loktrishal-05/proofmemory/internal/jsjson"
	"github.com/loktrishal-05/proofmemory/internal/run"
)

var handlerSourceRE = regexp.MustCompile(`src/api/\w+\.js`)

// Each worker gets the repository and one serialized assignment, no other task context.
func worker(repo, packet, sourceRef string) (*jsjson.Object, error) {
	parsed, err := jsjson.Parse(packet)
	if err != nil {
		return nil, err
	}
	assignment, ok := parsed.(*jsjson.Object)
	if !ok || assignment == nil {
		return nil, errors.New("assignment must be a JSON object")
	}
	digest := assignment.String("digest")
	baseSha := assignment.String("baseSha")
	goal := assignment.String("goal")
	paths, err := asStringSlice(assignment.Get("paths"))
	if err != nil || len(paths) == 0 {
		return nil, errors.New("assignment must include a target path")
	}
	source := handlerSourceRE.FindString(goal)
	if source == "" {
		return nil, errors.New("The goal must name the handler to copy")
	}
	target := paths[0]
	candidateSha, err := run.WithWorktree(repo, baseSha, func(dir string) (string, error) {
		if sourceRef != "" {
			if _, err := run.Git(dir, []string{"restore", "--source", sourceRef, "--", source}, nil); err != nil {
				return "", err
			}
		}
		data, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(source)))
		if err != nil {
			return "", err
		}
		if err := os.WriteFile(filepath.Join(dir, filepath.FromSlash(target)), data, 0o644); err != nil {
			return "", err
		}
		if _, err := run.Git(dir, []string{"add", "--", target}, nil); err != nil {
			return "", err
		}
		return run.StagedCommit(dir, baseSha)
	})
	if err != nil {
		return nil, err
	}
	if _, err := run.Git(repo, []string{"branch", "worker-" + digest, candidateSha}, nil); err != nil {
		return nil, err
	}
	return jsjson.New(
		"digest", digest,
		"candidateSha", candidateSha,
		"citations", assignment.Get("receiptIds"),
		"outstanding", []any{},
	), nil
}

func prepareHandoff(repo, base string) (*jsjson.Object, []any, error) {
	decision, err := decide(repo, base, goodChange, nil)
	if err != nil {
		return nil, nil, err
	}
	receipt, err := gate.Submit(repo, decision)
	if err != nil {
		return nil, nil, err
	}
	if receipt.String("verdict") != "verified" {
		return nil, nil, fmt.Errorf("expected verified receipt, got %s: %s", receipt.String("verdict"), receipt.String("detail"))
	}
	if _, err := commit(repo, goodChange, "Use coded errors"); err != nil {
		return nil, nil, err
	}
	names := []string{"refunds", "returns"}
	tasks := make([]any, len(names))
	for i, name := range names {
		tasks[i] = jsjson.New(
			"goal", fmt.Sprintf("Add a %s handler by copying src/api/orders.js.", name),
			"paths", []any{fmt.Sprintf("src/api/%s.js", name)},
			"acceptanceCriteria", []any{"Return the ID on success and an error with code and message for a missing ID."},
			"receiptIds", []any{receipt.Get("id")},
		)
	}
	return receipt, tasks, nil
}

func runHandoff() error {
	repo, base, remove, err := createShop()
	if err != nil {
		return err
	}
	defer remove()

	_, tasks, err := prepareHandoff(repo, base)
	if err != nil {
		return err
	}
	assignments, err := handoff.CreateHandoff(repo, tasks, "HEAD", nil)
	if err != nil {
		return err
	}
	packets := make([]string, len(assignments))
	assignmentsAny := make([]any, len(assignments))
	resultsAny := make([]any, len(assignments))
	heads := make([]string, len(assignments))
	bytesList := make([]any, len(assignments))
	for i, task := range assignments {
		packets[i] = jsjson.Stringify(task, 0)
		assignmentsAny[i] = task
		res, err := worker(repo, packets[i], "")
		if err != nil {
			return err
		}
		resultsAny[i] = res
		heads[i] = "worker-" + task.String("digest")
		size := len(packets[i])
		if size > 2048 {
			return fmt.Errorf("assignment packet %d exceeds 2048 bytes: %d", i, size)
		}
		bytesList[i] = size
	}
	report, err := handoff.CheckHandoff(repo, assignmentsAny, resultsAny, heads, "HEAD", nil)
	if err != nil {
		return err
	}
	if report.String("verdict") != "verified" {
		return fmt.Errorf("expected verified handoff, got %s", report.String("verdict"))
	}
	checks, _ := report.Get("checks").([]any)
	for _, raw := range checks {
		check := raw.(*jsjson.Object)
		paths, err := asStringSlice(check.Get("paths"))
		if err != nil || len(paths) == 0 {
			return errors.New("handoff check missing paths")
		}
		shown, err := run.Git(repo, []string{"show", check.String("candidateSha") + ":" + paths[0]}, nil)
		if err != nil {
			return err
		}
		if shown != *goodChange["src/api/orders.js"] {
			return fmt.Errorf("unexpected handler contents at %s:%s", check.String("candidateSha"), paths[0])
		}
	}
	out := jsjson.New("bytes", bytesList)
	for _, key := range report.Keys(false) {
		out.Set(key, report.Get(key))
	}
	fmt.Println(jsjson.Stringify(out, 2))
	return nil
}
