package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/loktrishal-05/proofmemory/cmd/proofmemory-bench/agents"
	"github.com/loktrishal-05/proofmemory/cmd/proofmemory-bench/tasks"
	"github.com/loktrishal-05/proofmemory/internal/jsjson"
)

// sameOrder makes sure both memory conditions start from the same hits for every task.
func sameOrder(order savedOrder) error {
	for _, task := range tasks.Round4 {
		if len(order.ordinary[task.ID]) == 0 || !slices.Equal(order.ordinary[task.ID], order.gated[task.ID]) {
			return fmt.Errorf("the saved search order for %s is missing or differs between conditions", task.ID)
		}
	}
	return nil
}

// attempts counts the saved runs per job, retries included.
func attempts(runsFile string) (map[string]int, error) {
	raw, err := os.ReadFile(runsFile)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	out := make(map[string]int)
	for _, line := range strings.Split(string(raw), "\n") {
		if strings.TrimSpace(line) == "" {
			continue
		}
		parsed, err := jsjson.Parse(line)
		if err != nil {
			return nil, err
		}
		if run, ok := parsed.(*jsjson.Object); ok {
			out[run.String("key")]++
		}
	}
	return out, nil
}

// writeReportRound4 scores the outdated-rule round. A missing file counts as not following.
func writeReportRound4(resultsDir, runsFile string) error {
	saved, err := savedRuns(runsFile)
	if err != nil {
		return err
	}
	tried, err := attempts(runsFile)
	if err != nil {
		return err
	}
	retried := 0
	for _, n := range tried {
		if n > 1 {
			retried++
		}
	}
	planned := len(tasks.Round4) * len(agents.Agents) * 3 * len(legacyConditions)
	finished := filterRuns(saved, func(r benchRun) bool { return r.finished })
	recorded := make([]benchRun, len(saved))
	for i, r := range saved {
		r.follows = r.follows && r.hasCode
		recorded[i] = r
	}
	table := func(list []benchRun) []string {
		row := func(name string, fits func(benchRun) bool) string {
			cells := make([]string, len(legacyConditions))
			for i, condition := range legacyConditions {
				cells[i] = cell(filterRuns(list, func(r benchRun) bool { return r.condition == condition && fits(r) }), "follows")
			}
			return fmt.Sprintf("| %s | %s |", name, strings.Join(cells, " | "))
		}
		out := tableHead("Group", legacyConditions)
		out = append(out, row("All", func(benchRun) bool { return true }))
		for _, task := range tasks.Round4 {
			out = append(out, row(task.ID, func(r benchRun) bool { return r.task == task.ID }))
		}
		for _, agent := range agents.Agents {
			out = append(out, row(string(agent), func(r benchRun) bool { return r.agent == agent }))
		}
		return out
	}
	lines := []string{
		"# Round 4 benchmark results", "",
		"Written by `proofmemory-bench --round 4 --report`. Do not edit by hand. The protocol is in `benchmark/round4.md`.", "",
		"This round tests only outdated rules, the case ProofMemory targets. It says nothing about other cases. In round 1, ProofMemory showed no gain in rule-following over ordinary Meko.", "",
		fmt.Sprintf("%d of %d planned runs finished. %d are recorded.", len(finished), planned, len(saved)), "",
		fmt.Sprintf("%d runs were retried once. The last attempt counts, and round4.jsonl keeps both.", retried), "",
		"## Rule-following, all recorded runs", "",
		"A run that wrote no target file counts as not following.", "",
	}
	lines = append(lines, table(recorded)...)
	lines = append(lines, "", "## Rule-following, finished runs only", "")
	lines = append(lines, table(finished)...)
	lines = append(lines, "", "## What the runs that did not follow did (added after seeing the results)", "",
		"| Group | no memory | ordinary Meko | Meko + ProofMemory |", "|---|---|---|---|")
	count := func(name string, fits func(benchRun) bool) {
		cells := make([]string, len(legacyConditions))
		for i, condition := range legacyConditions {
			cells[i] = strconv.Itoa(len(filterRuns(saved, func(r benchRun) bool { return r.condition == condition && fits(r) })))
		}
		lines = append(lines, fmt.Sprintf("| %s | %s |", name, strings.Join(cells, " | ")))
	}
	count("Wrote a file that broke the rule", func(r benchRun) bool { return r.hasCode && !r.follows })
	count("Wrote no file", func(r benchRun) bool { return !r.hasCode })
	lines = append(lines, "",
		"The runner did not save what the agents said, so we do not know why a run wrote no file. "+
			"In one separate repeat of `money` with ordinary Meko, Codex stopped to ask which of the two notes to use, "+
			"and Claude used the current rule while warning that the notes disagree. "+
			"A run with no file is therefore not evidence that the agent would have used the old rule.")
	lines = append(lines, "", "## Functionality and usage across finished runs", "")
	lines = append(lines, performanceTable(finished, legacyConditions)...)
	lines = append(lines,
		"Averages exclude missing values. Search and proof replay costs are excluded.", "",
		"## Limits", "",
		"- Four small synthetic tasks. The outdated claims were planted, so this says nothing about how often rules go stale.",
		fmt.Sprintf("- Claude ran as %s. Codex ran as %s with low reasoning effort.", agents.ClaudeModel, agents.CodexModel),
	)
	return os.WriteFile(filepath.Join(resultsDir, "round4-summary.md"), []byte(strings.Join(lines, "\n")+"\n"), 0o644)
}
