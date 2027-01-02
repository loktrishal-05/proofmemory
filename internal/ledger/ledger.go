// Package ledger ports FlakeLedger's src/ledger.ts.
// Copyright 2026 Loktrishal k. Apache-2.0.
package ledger

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"

	"github.com/loktrishal-05/proofmemory/internal/jsjson"
	"github.com/loktrishal-05/proofmemory/internal/safepath"
	"github.com/loktrishal-05/proofmemory/internal/security"
)

const maxLedgerBytes = 64 << 20

const Genesis = "0000000000000000000000000000000000000000000000000000000000000000"

func SHA256(s string) string {
	return fmt.Sprintf("%x", sha256.Sum256([]byte(s)))
}

func Scrub(text string, secrets []string) (string, error) {
	clean, err := security.Redact(text, security.Options{Legacy: true, Secrets: secrets})
	if err != nil {
		return "", err
	}
	return clean.(string), nil
}

func Diagnostic(err any) string {
	// Ambient environment values have already been decoded as UTF-8.
	text, _ := Scrub(diagnosticText(err), nil)
	if i := strings.IndexAny(text, "\r\n"); i >= 0 {
		text = text[:i]
	}
	return jsjson.Prefix(text, 300)
}

func diagnosticText(value any) string {
	if err, ok := value.(error); ok {
		return err.Error()
	}
	switch v := jsjson.ValueOf(value).(type) {
	case nil:
		return "null"
	case string:
		return v
	case float64:
		switch {
		case math.IsNaN(v):
			return "NaN"
		case math.IsInf(v, 1):
			return "Infinity"
		case math.IsInf(v, -1):
			return "-Infinity"
		}
		return jsjson.Stringify(v, 0)
	case *jsjson.Object:
		return "[object Object]"
	case []any:
		parts := make([]string, len(v))
		for i, item := range v {
			if item != nil && item != jsjson.Undefined {
				parts[i] = diagnosticText(item)
			}
		}
		return strings.Join(parts, ",")
	}
	if value == jsjson.Undefined {
		return "undefined"
	}
	return fmt.Sprint(value)
}

func RedactedJSON(record any, space int, extraSecrets []string) (string, error) {
	v, err := jsjson.Parse(jsjson.Stringify(record, 0))
	if err != nil {
		return "", err
	}
	clean, err := redactRecord(v, extraSecrets)
	if err != nil {
		return "", err
	}
	return jsjson.Stringify(clean, space), nil
}

func redactRecord(record any, extraSecrets []string) (any, error) {
	secrets := append(security.EnvironmentSecrets(nil), extraSecrets...)
	return security.Redact(record, security.Options{Legacy: true, Secrets: secrets})
}

type Verification struct {
	OK          bool
	FirstBadSeq int
	Reason      string
}

func VerifyChain(records []any) Verification {
	previous := Genesis
	for i, v := range records {
		bad := func(reason string) Verification {
			return Verification{FirstBadSeq: i + 1, Reason: reason}
		}
		v = jsjson.ValueOf(v)
		o, ok := v.(*jsjson.Object)
		if !ok {
			if _, array := v.([]any); array {
				return bad("Unexpected sequence number")
			}
			return bad("Invalid record")
		}
		if o.Get("seq") != float64(i+1) && o.Get("seq") != i+1 {
			return bad("Unexpected sequence number")
		}
		if o.Get("prevHash") != previous {
			return bad("Broken prevHash")
		}
		expected := SHA256(previous + jsjson.CanonicalJSON(o.Without("hash")))
		if o.Get("hash") != expected {
			return bad("Hash mismatch")
		}
		previous = expected
	}
	return Verification{OK: true}
}

type InvalidLedgerJSON struct {
	FirstBadSeq int
	Records     []any
}

func (e *InvalidLedgerJSON) Error() string {
	return fmt.Sprintf("Invalid ledger JSON at line %d", len(e.Records)+1)
}

type Lines struct {
	Records     []any
	Bytes       int64
	DroppedTail bool
	Tail        string
}

func LoadLines(path string) (Lines, error) {
	file, err := filepath.Abs(path)
	if err != nil {
		return Lines{}, err
	}
	tails.Delete(file)
	f, err := safepath.Open(file, os.O_RDONLY)
	if errors.Is(err, os.ErrNotExist) {
		return Lines{}, nil
	}
	if err != nil {
		return Lines{}, err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, maxLedgerBytes+1))
	if err != nil {
		return Lines{}, err
	}
	if len(data) > maxLedgerBytes {
		return Lines{}, errors.New("Ledger exceeds 64 MiB")
	}
	var lines Lines
	for len(data) > 0 {
		end := bytes.IndexByte(data, '\n')
		if end < 0 {
			lines.DroppedTail = true
			lines.Tail = jsjson.DecodeBytes(data)
			break
		}
		v, err := jsjson.Parse(jsjson.DecodeBytes(data[:end]))
		if err != nil {
			bad := VerifyChain(lines.Records).FirstBadSeq
			if bad == 0 {
				bad = len(lines.Records) + 1
			}
			return Lines{}, &InvalidLedgerJSON{bad, lines.Records}
		}
		lines.Records = append(lines.Records, v)
		lines.Bytes += int64(end + 1)
		data = data[end+1:]
	}
	return lines, nil
}

type Recovery struct {
	Lines
	Seq  int
	Hash string
}

// RecoverLedger is writer-only. The receipt store first checks whether
// dropping an unterminated line would discard a complete record.
func RecoverLedger(path string) (Recovery, error) {
	lines, err := LoadLines(path)
	if err != nil {
		return Recovery{}, err
	}
	if result := VerifyChain(lines.Records); !result.OK {
		return Recovery{}, fmt.Errorf("Invalid ledger at line %d: %s", result.FirstBadSeq, result.Reason)
	}
	if lines.DroppedTail {
		f, err := safepath.Open(path, os.O_WRONLY)
		if err != nil {
			return Recovery{}, err
		}
		defer f.Close()
		if err := f.Truncate(lines.Bytes); err != nil {
			return Recovery{}, err
		}
	}
	if err := os.MkdirAll(filepath.Dir(path), 0777); err != nil {
		return Recovery{}, err
	}
	seq := len(lines.Records)
	hash := Genesis
	if seq > 0 {
		hash = lines.Records[seq-1].(*jsjson.Object).String("hash")
	}
	return Recovery{lines, seq, hash}, nil
}

type tail struct {
	seq  int
	hash string
	size int64
	last []byte
}

var tails sync.Map // absolute path -> tail, with one writer per ledger

func checkedTail(path string) (tail, error) {
	if value, ok := tails.Load(path); ok {
		cached := value.(tail)
		f, err := safepath.Open(path, os.O_RDONLY)
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			return tail{}, err
		}
		if err == nil {
			defer f.Close()
			info, err := f.Stat()
			if err != nil {
				return tail{}, err
			}
			if info.Size() == cached.size {
				actual := make([]byte, len(cached.last))
				_, err = f.ReadAt(actual, cached.size-int64(len(actual)))
				if err != nil || !bytes.Equal(actual, cached.last) {
					return tail{}, fmt.Errorf("Invalid ledger at line %d: cached tail mismatch", cached.seq)
				}
				return cached, nil
			}
		}
	}
	r, err := RecoverLedger(path)
	return tail{seq: r.Seq, hash: r.Hash, size: r.Bytes}, err
}

// AppendLine requires exclusive writer access. Use store.Record for receipts.
func AppendLine(path string, record any, afterSync func(), extraSecrets []string) (*jsjson.Object, error) {
	file, err := filepath.Abs(path)
	if err != nil {
		return nil, err
	}
	original, err := jsjson.Parse(jsjson.Stringify(record, 0))
	if err != nil {
		return nil, err
	}
	v, err := redactRecord(original, extraSecrets)
	if err != nil {
		return nil, err
	}
	if before, ok := original.(*jsjson.Object); ok {
		after, _ := v.(*jsjson.Object)
		// Text may be redacted. The fields that decide what an event does may not.
		keys := []string{"type", "kind", "id", "receiptId", "successor", "goalId", "ruleKey", "verdict", "confirmedBy"}
		if before.String("kind") == "close" {
			// A close entry names the note to close in its text.
			keys = append(keys, "text")
		}
		for _, key := range keys {
			if jsjson.CanonicalJSON(before.Get(key)) != jsjson.CanonicalJSON(after.Get(key)) {
				return nil, errors.New("Redaction would change a ledger event field")
			}
		}
	}
	var fields *jsjson.Object
	switch value := v.(type) {
	case *jsjson.Object:
		fields = value
	case []any:
		fields = jsjson.New()
		for i, element := range value {
			fields.Set(strconv.Itoa(i), element)
		}
	default:
		return nil, errors.New("expected a ledger object")
	}
	prior, err := checkedTail(file)
	if err != nil {
		return nil, err
	}
	entry := fields.Without("hash")
	entry.Set("seq", float64(prior.seq+1))
	entry.Set("prevHash", prior.hash)
	hash := SHA256(prior.hash + jsjson.CanonicalJSON(entry))
	entry.Set("hash", hash)
	line := []byte(jsjson.CanonicalJSON(entry) + "\n")
	if prior.size+int64(len(line)) > maxLedgerBytes {
		return nil, errors.New("Ledger exceeds 64 MiB")
	}
	f, err := safepath.Open(file, os.O_CREATE|os.O_APPEND|os.O_WRONLY)
	if err != nil {
		return nil, err
	}
	if err := writeLine(f, line, afterSync); err != nil {
		return nil, err
	}
	tails.Store(file, tail{prior.seq + 1, hash, prior.size + int64(len(line)), line})
	return entry, nil
}

func writeLine(f *os.File, line []byte, afterSync func()) (err error) {
	defer func() {
		closeErr := f.Close()
		if err == nil {
			err = closeErr
		}
	}()
	if _, err := f.Write(line); err != nil {
		return err
	}
	if err := f.Sync(); err != nil {
		return err
	}
	if afterSync != nil {
		afterSync()
	}
	return nil
}
