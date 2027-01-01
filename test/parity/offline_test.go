package parity

import (
	"os"
	"path/filepath"
	"regexp"
	"testing"
)

// Map fixtures contain TypeScript paths as data. Only check script launches.
func TestNoTypeScriptCommands(t *testing.T) {
	files, err := filepath.Glob("*.go")
	check(t, err)
	script := regexp.MustCompile(`(?:exec\.Command(?:Context)?|benchExec|demoRun|runEval)\([^\n]*\.(?:[cm]?ts|mjs)\b`)
	for _, file := range files {
		data, err := os.ReadFile(file)
		check(t, err)
		if call := script.Find(data); call != nil {
			t.Errorf("%s launches a reference script: %s", file, call)
		}
	}
}
