// Builds docs/site/index.html and docs/site/slides.html from the ledger and
// saved results.
package main

import (
	"fmt"
	"os"
	"path/filepath"
)

// Report missing or invalid inputs before writing the pages.
type buildError struct{ err error }

func fail(format string, args ...any) { panic(buildError{fmt.Errorf(format, args...)}) }

func main() {
	if err := build(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func build() (err error) {
	defer func() {
		if r := recover(); r != nil {
			if e, ok := r.(buildError); ok {
				err = e.err
				return
			}
			panic(r)
		}
	}()
	root, err := findRoot()
	if err != nil {
		return err
	}
	b := &builder{root: root}
	page, deck, message := b.run()
	site := filepath.Join(root, "docs", "site")
	if err := os.MkdirAll(site, 0o777); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(site, "index.html"), []byte(page), 0o666); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(site, "slides.html"), []byte(deck), 0o666); err != nil {
		return err
	}
	fmt.Println(message)
	return nil
}

// findRoot looks for the documentation checkout from the working directory
// or binary location. PROOFMEMORY_DOCS_ROOT overrides it.
func findRoot() (string, error) {
	if root := os.Getenv("PROOFMEMORY_DOCS_ROOT"); root != "" {
		return filepath.Abs(root)
	}
	var starts []string
	if wd, err := os.Getwd(); err == nil {
		starts = append(starts, wd)
	}
	if exe, err := os.Executable(); err == nil {
		if resolved, err := filepath.EvalSymlinks(exe); err == nil {
			exe = resolved
		}
		starts = append(starts, filepath.Dir(exe))
	}
	if len(starts) == 0 {
		return "", fmt.Errorf("cannot determine the working directory")
	}
	for _, start := range starts {
		dir := start
		for {
			docs, docsErr := os.Stat(filepath.Join(dir, "docs"))
			saved, savedErr := os.Stat(filepath.Join(dir, "results", "benchmark"))
			if docsErr == nil && docs.IsDir() && savedErr == nil && saved.IsDir() {
				return dir, nil
			}
			parent := filepath.Dir(dir)
			if parent == dir {
				break
			}
			dir = parent
		}
	}
	return "", fmt.Errorf("cannot find the documentation root with docs and results/benchmark")
}
