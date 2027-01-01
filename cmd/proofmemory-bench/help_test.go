package main

import (
	"bytes"
	"strings"
	"testing"
)

func TestBenchmarkHelpDoesNotNeedResults(t *testing.T) {
	for _, flag := range []string{"-h", "--help"} {
		var out bytes.Buffer
		err := runBenchmark(t.TempDir(), []string{flag}, &out)
		if err != nil || !strings.HasPrefix(out.String(), "Usage: proofmemory-bench") {
			t.Errorf("%s printed %q, err %v", flag, out.String(), err)
		}
	}
}
