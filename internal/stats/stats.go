// Package stats keeps opt-in local usage counts so that savings are measured,
// not claimed.
//
// Recording is off unless the environment variable PROOFMEMORY_STATS is 1.
// Each recorded call appends one JSON line to <git common dir>/proofmemory/stats.jsonl.
// The line holds the command name, the output byte count, the elapsed
// milliseconds and the SHA-256 of the output. It never holds text, paths,
// queries or arguments. A failure to record never fails the command.
package stats

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"unicode"

	"github.com/loktrishal-05/proofmemory/internal/jsjson"
	"github.com/loktrishal-05/proofmemory/internal/run"
	"github.com/loktrishal-05/proofmemory/internal/safepath"
)

// EnvVar turns recording on when its value is 1.
const EnvVar = "PROOFMEMORY_STATS"

// FileName is the stats file inside the proofmemory directory of the Git common directory.
const FileName = "stats.jsonl"

// zeroHash is the all-zero SHA-256. An unknown output is stored as null and
// never equals this digest.
const zeroHash = "0000000000000000000000000000000000000000000000000000000000000000"

// maxEvents stops a damaged or hand-edited stats file from exhausting memory.
const maxEvents = 1 << 22

// Event is one call: the command name, the output byte count, the elapsed
// milliseconds and the SHA-256 of the output.
type Event struct {
	Command    string
	Bytes      int64
	Millis     int64
	OutputHash string
}

// Command is the per-command total. Repeated counts calls whose command and
// output hash were both seen before; RepeatedBytes adds the bytes they cost.
type Command struct {
	Calls         int64 `json:"calls"`
	Bytes         int64 `json:"bytes"`
	Millis        int64 `json:"millis"`
	Repeated      int64 `json:"repeated"`
	RepeatedBytes int64 `json:"repeatedBytes"`
}

// Summary holds the per-command totals keyed by command name.
type Summary struct {
	Commands map[string]*Command `json:"commands"`
}

// Enabled reports whether stats recording is on. Any value other than 1 is off.
func Enabled() bool {
	return os.Getenv(EnvVar) == "1"
}

// EventFor builds the event for one call. Hash the exact bytes written to
// stdout, before any text is formatted or printed.
func EventFor(command string, output []byte, elapsedMillis int64) Event {
	sum := sha256.Sum256(output)
	return Event{Command: command, Bytes: int64(len(output)), Millis: elapsedMillis, OutputHash: hex.EncodeToString(sum[:])}
}

func isHash(text string) bool {
	if len(text) != 64 || text == zeroHash {
		return false
	}
	_, err := hex.DecodeString(text)
	return err == nil
}

// normalize keeps a command name, never negative counts, and only a lowercase
// hex SHA-256 other than the all-zero digest. An unknown output hash becomes
// empty. A name with path separators or control characters is dropped.
func normalize(event Event) Event {
	out := Event{Command: event.Command, Bytes: max(event.Bytes, 0), Millis: max(event.Millis, 0)}
	hash := strings.ToLower(event.OutputHash)
	if isHash(hash) {
		out.OutputHash = hash
	}
	if !validName(out.Command) {
		out.Command = ""
	}
	return out
}

// validName allows a command name without path separators or control
// characters. Spaces are allowed because commands read "brief show".
func validName(name string) bool {
	if strings.TrimSpace(name) == "" || len(name) > 80 {
		return false
	}
	for _, r := range name {
		if unicode.IsControl(r) || r == '/' || r == '\\' {
			return false
		}
	}
	return true
}

// Path returns the stats file for the repository. It follows briefPath: the
// Git common directory makes worktrees of one clone share counts, a Git
// directory inside the checkout is refused because it could be staged, and
// safepath.SafePath refuses links and hard links.
func Path(repo string) (string, error) {
	repo, err := filepath.Abs(repo)
	if err != nil {
		return "", err
	}
	common, err := run.CommonDir(repo)
	if err != nil {
		return "", err
	}
	// The same test as briefPath: the common directory must be outside the
	// checkout, or reach it only through a normal .git directory. A custom Git
	// directory inside the checkout could itself be staged.
	if trackable(repo, common) {
		return "", errors.New("Refusing to store stats in a trackable directory")
	}
	return safepath.SafePath(common, "proofmemory/"+FileName)
}

// trackable reports whether dir lies inside the checkout without a .git
// component. It compares resolved paths because Windows reports short names
// for the same folder.
func trackable(repo, dir string) bool {
	repo, dir = resolve(repo), resolve(dir)
	rel, err := filepath.Rel(repo, dir)
	if err != nil || filepath.IsAbs(rel) {
		return false
	}
	if rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return false
	}
	return !slices.Contains(strings.Split(rel, string(filepath.Separator)), ".git")
}

func resolve(dir string) string {
	if resolved, err := filepath.EvalSymlinks(dir); err == nil {
		return resolved
	}
	return dir
}

// entry is the one stored JSON object. The keys are the whole contract of the file.
func entry(event Event) *jsjson.Object {
	out := jsjson.New("command", event.Command, "bytes", event.Bytes, "millis", event.Millis)
	if event.OutputHash == "" {
		out.Set("sha256", nil)
	} else {
		out.Set("sha256", event.OutputHash)
	}
	return out
}

// Record appends one JSON line for the event when recording is on.
func Record(repoDir string, event Event) error {
	if !Enabled() {
		return nil
	}
	event = normalize(event)
	if event.Command == "" {
		return errors.New("stats: invalid command name")
	}
	file, err := Path(repoDir)
	if err != nil {
		return err
	}
	line := jsjson.CanonicalJSON(entry(event)) + "\n"
	// One appended line needs no lock, so a stale lock can never stall a command.
	if err := safepath.Check(file); err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(file), 0777); err != nil {
		return err
	}
	f, err := safepath.Open(file, os.O_CREATE|os.O_APPEND|os.O_WRONLY)
	if err != nil {
		return err
	}
	_, writeErr := f.WriteString(line)
	closeErr := f.Close()
	return errors.Join(writeErr, closeErr)
}

// Summarize counts calls, bytes, milliseconds and repeated reads from the
// recorded lines. A line that is not a stats entry is skipped, and an
// unterminated last line counts as damaged. A call with an unknown output
// hash is never a repeated read.
func Summarize(data []byte) Summary {
	summary := Summary{Commands: map[string]*Command{}}
	seen := map[string]map[string]bool{}
	lines := 0
	for len(data) > 0 {
		end := bytes.IndexByte(data, '\n')
		if end < 0 {
			break
		}
		line := data[:end]
		data = data[end+1:]
		lines++
		if lines > maxEvents {
			break
		}
		event, ok := parseEvent(line)
		if !ok {
			continue
		}
		total := summary.Commands[event.Command]
		if total == nil {
			total = &Command{}
			summary.Commands[event.Command] = total
		}
		total.Calls++
		total.Bytes += event.Bytes
		total.Millis += event.Millis
		if event.OutputHash == "" {
			continue
		}
		hashes := seen[event.Command]
		if hashes == nil {
			hashes = map[string]bool{}
			seen[event.Command] = hashes
		}
		if hashes[event.OutputHash] {
			total.Repeated++
			total.RepeatedBytes += event.Bytes
		} else {
			hashes[event.OutputHash] = true
		}
	}
	return summary
}

// parseEvent reads one line. It accepts only the stored shape: a command word,
// two non-negative integral counts and a 64-hex SHA-256 or null.
func parseEvent(line []byte) (Event, bool) {
	parsed, err := jsjson.Parse(jsjson.DecodeBytes(line))
	if err != nil {
		return Event{}, false
	}
	object, ok := parsed.(*jsjson.Object)
	if !ok || object == nil {
		return Event{}, false
	}
	command, ok := object.Get("command").(string)
	if !ok || !validName(command) {
		return Event{}, false
	}
	count, ok := countBytes(object.Get("bytes"))
	if !ok {
		return Event{}, false
	}
	millis, ok := countBytes(object.Get("millis"))
	if !ok {
		return Event{}, false
	}
	hash := ""
	raw := object.Get("sha256")
	if raw != jsjson.Undefined && raw != nil {
		text, ok := raw.(string)
		if !ok {
			return Event{}, false
		}
		hash = strings.ToLower(text)
		if !isHash(hash) {
			return Event{}, false
		}
	}
	return Event{Command: command, Bytes: count, Millis: millis, OutputHash: hash}, true
}

// countBytes reads a recorded count. jsjson.Parse returns whole numbers as
// float64, so exact integral floats and Go integers are accepted up to 2^53-1,
// the same limit JavaScript reads exactly.
func countBytes(value any) (int64, bool) {
	const maxSafe = 1<<53 - 1
	var f float64
	switch v := value.(type) {
	case int:
		f = float64(v)
	case int64:
		f = float64(v)
	case float64:
		f = v
	default:
		return 0, false
	}
	if math.IsNaN(f) || math.IsInf(f, 0) || math.Trunc(f) != f || f < 0 || f > maxSafe {
		return 0, false
	}
	return int64(f), true
}

// Show reads the repository's recorded calls and adds them up. A missing
// stats file is an empty summary.
func Show(repoDir string) (Summary, error) {
	file, err := Path(repoDir)
	if err != nil {
		return Summary{Commands: map[string]*Command{}}, err
	}
	data, err := readFile(file)
	if err != nil {
		return Summary{Commands: map[string]*Command{}}, err
	}
	return Summarize(data), nil
}

// readFile reads the stats file through the same checked path as writes.
func readFile(file string) ([]byte, error) {
	f, err := safepath.Open(file, os.O_RDONLY)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return io.ReadAll(f)
}
