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
	"strings"
	"testing"

	"github.com/loktrishal-05/proofmemory/internal/jsjson"
)

// Reference outputs were captured from the TypeScript implementations before
// retirement. A JSON file groups related replies by subtest and operation.
// Keep byte-sensitive outputs (canonical receipts, reports and pages) as text.
var recordingPathPart = regexp.MustCompile(`[^a-zA-Z0-9_.-]+`)

func recordedText(t *testing.T, label string) string {
	t.Helper()
	return recordedTextAt(t, label, 1)
}

func recordedTextAt(t *testing.T, label string, number int) string {
	t.Helper()
	return readRecording(t, t.Name(), label, number)
}

func readRecording(t *testing.T, testName, label string, number int) string {
	t.Helper()
	suite, subtest, _ := strings.Cut(testName, "/")
	subtest = strings.NewReplacer("/\u0130", "/dotted-I", "/\u039f\u03a3", "/sigma").Replace(subtest)
	parts := strings.Split(subtest, "/")
	parts = append(parts, label)
	for i, part := range parts {
		parts[i] = recordingPathPart.ReplaceAllString(part, "_")
	}
	key := strings.TrimPrefix(strings.Join(parts, "/"), "/")
	path := filepath.Join("testdata", suite+".json")
	raw, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		data, err := os.ReadFile(filepath.Join("testdata", suite, filepath.FromSlash(key)))
		check(t, err)
		return strings.ReplaceAll(string(data), "\r\n", "\n")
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
		q, err := json.Marshal(strings.ReplaceAll(string(usage), "\r\n", "\n"))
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

func recordedObject(t *testing.T, label string) *jsjson.Object {
	t.Helper()
	return parse(t, recordedText(t, label)).(*jsjson.Object)
}
func compareRecordedText(t *testing.T, got, want string) {
	t.Helper()
	if strings.ReplaceAll(got, "\r\n", "\n") != want {
		t.Errorf("output differs: %s", firstDifference([]byte(got), []byte(want)))
	}
}

var (
	metadataHash              = regexp.MustCompile(`("(?:receiptHash|artifactHash)":")[a-f0-9]{64}"`)
	stagedHead                = regexp.MustCompile(`"head": "[0-9a-f]{40}"`)
	recordedNodeVersionInText = regexp.MustCompile(`\bv\d+\.\d+\.\d+\b`)
	recordedOS                = regexp.MustCompile(`\b(?:win32|linux|darwin)\b`)
	truncatedWorktree         = regexp.MustCompile(`(?i)(?:~|[a-z]:|/)[^"'<>\r\n]*?[/\\]+proofmemory-(?:<TMP>|[a-z0-9_-]+)(?:[/\\]+(?:t|tr|tre)?)?($|")`)
	recordedHash              = regexp.MustCompile(`^[a-f0-9]{64}$`)
	recordedNodeVersion       = regexp.MustCompile(`^v[0-9]+\.[0-9]+\.[0-9]+(?:[-+].*)?$`)
	recordedBriefID           = regexp.MustCompile(`B-[0-9a-f]{16}`)
	recordedGoTemp            = regexp.MustCompile(`(?i)(?:[a-z]:|/)[^"'<>\r\n]*?[/\\]+Test[^/\\:"'<>\r\n]*[0-9]+[/\\]+[0-9]{3}[/\\]*`)
	recordedWorktree          = regexp.MustCompile(`(?i)(?:file:/+|~|[a-z]:|/)[^"'<>\r\n]*?[/\\]+proofmemory-(?:<TMP>|[a-z0-9_-]+)[/\\]+tree(?:[/\\]+[a-z0-9_.-]+)*`)
	recordedRelativeRepo      = regexp.MustCompile(`relative-brief-[0-9]+`)
	recordedCLIImporter       = regexp.MustCompile(` imported from <WORKTREE>(/[a-zA-Z0-9_./-]*)?(\\")?(")`)
)

// Reference replies include environment metadata, generated ledger hashes and
// temporary paths. The tests also verify the original chains before comparison.
func portableJSON(t *testing.T, value any, briefIDs bool) any {
	t.Helper()
	switch v := value.(type) {
	case *jsjson.Object:
		out := jsjson.New()
		_, publication := v.Get("receipt").(*jsjson.Object)
		for _, key := range v.Keys(false) {
			item := v.Get(key)
			text, _ := item.(string)
			switch key {
			case "hash", "prevHash", "receiptHash", "artifactHash":
				if recordedHash.MatchString(text) && text != cliGenesisHash {
					item = "<HASH>"
				}
			case "digest":
				if publication && recordedHash.MatchString(text) {
					item = "<HASH>"
				}
			case "node":
				if recordedNodeVersion.MatchString(text) {
					item = "<NODE>"
				}
			case "platform":
				if text == "win32" || text == "linux" || text == "darwin" {
					item = "<PLATFORM>"
				}
			case "metadata":
				if strings.HasPrefix(text, "{") {
					item = metadataHash.ReplaceAllString(text, `$1<HASH>"`)
				}
			case "content_base64":
				// Publication requests carry the canonical receipt as an artifact.
				if v.String("content_type") == "application/json" && text != "" {
					data, err := base64.StdEncoding.DecodeString(text)
					check(t, err)
					item = portableJSON(t, parse(t, string(data)), briefIDs)
				}
			}
			out.Set(key, portableJSON(t, item, briefIDs))
		}
		return out
	case []any:
		out := make([]any, len(v))
		for i, item := range v {
			out[i] = portableJSON(t, item, briefIDs)
		}
		return out
	case string:
		v = normalizeWorktree(v)
		v = portableEnvironment(v)
		v = recordedGoTemp.ReplaceAllString(v, "<TMP>/")
		v = recordedRelativeRepo.ReplaceAllString(v, "<RELATIVE_REPO>")
		v = cliTimestampRE.ReplaceAllString(v, "<TIMESTAMP>")
		if briefIDs {
			v = recordedBriefID.ReplaceAllString(v, "<BRIEF_ID>")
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
		})
	}
	offsets[label]++
	return recordedTextAt(t, label, offsets[label])
}

func nextRecordedObject(t *testing.T, label string) *jsjson.Object {
	t.Helper()
	return parse(t, nextRecordedText(t, label)).(*jsjson.Object)
}

func compareRecordedLines(t *testing.T, path, label string, briefIDs bool) {
	t.Helper()
	got, err := os.ReadFile(path)
	check(t, err)
	if briefIDs {
		cliVerifyBrief(t, label, path)
	} else {
		cliVerifyLedger(t, label, path)
	}
	var lines []any
	for _, line := range strings.Split(strings.TrimSuffix(string(got), "\n"), "\n") {
		lines = append(lines, parse(t, line))
	}
	compareJSON(t, lines, parse(t, nextRecordedText(t, label)))
}

func portableEnvironment(v string) string {
	v = recordedNodeVersionInText.ReplaceAllString(v, "<NODE>")
	return recordedOS.ReplaceAllString(v, "<PLATFORM>")
}

func normalizeWorktree(v string) string {

	v = recordedWorktree.ReplaceAllStringFunc(v, func(path string) string {
		parts := strings.FieldsFunc(path, func(r rune) bool {
			return r == '/' || r == '\\'
		})
		for i := 0; i+1 < len(parts); i++ {
			if strings.HasPrefix(parts[i], "proofmemory-") && parts[i+1] == "tree" {
				return "<WORKTREE>/" + strings.Join(parts[i+2:], "/")
			}
		}
		return path
	})
	return truncatedWorktree.ReplaceAllString(v, "<WORKTREE>${1}")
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
