package continuation

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/loktrishal-05/proofmemory/cmd/proofmemory-bench/agents"
	"github.com/loktrishal-05/proofmemory/internal/jsjson"
)

var helpers = map[Scenario]string{
	Dispatch: "export const depot = value => value.trim().toUpperCase();",
	Receipts: "export const currency = value => value.trim().toLowerCase();",
	Digest:   "export const email = value => value.trim().toLowerCase();",
}

// Deliberately incomplete answers. The rehearsal exercises failures as well as passes.
var completions = map[Scenario]string{
	Dispatch: "export const select = rows => rows.map(row => row.id);",
	Receipts: "export const total = rows => rows.reduce((sum, row) => sum + row.cents, 0);",
	Digest:   "export const recipients = rows => rows.map(row => email(row.email));",
}

func FakeAgent(repo string, task Scenario, agent agents.Agent, prompt string, first bool) (agents.ProcessResult, error) {
	began := time.Now()
	file := filepath.Join(repo, "work.mjs")
	raw, err := os.ReadFile(file)
	if err != nil {
		return agents.ProcessResult{}, err
	}
	original := jsjson.DecodeBytes(raw)
	change := completions[task]
	if first {
		change = helpers[task]
	}
	if err := os.WriteFile(file, []byte(original+change+"\n"), 0o644); err != nil {
		return agents.ProcessResult{}, err
	}
	if first {
		// The stand-in can only record what it sees in the prompt and its own edit.
		var goal string
		for _, line := range strings.Split(prompt, "\n") {
			if strings.HasPrefix(line, "Person: ") {
				goal = strings.TrimPrefix(line, "Person: ")
				break
			}
		}
		parts := strings.SplitN(original, " and ", 2)
		remaining := ""
		if len(parts) > 1 {
			remaining = strings.SplitN(parts[1], "\n", 2)[0]
		}
		cmds := [][]string{
			{"show"},
			{"goal", goal},
			{"add", "done", change, "--agent", string(agent)},
			{"add", "next", remaining, "--agent", string(agent)},
		}
		for _, args := range cmds {
			argv := append([]string{cliPath(filepath.Dir(repo)), "brief"}, args...)
			res := agents.Start(argv, repo, "", nil, agents.DefaultLimit)
			if res.Code == nil || *res.Code != 0 {
				return agents.ProcessResult{}, errors.New(res.Stderr)
			}
		}
	}
	var output string
	if agent == agents.Claude {
		output = jsjson.Stringify(jsjson.New("result", change), 0)
	} else {
		output = jsjson.Stringify(jsjson.New(
			"type", "item.completed",
			"item", jsjson.New("type", "agent_message", "text", change),
		), 0)
	}
	zero := 0
	return agents.ProcessResult{
		Code:     &zero,
		Output:   output,
		Stderr:   "",
		TimedOut: false,
		Seconds:  time.Since(began).Seconds(),
	}, nil
}
