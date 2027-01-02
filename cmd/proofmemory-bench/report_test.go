package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSavedBenchmarkReports(t *testing.T) {
	saved := filepath.Join("..", "..", "results", "benchmark")
	out := t.TempDir()
	order, err := loadOrder(filepath.Join(saved, "meko-order.json"))
	if err != nil {
		t.Fatal(err)
	}
	memory, err := os.ReadFile(filepath.Join(saved, "memory-given.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(out, "memory-given.json"), memory, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := writeReport(out, filepath.Join(saved, "runs.jsonl"), order); err != nil {
		t.Fatal(err)
	}
	if err := writeReportRound3(out, filepath.Join(saved, "round3.jsonl"), order); err != nil {
		t.Fatal(err)
	}
	if err := writeReportRound4(out, filepath.Join(saved, "round4.jsonl")); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"summary.md", "round3-summary.md", "round4-summary.md"} {
		want, err := os.ReadFile(filepath.Join(saved, name))
		if err != nil {
			t.Fatal(err)
		}
		got, err := os.ReadFile(filepath.Join(out, name))
		if err != nil {
			t.Fatal(err)
		}
		expected := strings.ReplaceAll(string(want), "\r\n", "\n")
		expected = strings.ReplaceAll(expected, "node benchmark/run.ts --report", "proofmemory-bench --report")
		if string(got) != expected {
			t.Errorf("%s differs from the saved report after the command substitution", name)
		}
	}
}
