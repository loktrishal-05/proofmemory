package cli

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/loktrishal-05/proofmemory/internal/brief"
	"github.com/loktrishal-05/proofmemory/internal/gate"
	"github.com/loktrishal-05/proofmemory/internal/handoff"
	"github.com/loktrishal-05/proofmemory/internal/jsjson"
	"github.com/loktrishal-05/proofmemory/internal/mcp"
	"github.com/loktrishal-05/proofmemory/internal/stats"
)

func commandStats(repo string, stdout io.Writer) (int, error) {
	summary, err := stats.Show(repo)
	if err != nil {
		return 0, err
	}
	return 0, json.NewEncoder(stdout).Encode(summary)
}

func commandResume(repo string, values parsedArgs, stdout io.Writer) (int, error) {
	budget, err := byteBudget("max-bytes", values.maxBytes, values.hasMaxBytes)
	if err != nil {
		return 0, err
	}
	result, err := brief.Resume(repo, values.since, budget)
	if err != nil {
		return 0, err
	}
	_, err = io.WriteString(stdout, result.Text)
	return result.Code, err
}

func commandBrief(repo, id string, values parsedArgs, stdout io.Writer) (int, error) {
	var value, text string
	if len(values.positionals) > 2 {
		value = values.positionals[2]
	}
	if len(values.positionals) > 3 {
		text = values.positionals[3]
	}
	switch id {
	case "goal":
		goalText, err := required(value, "TEXT")
		if err != nil {
			return 0, err
		}
		entryID, err := brief.SetGoal(repo, goalText, values.paths, values.replace)
		if err != nil {
			return 0, err
		}
		// The goal is already stored, so failure to print its ID cannot undo it.
		_, _ = fmt.Fprintln(stdout, entryID)
		return 0, nil
	case "add":
		kind, err := required(value, "KIND")
		if err != nil {
			return 0, err
		}
		noteText, err := required(text, "TEXT")
		if err != nil {
			return 0, err
		}
		agent := "cli"
		if values.hasAgent {
			agent = values.agent
		}
		entryID, err := brief.AddNote(repo, kind, noteText, agent, values.goalID)
		if err != nil {
			return 0, err
		}
		// The note is already stored, so failure to print its ID cannot undo it.
		_, _ = fmt.Fprintln(stdout, entryID)
		return 0, nil
	case "close":
		targetID, err := required(value, "ID")
		if err != nil {
			return 0, err
		}
		entryID, err := brief.CloseNote(repo, targetID, "cli", values.goalID)
		if err != nil {
			return 0, err
		}
		// The close is already stored, so failure to print its ID cannot undo it.
		_, _ = fmt.Fprintln(stdout, entryID)
		return 0, nil
	case "show":
		budget, err := byteBudget("max-bytes", values.maxBytes, values.hasMaxBytes)
		if err != nil {
			return 0, err
		}
		output, err := brief.ShowBrief(repo, budget)
		if err != nil {
			return 0, err
		}
		_, _ = io.WriteString(stdout, output)
		return 0, nil
	case "check":
		result, err := brief.CheckBrief(repo)
		if err != nil {
			return 0, err
		}
		_, _ = io.WriteString(stdout, result.Output)
		if len(result.Outside) > 0 {
			return 3, nil
		}
		return 0, nil
	}
	return 0, &gate.InvalidInput{Message: "Use brief goal, add, close, show or check"}
}

func commandHandoff(repo, id string, values parsedArgs, stdout io.Writer) (int, error) {
	if id != "create" && id != "check" {
		return 0, &gate.InvalidInput{Message: "Use handoff create or handoff check"}
	}
	file, err := required(values.file, "--file")
	if err != nil {
		return 0, err
	}
	tasks, err := readJSON(file, file, 0)
	if err != nil {
		return 0, err
	}
	base := "HEAD"
	if values.hasBase {
		base = values.base
	}
	if id == "create" {
		var query *string
		if values.hasQuery {
			q := values.query
			query = &q
		}
		assignments, err := handoff.CreateHandoff(repo, tasks, base, query)
		if err != nil {
			return 0, err
		}
		if _, err := fmt.Fprintln(stdout, jsjson.Stringify(assignments, 0)); err != nil {
			return 1, err
		}
		return 0, nil
	}
	resultsFile, err := required(values.results, "--results")
	if err != nil {
		return 0, err
	}
	results, err := readJSON(resultsFile, resultsFile, 0)
	if err != nil {
		return 0, err
	}
	report, err := handoff.CheckHandoff(repo, tasks, results, values.heads, base, values.resolves)
	if err != nil {
		return 0, err
	}
	if err := printJSON(stdout, report); err != nil {
		return 1, err
	}
	return verdictCode(report.String("verdict")), nil
}

func commandHook(repo, id string, values parsedArgs, stdout io.Writer) (int, error) {
	if id != "install" || len(values.positionals) != 2 {
		return 0, &gate.InvalidInput{Message: "Usage: proofmemory hook install"}
	}
	// Our git helper disables hooks, so ask Git directly for the configured path.
	cmd := exec.Command("git", "rev-parse", "--path-format=absolute", "--git-path", "hooks/pre-commit")
	cmd.Dir = repo
	out, err := cmd.Output()
	if err != nil {
		return 0, err
	}
	hook := jsjson.TrimSpace(jsjson.DecodeBytes(out))
	exe, err := persistentExecutable()
	if err != nil {
		return 0, err
	}
	quote := func(p string) string {
		return "'" + strings.ReplaceAll(strings.ReplaceAll(p, string(os.PathSeparator), "/"), "'", "'\\''") + "'"
	}
	check := quote(exe) + " review --staged || exit $?"
	if err := os.MkdirAll(filepath.Dir(hook), 0777); err != nil {
		return 0, err
	}
	f, err := os.OpenFile(hook, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0755)
	if err != nil {
		if errors.Is(err, os.ErrExist) {
			return 0, &gate.InvalidInput{Message: fmt.Sprintf("%s already exists. Add this line by hand:\n%s", hook, check)}
		}
		return 0, err
	}
	_, writeErr := io.WriteString(f, "#!/bin/sh\n"+check+"\n")
	closeErr := f.Close()
	if writeErr != nil {
		return 0, writeErr
	}
	if closeErr != nil {
		return 0, closeErr
	}
	// The hook was written and closed successfully before this acknowledgement.
	_, _ = fmt.Fprintf(stdout, "Installed %s\n", hook)
	return 0, nil
}

func commandMcpConfig(stdout io.Writer) (int, error) {
	exe, err := persistentExecutable()
	if err != nil {
		return 0, err
	}
	proofmemory := jsjson.New("command", exe, "args", []any{"mcp"})
	if err := printJSON(stdout, jsjson.New("mcpServers", jsjson.New("proofmemory", proofmemory))); err != nil {
		return 1, err
	}
	return 0, nil
}

func commandMcp(repo string, stdin io.Reader, stdout io.Writer, loadRepoEnv func() error) (int, error) {
	return 0, mcp.ServeWithEnv(repo, stdin, stdout, loadRepoEnv)
}
