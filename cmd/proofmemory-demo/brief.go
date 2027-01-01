package main

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/loktrishal-05/proofmemory/internal/run"
)

var briefTaskRE = regexp.MustCompile(`(?m)^\[unproven\] next (\S+) .*"Check the response for a missing order ID\."$`)

func briefCLI(cwd string, args ...string) (string, error) {
	full := append([]string{"brief"}, args...)
	stdout, stderr, code, err := runCLI(cwd, full...)
	if err != nil {
		return "", err
	}
	if code != 0 {
		msg := stderr
		if msg == "" {
			msg = stdout
		}
		return "", fmt.Errorf("brief %s failed (exit %d): %s", strings.Join(args, " "), code, strings.TrimSpace(msg))
	}
	return stdout, nil
}

func firstAgent(tree string) error {
	testRun := run.RunTests(tree, []string{"test/orders.test.js"}, 1)
	if testRun.Outcome != "pass" {
		return fmt.Errorf("expected order lookup test to pass, got %s: %s", testRun.Outcome, testRun.Detail)
	}
	if _, err := briefCLI(tree, "add", "done", "The existing order lookup test passed.", "--agent", "A"); err != nil {
		return err
	}
	if _, err := briefCLI(tree, "add", "next", "Check the response for a missing order ID.", "--agent", "A"); err != nil {
		return err
	}
	return nil
}

func checkOrdersHandler(repo string) error {
	// Only the demo chooses executable code. The brief supplies the pending entry ID.
	script := "import assert from 'node:assert/strict'; import { pathToFileURL } from 'node:url'; const { handler } = await import(pathToFileURL(process.argv[1]).href); assert.equal(handler().status, 400);"
	orders := filepath.Join(repo, "src", "api", "orders.js")
	cmd := exec.Command("node", "--input-type=module", "-e", script, orders)
	out, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("orders handler check failed: %w: %s", err, strings.TrimSpace(string(out)))
	}
	return nil
}

func secondAgent(repo string) error {
	notes, err := briefCLI(repo, "show")
	if err != nil {
		return err
	}
	fmt.Printf("Agent B received %d UTF-8 bytes from brief show\n", len(notes))
	if _, err := os.Stdout.WriteString(notes); err != nil {
		return err
	}
	task := briefTaskRE.FindStringSubmatch(notes)
	if task == nil {
		return errors.New("could not find pending next entry in brief show output")
	}
	if err := checkOrdersHandler(repo); err != nil {
		return err
	}
	if _, err := briefCLI(repo, "add", "done", "Confirmed HTTP 400 for a missing ID.", "--agent", "B"); err != nil {
		return err
	}
	if _, err := briefCLI(repo, "close", task[1]); err != nil {
		return err
	}
	after, err := briefCLI(repo, "show")
	if err != nil {
		return err
	}
	_, err = os.Stdout.WriteString(after)
	return err
}

func runBrief() error {
	repo, base, remove, err := createShop()
	if err != nil {
		return err
	}
	defer remove()

	if _, err := briefCLI(repo, "goal", "Verify order lookup responses.", "--path", "src/api"); err != nil {
		return err
	}
	if _, err := briefCLI(repo, "add", "constraint", "Leave the handlers unchanged."); err != nil {
		return err
	}
	if _, err := run.WithWorktree(repo, base, func(tree string) (struct{}, error) {
		return struct{}{}, firstAgent(tree)
	}); err != nil {
		return err
	}
	return secondAgent(repo)
}
