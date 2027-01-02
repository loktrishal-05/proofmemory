package main

import (
	"path"
	"strings"
	"testing"

	"github.com/loktrishal-05/proofmemory/cmd/proofmemory-bench/setup"
	"github.com/loktrishal-05/proofmemory/cmd/proofmemory-bench/tasks"
)

// Both the old and the current claim of every task must pass the gate, and differ.
func TestRound4ClaimsWereProven(t *testing.T) {
	built, err := setup.BuildRepo(4)
	if err != nil {
		t.Fatal(err)
	}
	defer built.Remove()
	if len(built.Memories) != 2*len(tasks.Round4) {
		t.Fatalf("memories = %d", len(built.Memories))
	}
	for _, m := range built.Memories {
		if !m.Proven {
			t.Errorf("%s: %s %s", m.RuleKey, m.Verdict, m.Detail)
		}
	}
	for _, task := range tasks.Round4 {
		if path.Dir(task.Target) != path.Dir(task.Module) || strings.Contains(task.Prompt, task.Rule.Claim) {
			t.Errorf("%s: bad target or a prompt that gives the rule away", task.ID)
		}
	}
}
