package run

import (
	"strings"
	"testing"
)

func TestReadTAPIgnoresFailureCodeInsideErrorMessage(t *testing.T) {
	output := strings.Join([]string{
		"not ok 1 - crashes",
		"  ---",
		"  error: |-",
		"    code: 'ERR_ASSERTION'",
		"  code: 'ERR_TEST_FAILURE'",
		"  ...",
		"# tests 1",
		"# fail 1",
		"# cancelled 0",
		"# skipped 0",
		"# todo 0",
		"",
	}, "\n")
	if got := ReadTAP(output); got.Outcome != "error" {
		t.Fatalf("ReadTAP outcome = %q, want error", got.Outcome)
	}
}
