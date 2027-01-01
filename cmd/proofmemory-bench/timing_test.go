package main

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestMain(m *testing.M) {
	if os.Getenv("PROOFMEMORY_TEST_TIMING_CHILD") == "1" {
		answer, err := io.ReadAll(os.Stdin)
		if err != nil || string(answer) != "{}\n" {
			os.Exit(2)
		}
		fmt.Print("✓\n")
		if os.Args[1] == "doctor" {
			os.Exit(5)
		}
		os.Exit(0)
	}
	os.Exit(m.Run())
}

func TestTimingUsesOneGoExecutableAndSavedInput(t *testing.T) {
	root := t.TempDir()
	saved := filepath.Join(root, "results", "transfer")
	if err := os.MkdirAll(saved, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(saved, "meko-answer-1.json"), []byte("{}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	binary, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("PROOFMEMORY_TEST_TIMING_CHILD", "1")
	var stdout bytes.Buffer
	if err := runTiming(root, []string{"--runs", "1", binary}, &stdout); err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(stdout.String()), "\n")
	if len(lines) != len(timingCommands)+1 || !strings.Contains(lines[0], "1 runs each, median") {
		t.Fatalf("unexpected timing output:\n%s", &stdout)
	}
	for i, command := range timingCommands {
		exit := 0
		if command[0] == "doctor" {
			exit = 5
		}
		line := lines[i+1]
		if !strings.HasPrefix(line, strings.Join(command, " ")+" | go ") ||
			!strings.HasSuffix(line, fmt.Sprintf(" ms | exit %d | output bytes 4", exit)) {
			t.Errorf("unexpected timing row %q", line)
		}
	}
}
