package parity

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/loktrishal-05/proofmemory/internal/jsjson"
	"github.com/loktrishal-05/proofmemory/internal/security"
)

// Reference outputs were captured from the TypeScript implementations before
// retirement. A JSON file groups related replies by subtest and operation.
// Keep byte-sensitive outputs (canonical receipts, reports and pages) as text.
var recordingPathPart = regexp.MustCompile(`[^a-zA-Z0-9_.-]+`)

func recordedText(t *testing.T, label string) string {
	t.Helper()
	return readRecording(t, t.Name(), label, 1)
}

func readRecording(t *testing.T, testName, label string, number int) string {
	t.Helper()
	suite, key := recordingKey(testName, label)
	path := filepath.Join("testdata", suite+".json")
	raw, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		data, err := os.ReadFile(filepath.Join("testdata", suite, filepath.FromSlash(key)))
		check(t, err)
		return string(data)
	}
	check(t, err)
	var cases map[string]json.RawMessage
	check(t, json.Unmarshal(raw, &cases))
	if number > 1 {
		key += fmt.Sprintf("/%02d", number)
	}
	value, ok := cases[key]
	if !ok {
		t.Fatalf("missing recording %s in %s", key, path)
	}
	if bytes.Contains(value, []byte("<USAGE>")) {
		usage, err := os.ReadFile(filepath.Join("testdata", "usage.txt"))
		check(t, err)
		q, err := json.Marshal(string(usage))
		check(t, err)
		value = bytes.ReplaceAll(value, []byte("<USAGE>"), q[1:len(q)-1])
	}
	if value[0] != '"' {
		return string(value)
	}
	var output string
	check(t, json.Unmarshal(value, &output))
	return output
}

func recordingKey(testName, label string) (suite, key string) {
	suite, subtest, _ := strings.Cut(testName, "/")
	subtest = strings.NewReplacer("/\u0130", "/dotted-I", "/\u039f\u03a3", "/sigma").Replace(subtest)
	parts := strings.Split(subtest, "/")
	parts = append(parts, label)
	for i, part := range parts {
		parts[i] = recordingPathPart.ReplaceAllString(part, "_")
	}
	return suite, strings.TrimPrefix(strings.Join(parts, "/"), "/")
}

func recordedObject(t *testing.T, label string) *jsjson.Object {
	t.Helper()
	return parse(t, recordedText(t, label)).(*jsjson.Object)
}
func compareRecordedText(t *testing.T, got, want string) {
	t.Helper()
	if got != want {
		t.Errorf("output differs: %s", firstDifference([]byte(got), []byte(want)))
	}
}

var (
	metadataHash         = regexp.MustCompile(`("(?:receiptHash|artifactHash)":")[a-f0-9]{64}"`)
	recordedHash         = regexp.MustCompile(`^[a-f0-9]{64}$`)
	recordedNodeVersion  = regexp.MustCompile(`^v[0-9]+\.[0-9]+\.[0-9]+(?:[-+].*)?$`)
	recordedRelativeRepo = regexp.MustCompile(`relative-brief-[0-9]+`)
	recordedCLIImporter  = regexp.MustCompile(` imported from <WORKTREE>(/[a-zA-Z0-9_./-]*)?(\\")?(")`)
	tempPathPrefix       = tempPathPattern()
	recordedGoTemp       = regexp.MustCompile(`(?i)^` + tempPathPrefix + `Test[^/\\:\r\n]+[0-9]+[/\\]+[0-9]{3}[/\\]+`)
	recordedWorktree     = regexp.MustCompile(`(?i)(^|[^[:alnum:]_./\\~-])(?:file://[/\\]*)?` + tempPathPrefix + `proofmemory-[a-z0-9_-]+[/\\]+tree((?:[/\\]+[a-z0-9_.-]+)*)`)
	truncatedWorktree    = regexp.MustCompile(`(?i)(^|[^[:alnum:]_./\\~-])` + tempPathPrefix + `proofmemory-[a-z0-9_-]+(?:[/\\]+(?:t|tr|tre)?)?($|")`)
)

// Reference replies include environment metadata, generated ledger hashes and
// temporary paths. The tests also verify the original chains before comparison.
func portableJSON(t *testing.T, value, recorded any) any {
	t.Helper()
	switch v := value.(type) {
	case *jsjson.Object:
		out := jsjson.New()
		want, _ := recorded.(*jsjson.Object)
		for _, key := range v.Keys(false) {
			item := v.Get(key)
			text, _ := item.(string)
			reference := want.Get(key)
			switch key {
			case "hash", "prevHash", "receiptHash", "artifactHash", "digest":
				if reference == "<HASH>" && recordedHash.MatchString(text) && text != cliGenesisHash {
					item = "<HASH>"
				}
			case "node":
				if reference == "<NODE>" && recordedNodeVersion.MatchString(text) {
					item = "<NODE>"
				}
			case "platform":
				if reference == "<PLATFORM>" && (text == "win32" || text == "linux" || text == "darwin") {
					item = "<PLATFORM>"
				}
			case "metadata":
				if expected, ok := reference.(string); ok && strings.Contains(expected, "<HASH>") {
					item = metadataHash.ReplaceAllString(text, `$1<HASH>"`)
				}
			case "content_base64":
				// Publication requests carry the canonical receipt as an artifact.
				if _, ok := reference.(*jsjson.Object); ok && v.String("content_type") == "application/json" && text != "" {
					data, err := base64.StdEncoding.DecodeString(text)
					check(t, err)
					item = parse(t, string(data))
					if text != base64.StdEncoding.EncodeToString(data) || string(data) != jsjson.CanonicalJSON(item) {
						t.Fatal("artifact upload did not contain canonical receipt bytes and base64")
					}
				}
			}
			out.Set(key, portableJSON(t, item, reference))
		}
		return out
	case []any:
		out := make([]any, len(v))
		want, _ := recorded.([]any)
		for i, item := range v {
			var reference any
			if i < len(want) {
				reference = want[i]
			}
			out[i] = portableJSON(t, item, reference)
		}
		return out
	case string:
		want, _ := recorded.(string)
		if strings.Contains(want, "<WORKTREE>") {
			v = normalizeWorktree(v)
		}
		if strings.HasPrefix(want, "<TMP>/") {
			v = recordedGoTemp.ReplaceAllString(v, "<TMP>/")
		}
		if strings.Contains(want, "<RELATIVE_REPO>") {
			v = recordedRelativeRepo.ReplaceAllString(v, "<RELATIVE_REPO>")
		}
		if strings.Contains(want, "<TIMESTAMP>") {
			v = cliTimestampRE.ReplaceAllString(v, "<TIMESTAMP>")
		}
		return v
	default:
		return v
	}
}

// Each label has its own ordered replies, for cases that issue the same
// operation repeatedly against successive repository states.
var recordingOffsets = map[*testing.T]map[string]int{}

func nextRecordedText(t *testing.T, label string) string {
	t.Helper()
	offsets := recordingOffsets[t]
	if offsets == nil {
		offsets = map[string]int{}
		recordingOffsets[t] = offsets
		t.Cleanup(func() {
			delete(recordingOffsets, t)
			suite, prefix := recordingKey(t.Name(), "")
			path := filepath.Join("testdata", suite+".json")
			raw, err := os.ReadFile(path)
			check(t, err)
			var cases map[string]json.RawMessage
			check(t, json.Unmarshal(raw, &cases))
			for key := range cases {
				relative, inScope := strings.CutPrefix(key, prefix)
				label, suffix, numbered := strings.Cut(relative, "/")
				number, err := strconv.Atoi(suffix)
				if inScope && numbered && err == nil && number > offsets[label] {
					t.Errorf("unconsumed recording %s in %s", key, path)
				}
			}
		})
	}
	key := recordingPathPart.ReplaceAllString(label, "_")
	offsets[key]++
	return readRecording(t, t.Name(), label, offsets[key])
}

func nextRecordedObject(t *testing.T, label string) *jsjson.Object {
	t.Helper()
	return parse(t, nextRecordedText(t, label)).(*jsjson.Object)
}

func compareRecordedLines(t *testing.T, path, label string, briefIDs bool) {
	t.Helper()
	got, err := os.ReadFile(path)
	check(t, err)
	var ids, hashes map[string]string
	if briefIDs {
		_, ids, hashes, _ = cliVerifyBrief(t, label, path)
	} else {
		cliVerifyLedger(t, label, path)
	}
	var lines []any
	for _, line := range strings.Split(strings.TrimSuffix(string(got), "\n"), "\n") {
		entry := parse(t, line)
		compareRecordedText(t, line, jsjson.CanonicalJSON(entry))
		if briefIDs {
			entry = parse(t, cliReplaceMap(cliReplaceMap(line, ids), hashes))
		}
		lines = append(lines, entry)
	}
	compareJSON(t, lines, parse(t, nextRecordedText(t, label)))
}

func compareBriefReply(t *testing.T, path string, got, want any) {
	t.Helper()
	_, ids, _, _ := cliVerifyBrief(t, "brief reply", path)
	normalized := cliReplaceMap(jsjson.CanonicalJSON(got), ids)
	compareJSON(t, parse(t, normalized), want)
}

func tempPathPattern() string {
	// Worktrees use os.TempDir. Go's test directories can use GOTMPDIR.
	dirs := []string{os.TempDir(), "/tmp", "C:/Temp"}
	if goTemp := os.Getenv("GOTMPDIR"); goTemp != "" {
		if absolute, err := filepath.Abs(goTemp); err == nil {
			dirs = append(dirs, absolute)
		}
	}
	patterns := []string{}
	for _, path := range dirs {
		if real, err := filepath.EvalSymlinks(path); err == nil {
			patterns = append(patterns, tempDirPattern(real))
		}
		redacted, err := security.Redact(path, security.Options{Legacy: true, Secrets: []string{}})
		if err == nil {
			patterns = append(patterns, tempDirPattern(redacted.(string)))
		}
		patterns = append(patterns, tempDirPattern(path))
	}
	return "(?:" + strings.Join(patterns, "|") + ")"
}

func tempDirPattern(path string) string {
	path = strings.TrimRight(strings.ReplaceAll(path, `\`, "/"), "/")
	parts := strings.Split(path, "/")
	for i, part := range parts {
		parts[i] = regexp.QuoteMeta(part)
	}
	return strings.Join(parts, `[/\\]+`) + `[/\\]+`
}

func normalizeWorktree(v string) string {
	v = recordedWorktree.ReplaceAllStringFunc(v, func(match string) string {
		parts := recordedWorktree.FindStringSubmatch(match)
		segments := strings.FieldsFunc(parts[2], func(r rune) bool {
			return r == '/' || r == '\\'
		})
		return parts[1] + "<WORKTREE>/" + strings.Join(segments, "/")
	})
	return truncatedWorktree.ReplaceAllString(v, "${1}<WORKTREE>${2}")
}

// TAP caps the diagnostic before the temporary path is normalized. Retain the
// recorded prefix only when the remaining path agrees with the fixture.
func normalizeCLIImporter(text, path string) string {
	return recordedCLIImporter.ReplaceAllStringFunc(text, func(importer string) string {
		parts := recordedCLIImporter.FindStringSubmatch(importer)
		fullPath := "/" + path
		if !strings.HasPrefix(fullPath, parts[1]) || parts[2] != "" && parts[1] != fullPath {
			return importer
		}
		return " imported from <WORKTREE>" + parts[3]
	})
}

func TestRecordingNormalizationPreservesNonEnvironmentText(t *testing.T) {
	const diagnostic = `See /docs and C:\archive before /tmp/proofmemory-abcdef/tree/test/a.js`
	const normalized = `See /docs and C:\archive before <WORKTREE>/test/a.js`
	compareRecordedText(t, normalizeWorktree(diagnostic), normalized)
	const otherRoot = `/sandbox/project/proofmemory-abcdef/tree/test/a.js`
	compareRecordedText(t, normalizeWorktree(otherRoot), otherRoot)
	patch := filepath.Join(t.TempDir(), "test.patch")
	compareRecordedText(t, recordedGoTemp.ReplaceAllString(patch, "<TMP>/"), "<TMP>/test.patch")

	const stdout = "{\n  \"node\": \"v24.18.0\",\n  \"platform\": \"linux\",\n  \"claim\": \"linux v24.18.0\"\n}\n"
	const want = "{\n  \"node\": \"<NODE>\",\n  \"platform\": \"<PLATFORM>\",\n  \"claim\": \"linux v24.18.0\"\n}\n"
	compareRecordedText(t, normalizeCLIEnvironment(stdout, want, cliNodeField, cliPlatformField), want)
}

func TestCLIImportDiagnosticNormalization(t *testing.T) {
	const missing = `Cannot find module '<WORKTREE>/src/api/tax.js' imported from <WORKTREE>`
	cases := []struct {
		name     string
		importer string
		want     string
	}{
		{"Linux", `/tmp/proofmemory-abcdef/tree/test/tax.test.js\"`, missing},
		{"Windows", `C:\\Temp\\proofmemory-abcdef\\tree\\test\\tax.test.js\"`, missing},
		{"truncated importer", `/tmp/proofmemory-abcdef/tree/test/ta`, missing},
		{"truncated worktree", `/tmp/proofmemory-abcdef/tr`, missing},
		{"wrong file", `/tmp/proofmemory-abcdef/tree/test/other.test.js\"`, missing + `/test/other.test.js"`},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			text := `{"detail":"Cannot find module '/tmp/proofmemory-abcdef/tree/src/api/tax.js' imported from ` + c.importer + `"}`
			normalized := normalizeCLIImporter(normalizeWorktree(text), "test/tax.test.js")
			got := parse(t, normalized).(*jsjson.Object).String("detail")
			if got != c.want {
				t.Errorf("normalized detail = %q, want %q", got, c.want)
			}
		})
	}
}
