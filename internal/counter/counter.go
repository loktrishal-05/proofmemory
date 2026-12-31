// Package counter checks candidate changes against a saved proof.
package counter

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/loktrishal-05/proofmemory/internal/gate"
	"github.com/loktrishal-05/proofmemory/internal/jsjson"
	"github.com/loktrishal-05/proofmemory/internal/run"
	"github.com/loktrishal-05/proofmemory/internal/safepath"
	"github.com/loktrishal-05/proofmemory/internal/store"
)

var unsafePath = regexp.MustCompile("[\\\\:]|[. ](?:/|$)")

type PatchResult struct {
	Patch   string `json:"patch"`
	Outcome string `json:"outcome"`
	Why     string `json:"why"`
}

type Result struct {
	ID      string        `json:"id"`
	Ref     string        `json:"ref"`
	Results []PatchResult `json:"results"`
	Note    string        `json:"note"`
}

func Counter(repo, id string, patches []string, ref string) (Result, error) {
	found, err := store.Receipts(repo)
	if err != nil {
		return Result{}, err
	}
	state := found[id]
	if state == nil || (state.Status != "verified" && state.Status != "shared") || !hasTests(state.Receipt) {
		return Result{}, &gate.InvalidInput{Message: "Expected a verified or shared receipt with a proof test: " + id}
	}
	receipt := state.Receipt
	commit, err := run.ResolveCommit(repo, ref)
	if err != nil {
		return Result{}, err
	}
	baseline, err := run.WithWorktree(repo, commit, func(dir string) (gate.Replay, error) {
		return gate.RunProof(dir, receipt, gate.ReplayNormally)
	})
	if err != nil {
		baseline = gate.Replay{}
	}
	results, _ := run.MapLimit(patches, func(patch string) (PatchResult, error) {
		if baseline.Outcome != "pass" {
			detail := baseline.Detail
			if detail == "" {
				detail = "could not run"
			}
			return PatchResult{patch, "unchecked", "Unpatched proof did not pass: " + detail}, nil
		}
		return checkPatch(repo, commit, patch, receipt), nil
	})
	return Result{id, ref, results, "Caught patches do not prove the whole claim."}, nil
}

func hasTests(receipt *jsjson.Object) bool {
	switch tests := receipt.Get("tests").(type) {
	case []any:
		return len(tests) > 0
	case string:
		return len(tests) > 0
	}
	return false
}

func checkPatch(repo, commit, patch string, receipt *jsjson.Object) PatchResult {
	result, err := run.WithWorktree(repo, commit, func(dir string) (PatchResult, error) {
		why, err := applyCounterexample(dir, patch, receipt)
		if err != nil {
			return PatchResult{}, err
		}
		if why != "" {
			return PatchResult{patch, "unchecked", why}, nil
		}
		replay, err := gate.RunProof(dir, receipt, gate.ReplayCounter)
		if err != nil {
			return PatchResult{}, err
		}
		outcome := "unchecked"
		switch replay.Outcome {
		case "pass":
			outcome = "survived"
		case "fail":
			outcome = "caught"
		}
		why = replay.Detail
		if why == "" {
			why = "The proof test passed"
		}
		return PatchResult{patch, outcome, why}, nil
	})
	if err != nil {
		return PatchResult{patch, "unchecked", "Could not safely check out the patch or run the proof test"}
	}
	return result
}

func regularMode(mode string) bool {
	return mode == "000000" || mode == "100644" || mode == "100755"
}

func applyCounterexample(dir, patch string, receipt *jsjson.Object) (string, error) {
	objects := dir + ".objects"
	if err := os.Mkdir(objects, 0777); err != nil {
		return "", err
	}
	alternates, err := run.Git(dir, []string{"rev-parse", "--path-format=absolute", "--git-path", "objects"}, nil)
	if err != nil {
		return "", err
	}
	env := append(os.Environ(), "GIT_OBJECT_DIRECTORY="+objects, "GIT_ALTERNATE_OBJECT_DIRECTORIES="+jsjson.TrimSpace(alternates))
	path, err := filepath.Abs(patch)
	if err != nil {
		return "", err
	}
	if err := gate.ApplyDiff(dir, path, "--cached", env); err != nil {
		return "The patch could not be read or does not apply", nil
	}
	changes, err := gate.StagedChanges(dir, env)
	if err != nil {
		return "", err
	}
	if len(changes) == 0 {
		return "The patch makes no changes", nil
	}
	tests, err := gate.ReceiptTests(receipt)
	if err != nil {
		return "", err
	}
	for _, change := range changes {
		path := change.Path
		if !regularMode(change.Mode) || !regularMode(change.OldMode) || gate.IsProtected(path) || unsafePath.MatchString(path) {
			return "The patch touches an unsafe or protected path", nil
		}
		if _, err := safepath.SafePath(dir, path); err != nil {
			return "", err
		}
		for _, test := range tests {
			if strings.ToLower(test.Path) == strings.ToLower(path) {
				return "The patch changes the proof test", nil
			}
		}
	}
	var files []string
	for _, change := range changes {
		if change.Status == "D" {
			target, err := safepath.SafePath(dir, change.Path)
			if err != nil {
				return "", err
			}
			if err := os.Remove(target); err != nil {
				return "", err
			}
		} else {
			files = append(files, change.Path)
		}
	}
	if len(files) > 0 {
		_, err := run.Git(dir, append([]string{"checkout-index", "--force", "--"}, files...), env)
		return "", err
	}
	return "", nil
}
