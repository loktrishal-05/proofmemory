package gate

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/loktrishal-05/proofmemory/internal/jsjson"
	"github.com/loktrishal-05/proofmemory/internal/run"
	"github.com/loktrishal-05/proofmemory/internal/safepath"
)

const jsSpace = "[\\t-\\r \\p{Zs}\\x{2028}\\x{2029}\\x{feff}]"
const literal = "(true|false|null|[+-]?(?:[0-9]+(?:\\.[0-9]*)?|\\.[0-9]+)(?:[eE][+-]?[0-9]+)?n?|0[xX][0-9a-fA-F]+n?|0[bB][01]+n?|0[oO][0-7]+n?|'(?:[^'\\\\\\r\\n]|\\\\.)*'|\"(?:[^\"\\\\\\r\\n]|\\\\.)*\")"

var (
	disabled   = regexp.MustCompile("\\." + jsSpace + "*(?:skip|todo|only)\\b|\\b(?:skip|todo|only)" + jsSpace + "*:|\\bx(?:it|test|describe)" + jsSpace + "*\\(")
	assertions = regexp.MustCompile("\\bassert(?:" + jsSpace + "*\\." + jsSpace + "*\\w+)*" + jsSpace + "*\\(|\\bexpect" + jsSpace + "*\\(")
	cases      = regexp.MustCompile("\\b(?:test|it)" + jsSpace + "*\\(")
	// A speed bump against a forged report. Indirect access still gets through: see docs/threat-model.md.
	reporting     = regexp.MustCompile("\\bconsole" + jsSpace + "*\\.|\\bprocess" + jsSpace + "*\\." + jsSpace + "*(?:exit|reallyExit|stdout)\\b")
	truthLiteral  = regexp.MustCompile("\\bassert(?:" + jsSpace + "*\\." + jsSpace + "*ok)?" + jsSpace + "*\\(" + jsSpace + "*" + literal + jsSpace + "*[,)]")
	equalLiterals = regexp.MustCompile("\\bassert" + jsSpace + "*\\." + jsSpace + "*(?:equal|strictEqual|deepEqual|deepStrictEqual)" + jsSpace + "*\\(" + jsSpace + "*" + literal + jsSpace + "*," + jsSpace + "*" + literal + jsSpace + "*[,)]")
)

func constantAssertions(content string, delta int, counts map[string]int) {
	for _, match := range truthLiteral.FindAllStringSubmatch(content, -1) {
		counts["ok "+match[1]] += delta
	}
	for _, match := range equalLiterals.FindAllStringSubmatch(content, -1) {
		if match[1] == match[2] {
			counts["equal "+match[1]] += delta
		}
	}
}

func checkTestEdit(path, before, after string) error {
	if len(disabled.FindAllStringIndex(after, -1)) > len(disabled.FindAllStringIndex(before, -1)) {
		return &Rejected{path + " disables or isolates a test"}
	}
	if len(assertions.FindAllStringIndex(after, -1)) < len(assertions.FindAllStringIndex(before, -1)) {
		return &Rejected{path + " removes assertions"}
	}
	constants := make(map[string]int)
	constantAssertions(before, -1, constants)
	constantAssertions(after, 1, constants)
	for _, added := range constants {
		if added > 0 {
			return &Rejected{path + " adds a constant assertion"}
		}
	}
	if len(cases.FindAllStringIndex(after, -1)) < len(cases.FindAllStringIndex(before, -1)) {
		return &Rejected{path + " removes test cases"}
	}
	if len(reporting.FindAllStringIndex(after, -1)) > len(reporting.FindAllStringIndex(before, -1)) {
		return &Rejected{path + " prints output or exits the process, which can fake a test report"}
	}
	return nil
}

type Change struct {
	Path    string
	Status  string
	Mode    string
	OldMode string
}

func ApplyDiff(dir, file, mode string, env []string) error {
	apply := func(path string) error {
		_, err := run.Git(dir, []string{"apply", mode, "--whitespace=nowarn", "--", path}, env)
		return err
	}
	err := apply(file)
	if err == nil {
		return nil
	}
	raw, readErr := os.ReadFile(file)
	if readErr != nil {
		return readErr
	}
	crlf := bytes.Count(raw, []byte("\r\n"))
	if crlf == 0 || crlf != bytes.Count(raw, []byte("\n")) {
		return err
	}
	copyPath := dir + ".lf.patch"
	if err := os.WriteFile(copyPath, bytes.ReplaceAll(raw, []byte("\r\n"), []byte("\n")), 0666); err != nil {
		return err
	}
	return apply(copyPath)
}

func StagedChanges(dir string, env []string) ([]Change, error) {
	out, err := run.Git(dir, []string{"diff", "--cached", "--raw", "--no-renames", "-z"}, env)
	if err != nil {
		return nil, err
	}
	fields := strings.Split(out, "\x00")
	changes := make([]Change, 0, len(fields)/2)
	for i := 0; i+1 < len(fields); i += 2 {
		parts := strings.Split(fields[i], " ")
		if len(parts) < 5 || !strings.HasPrefix(parts[0], ":") {
			return nil, fmt.Errorf("Invalid Git change: %s", fields[i])
		}
		changes = append(changes, Change{fields[i+1], parts[4], parts[1], parts[0][1:]})
	}
	return changes, nil
}

func applyPatch(dir, patch string) ([]Change, error) {
	file := dir + ".patch"
	if err := os.WriteFile(file, []byte(jsjson.UTF8(patch)), 0666); err != nil {
		return nil, err
	}
	if err := ApplyDiff(dir, file, "--index", nil); err != nil {
		return nil, &Rejected{"The patch does not apply to baseSha. Regenerate it with git diff --binary against that commit."}
	}
	return StagedChanges(dir, nil)
}

func hasDashSegment(path string) bool {
	return strings.HasPrefix(path, "-") || strings.Contains(path, "/-")
}

func checkChanges(dir string, changes []Change, paths []string) ([]string, error) {
	var proof []string
	sourceChanges := 0
	for _, change := range changes {
		path := change.Path
		if change.Mode == "120000" || change.Mode == "160000" {
			return nil, &Rejected{path + " is a link or submodule"}
		}
		if IsProtected(path) {
			return nil, &Rejected{path + " is protected"}
		}
		if !IsTest(path) {
			if !MatchesPath(paths, path) {
				return nil, &Rejected{path + " is outside the declared paths"}
			}
			sourceChanges++
			continue
		}
		if hasDashSegment(path) {
			return nil, &Rejected{path + " has a test path segment starting with a dash"}
		}
		if change.Status == "D" {
			return nil, &Rejected{path + " is deleted"}
		}
		before := ""
		if change.Status != "A" {
			out, err := run.Git(dir, []string{"show", "HEAD:" + path}, nil)
			if err != nil {
				return nil, err
			}
			before = out
		}
		after, err := readTest(dir, path)
		if err != nil {
			return nil, err
		}
		if err := checkTestEdit(path, before, after.Content); err != nil {
			return nil, err
		}
		proof = append(proof, path)
	}
	if len(proof) == 0 {
		return nil, &Rejected{"The patch has no test, so nothing proves the decision"}
	}
	if sourceChanges == 0 {
		return nil, &Rejected{"The patch changes only tests, so there is no change to prove"}
	}
	return proof, nil
}

type TestFile struct {
	Path    string
	Content string
}

func readTest(dir, path string) (TestFile, error) {
	target, err := safepath.SafePath(dir, path)
	if err != nil {
		return TestFile{}, err
	}
	data, err := os.ReadFile(target)
	return TestFile{Path: path, Content: jsjson.DecodeBytes(data)}, err
}

func WriteTests(dir string, tests []TestFile) error {
	for _, test := range tests {
		if IsProtected(test.Path) || !IsTest(test.Path) || hasDashSegment(test.Path) || strings.Contains(test.Path, `\`) {
			return errors.New("Protected proof test path")
		}
		target, err := safepath.SafePath(dir, test.Path)
		if err != nil {
			return err
		}
		if err := os.MkdirAll(filepath.Dir(target), 0777); err != nil {
			return err
		}
		if err := os.WriteFile(target, []byte(jsjson.UTF8(test.Content)), 0666); err != nil {
			return err
		}
	}
	return nil
}
