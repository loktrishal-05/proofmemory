package run

import (
	"os"
	"os/exec"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"unicode/utf8"

	"github.com/loktrishal-05/proofmemory/internal/jsjson"
	"github.com/loktrishal-05/proofmemory/internal/security"
)

type TestRun struct {
	Outcome          string
	Tests            float64
	Skipped          float64
	Detail           string
	Passed           []string
	FailedAssertions *int
}

var (
	summaryPattern = regexp.MustCompile("(?m)^# (tests|fail|cancelled|skipped|todo) ([0-9]+)$")
	lineBreak      = strings.NewReplacer("\r\n", "\n", "\r", "\n", "\u2028", "\n", "\u2029", "\n")
	caseRow        = regexp.MustCompile("^((?:    )*)(# Subtest: |ok [0-9]+ - )([^\r\n]*)$")
	suiteType      = regexp.MustCompile("^ *type: 'suite'$")
	unescapeCase   = strings.NewReplacer("\\\\", "\\", "\\#", "#")
	inlineError    = regexp.MustCompile("error: ([^\r\n\u2028\u2029]+)")
)

func readSummary(output string) map[string]float64 {
	values := make(map[string]float64)
	for _, match := range summaryPattern.FindAllStringSubmatch(lineBreak.Replace(output), -1) {
		values[match[1]], _ = strconv.ParseFloat(match[2], 64)
	}
	return values
}

func passedCases(lines []string) []string {
	names := []string{}
	path := []string{}
	for _, line := range lines {
		row := caseRow.FindStringSubmatch(line)
		if row != nil {
			depth := len(row[1]) / 4
			if depth > len(path) {
				path = append(path, make([]string, depth-len(path))...)
			}
			path = append(path[:depth], unescapeCase.Replace(row[3]))
			if strings.HasPrefix(row[2], "ok") {
				names = append(names, strings.Join(path, " > "))
			}
		} else if suiteType.MatchString(line) && len(names) > 0 {
			names = names[:len(names)-1]
		}
	}
	return names
}

func isJSLineBreak(r rune) bool {
	return r == '\n' || r == '\r' || r == '\u2028' || r == '\u2029'
}

func nextJSLineStart(s string, pos int) (int, bool) {
	for pos < len(s) {
		r, n := utf8.DecodeRuneInString(s[pos:])
		pos += n
		if isJSLineBreak(r) {
			return pos, true
		}
	}
	return len(s), false
}

func countSpaces(s string, pos int) int {
	end := pos
	for end < len(s) && s[end] == ' ' {
		end++
	}
	return end
}

func failureDetails(norm string) (int, int, string) {
	var first, firstAssertion string
	hasFirst, hasFirstAssertion := false, false
	var failures, assertions int
	for pos := 0; pos < len(norm); {
		indentEnd := countSpaces(norm, pos)
		indent := norm[pos:indentEnd]
		if !strings.HasPrefix(norm[indentEnd:], "not ok ") {
			next, ok := nextJSLineStart(norm, pos)
			if !ok {
				break
			}
			pos = next
			continue
		}
		lineEnd := indentEnd + len("not ok ")
		for lineEnd < len(norm) {
			r, n := utf8.DecodeRuneInString(norm[lineEnd:])
			if isJSLineBreak(r) {
				break
			}
			lineEnd += n
		}
		if lineEnd >= len(norm) || norm[lineEnd] != '\n' {
			next, ok := nextJSLineStart(norm, pos)
			if !ok {
				break
			}
			pos = next
			continue
		}
		metaStart := lineEnd + 1
		metaPrefix := indent + "  ---\n"
		if !strings.HasPrefix(norm[metaStart:], metaPrefix) {
			next, ok := nextJSLineStart(norm, pos)
			if !ok {
				break
			}
			pos = next
			continue
		}
		detailsStart := metaStart + len(metaPrefix)
		closePrefix := indent + "  ..."
		matched := false
		for scan := detailsStart; scan <= len(norm); {
			if strings.HasPrefix(norm[scan:], closePrefix) {
				after := scan + len(closePrefix)
				endOK := after == len(norm)
				if !endOK {
					r, _ := utf8.DecodeRuneInString(norm[after:])
					endOK = isJSLineBreak(r)
				}
				if endOK {
					details := norm[detailsStart:scan]
					matched = true
					if after < len(norm) && norm[after] == '\r' {
						pos = after + 1
					} else if after < len(norm) {
						next, ok := nextJSLineStart(norm, after)
						if !ok {
							pos = len(norm)
						} else {
							pos = next
						}
					} else {
						pos = len(norm)
					}
					own := "\n" + indent + "  "
					lines := "\n" + lineBreak.Replace(details) + "\n"
					if strings.Contains(lines, own+"failureType: 'subtestsFailed'\n") {
						break
					}
					failures++
					if !hasFirst {
						first = details
						hasFirst = true
					}
					if strings.Contains(lines, own+"code: 'ERR_ASSERTION'\n") {
						assertions++
						if !hasFirstAssertion {
							firstAssertion = details
							hasFirstAssertion = true
						}
					}
					break
				}
			}
			next, ok := nextJSLineStart(norm, scan)
			if !ok {
				break
			}
			scan = next
		}
		if !matched {
			next, ok := nextJSLineStart(norm, pos)
			if !ok {
				break
			}
			pos = next
		}
	}
	if hasFirstAssertion {
		first = firstAssertion
	}
	return failures, assertions, first
}

func failureMessage(details string) string {
	for pos := 0; pos < len(details); {
		indentEnd := countSpaces(details, pos)
		indent := details[pos:indentEnd]
		if strings.HasPrefix(details[indentEnd:], "error: |-\n") {
			blockStart := indentEnd + len("error: |-\n")
			cur := blockStart
			for cur < len(details) {
				if details[cur] == '\n' {
					cur++
					continue
				}
				if strings.HasPrefix(details[cur:], indent+" ") {
					nl := strings.IndexByte(details[cur:], '\n')
					if nl < 0 {
						break
					}
					cur += nl + 1
					continue
				}
				break
			}
			if cur > blockStart {
				var parts []string
				for _, line := range strings.Split(details[blockStart:cur], "\n") {
					if part := jsjson.TrimSpace(line); part != "" {
						parts = append(parts, part)
					}
				}
				return strings.Join(parts, " ")
			}
		}
		next, ok := nextJSLineStart(details, pos)
		if !ok {
			break
		}
		pos = next
	}
	if match := inlineError.FindStringSubmatch(details); match != nil {
		return match[1]
	}
	return "Unknown failure"
}

func ReadTAP(output string) TestRun {
	values := readSummary(output)
	if len(values) < 5 {
		return TestRun{Outcome: "error", Detail: "The test run gave no summary"}
	}
	tests := values["tests"]
	failed := values["fail"] + values["cancelled"]
	skipped := values["skipped"] + values["todo"]
	if tests == 0 {
		return TestRun{Outcome: "error", Skipped: skipped, Detail: "No tests ran"}
	}
	norm := strings.ReplaceAll(output, "\r\n", "\n")
	if failed == 0 {
		passed := []string{}
		if skipped == 0 {
			passed = passedCases(strings.Split(norm, "\n"))
		}
		return TestRun{Outcome: "pass", Tests: tests, Skipped: skipped, Passed: passed}
	}
	failures, assertions, details := failureDetails(norm)
	outcome := "error"
	if assertions > 0 && assertions == failures {
		outcome = "fail"
	}
	clean, err := security.Redact(failureMessage(details), security.Options{KeepHomePaths: true})
	detail := "Could not redact proof failure"
	if err == nil {
		detail = jsjson.Prefix(jsjson.TrimSpace(clean.(string)), 300)
	}
	return TestRun{Outcome: outcome, Tests: tests, Skipped: skipped, Detail: detail, FailedAssertions: &assertions}
}

func testEnvironment(seed string) []string {
	env := []string{"FLAKE_SEED=" + seed, "NO_COLOR=1"}
	for _, name := range []string{"PATH", "Path", "SystemRoot", "TEMP", "TMP"} {
		if value, ok := os.LookupEnv(name); ok {
			env = append(env, name+"="+value)
		}
	}
	return env
}

func NodeVersion() (string, error) {
	return nodeVersion("node")
}

func nodeVersion(path string) (string, error) {
	cmd := exec.Command(path, "--version")
	cmd.Env = testEnvironment("1")
	out, err := execute(cmd, "node", maxOutput, testTimeout, true)
	return jsjson.TrimSpace(out), err
}

var legacyNetworkWrapper = sync.OnceValue(func() []string {
	var args []string
	switch runtime.GOOS {
	case "linux":
		args = []string{"unshare", "-r", "-n"}
	case "darwin":
		path, err := exec.LookPath("sandbox-exec")
		if err != nil {
			return nil
		}
		return []string{path, "-p", "(version 1)(allow default)(deny network*)"}
	default:
		return nil
	}
	cmd := exec.Command(args[0], append(args[1:], "true")...)
	cmd.Env = testEnvironment("1")
	if _, err := execute(cmd, args[0], maxOutput, testTimeout, true); err != nil {
		return nil
	}
	args[0] = cmd.Path
	return args
})

func nodeBlocksNetwork(version string) bool {
	major, _, _ := strings.Cut(strings.TrimPrefix(version, "v"), ".")
	n, err := strconv.Atoi(major)
	return err == nil && n >= 25
}

var nodeBlocksByPath sync.Map

// nodeBlocks asks each Node binary for its version once.
func nodeBlocks(path string) bool {
	if known, ok := nodeBlocksByPath.Load(path); ok {
		return known.(bool)
	}
	version, err := nodeVersion(path)
	blocks := nodeBlocksNetwork(version)
	if err == nil {
		nodeBlocksByPath.Store(path, blocks)
	}
	return blocks
}

func TestNetworkState(version string) string {
	if nodeBlocksNetwork(version) || legacyNetworkWrapper() != nil {
		return "blocked"
	}
	return "open"
}

func NodePlatform() string {
	switch runtime.GOOS {
	case "windows":
		return "win32"
	case "solaris", "illumos":
		return "sunos"
	default:
		return runtime.GOOS
	}
}

func RunTests(dir string, files []string, seed int) TestRun {
	return RunTestsSeed(dir, files, strconv.Itoa(seed))
}

// RunTestsSeed preserves the JavaScript string value of a recorded seed.
func RunTestsSeed(dir string, files []string, seed string) TestRun {
	result, _ := runTestsSeed(dir, files, seed, nil)
	return result
}

func runTestsSeed(dir string, files []string, seed string, options []string) (TestRun, string) {
	args := []string{"--permission", "--allow-fs-read=" + dir, "--test", "--test-isolation=none", "--test-reporter=tap", "--"}
	cmd := exec.Command("node", append(append(options, args...), files...)...)
	if cmd.Err == nil && (runtime.GOOS == "linux" || runtime.GOOS == "darwin") {
		if !nodeBlocks(cmd.Path) {
			if wrapper := legacyNetworkWrapper(); wrapper != nil {
				wrapped := append([]string{}, wrapper[1:]...)
				wrapped = append(wrapped, cmd.Path)
				cmd = exec.Command(wrapper[0], append(wrapped, cmd.Args[1:]...)...)
			}
		}
	}
	cmd.Dir = dir
	cmd.Env = testEnvironment(seed)
	stdout, stderr, err := capture(cmd, "node", maxOutput, testTimeout, true)
	return testResult(stdout, err), stderr
}

func testResult(stdout string, err error) TestRun {
	if failure, ok := err.(*CommandError); ok {
		if failure.Killed {
			return TestRun{Outcome: "error", Detail: "Timed out or printed too much"}
		}
		// Output overflow also ends in a signal on Unix. It is handled below.
		if failure.Signal != "" && failure.Code != "ERR_CHILD_PROCESS_STDIO_MAXBUFFER" {
			return TestRun{Outcome: "error", Detail: "Test process terminated by signal " + failure.Signal}
		}
	}
	result := ReadTAP(stdout)
	// A cut-off report can still parse. It proves nothing.
	if failure, ok := err.(*CommandError); ok && failure.Code == "ERR_CHILD_PROCESS_STDIO_MAXBUFFER" && result.Outcome != "error" {
		return TestRun{Outcome: "error", Detail: "Timed out or printed too much"}
	}
	if err != nil && result.Outcome == "pass" {
		result.Outcome = "error"
		result.Detail = "Tests passed but the process failed"
	}
	return result
}
