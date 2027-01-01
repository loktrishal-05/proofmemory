// Command proofmemory-bench ports benchmark/ and benchmark/continuation/ to Go.
package main

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/loktrishal-05/proofmemory/cmd/proofmemory-bench/continuation"
)

func dirExists(p string) bool {
	info, err := os.Stat(p)
	return err == nil && info.IsDir()
}

func fileExists(p string) bool {
	info, err := os.Stat(p)
	return err == nil && !info.IsDir()
}

func findRepoRoot() (string, error) {
	cwd, err := os.Getwd()
	if err != nil {
		return "", err
	}
	if dirExists(filepath.Join(cwd, "results", "benchmark")) {
		return cwd, nil
	}
	cur := cwd
	for {
		if fileExists(filepath.Join(cur, "go.mod")) || dirExists(filepath.Join(cur, "results", "benchmark")) {
			return cur, nil
		}
		if fileExists(filepath.Join(cur, "package.json")) && dirExists(filepath.Join(cur, "benchmark")) {
			return cur, nil
		}
		parent := filepath.Dir(cur)
		if parent == cur {
			return cwd, nil
		}
		cur = parent
	}
}

func main() {
	repoRoot, err := findRepoRoot()
	if err != nil {
		_, _ = fmt.Fprintf(os.Stderr, "Error: %s\n", err.Error())
		os.Exit(1)
	}
	args := os.Args[1:]
	switch {
	case len(args) > 0 && args[0] == "continuation":
		err = continuation.RunCLI(repoRoot, args[1:], os.Stdout)
	case len(args) > 0 && args[0] == "context":
		if len(args) != 1 {
			err = fmt.Errorf("Unexpected argument for context: %s", args[1])
		} else {
			err = runContextReplay(repoRoot, os.Stdout)
		}
	case len(args) > 0 && args[0] == "timing":
		err = runTiming(repoRoot, args[1:], os.Stdout)
	default:
		err = runBenchmark(repoRoot, args, os.Stdout)
	}
	if err != nil {
		_, _ = fmt.Fprintf(os.Stderr, "Error: %s\n", err.Error())
		os.Exit(1)
	}
}
