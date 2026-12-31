package parity

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/loktrishal-05/proofmemory/internal/brief"
	contextfit "github.com/loktrishal-05/proofmemory/internal/context"
	"github.com/loktrishal-05/proofmemory/internal/gate"
	"github.com/loktrishal-05/proofmemory/internal/handoff"
	"github.com/loktrishal-05/proofmemory/internal/jsjson"
	"github.com/loktrishal-05/proofmemory/internal/ledger"
	"github.com/loktrishal-05/proofmemory/internal/meko"
	"github.com/loktrishal-05/proofmemory/internal/memory"
	"github.com/loktrishal-05/proofmemory/internal/store"
)

func s3IntPtr(v int) *int       { return &v }
func s3StrPtr(v string) *string { return &v }
func s3BoolPtr(v bool) *bool    { return &v }

func s3Bridge(t *testing.T, command, repo string, fields ...any) *jsjson.Object {
	t.Helper()
	request := jsjson.New(fields...)
	request.Set("command", command)
	request.Set("repo", repo)
	file := filepath.Join(t.TempDir(), "request.json")
	check(t, os.WriteFile(file, []byte(jsjson.Stringify(request, 0)), 0600))
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "node", "slice3_bridge.mjs", file)
	cmd.Env = append(os.Environ(), "NODE_OPTIONS=")
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("TypeScript %s: %v\n%s", command, err, stderr.String())
	}
	return parse(t, string(out)).(*jsjson.Object)
}

func s3ErrorKind(err error) string {
	var invalid *gate.InvalidInput
	if errors.As(err, &invalid) {
		return "InvalidInput"
	}
	var policy *memory.PolicyError
	if errors.As(err, &policy) {
		return "PolicyError"
	}
	var unavail *meko.MekoUnavailable
	if errors.As(err, &unavail) {
		return "MekoUnavailable"
	}
	return "Error"
}

func s3CompareErr(t *testing.T, goErr error, ts *jsjson.Object) {
	t.Helper()
	if goErr == nil {
		t.Fatalf("expected Go error matching TS %s", jsjson.Stringify(ts, 0))
	}
	if ts.Get("kind") == jsjson.Undefined {
		t.Fatalf("expected TS error matching Go %s: %s, got %s", s3ErrorKind(goErr), goErr.Error(), jsjson.Stringify(ts, 0))
	}
	compareJSON(t, jsjson.New("kind", s3ErrorKind(goErr), "message", goErr.Error()), ts)
}

func s3MustResult(t *testing.T, ts *jsjson.Object) any {
	t.Helper()
	if ts.Get("kind") != jsjson.Undefined {
		t.Fatalf("unexpected TypeScript error: %s", jsjson.Stringify(ts, 0))
	}
	return ts.Get("result")
}

func s3LastTimestamp(t *testing.T, path, field string) string {
	t.Helper()
	lines, err := ledger.LoadLines(path)
	check(t, err)
	if len(lines.Records) == 0 {
		t.Fatalf("no records in %s", path)
	}
	return lines.Records[len(lines.Records)-1].(*jsjson.Object).String(field)
}

func s3CompareFiles(t *testing.T, goPath, tsPath string) {
	t.Helper()
	a, err := os.ReadFile(goPath)
	check(t, err)
	b, err := os.ReadFile(tsPath)
	check(t, err)
	if !bytes.Equal(a, b) {
		t.Fatalf("files differ:\nGo (%s):\n%s\nTS (%s):\n%s", goPath, string(a), tsPath, string(b))
	}
}

func s3CopyRepo(t *testing.T, src, base string) string {
	t.Helper()
	dst := filepath.Join(t.TempDir(), "typescript checkout")
	gitFixture(t, src, "worktree", "add", "--detach", "--quiet", dst, base)
	t.Cleanup(func() {
		gitFixture(t, src, "worktree", "remove", "--force", dst)
	})
	return dst
}

func s3CopyLedger(t *testing.T, fromRepo, toRepo string) {
	t.Helper()
	data, err := os.ReadFile(store.LedgerPath(fromRepo))
	check(t, err)
	check(t, os.MkdirAll(filepath.Dir(store.LedgerPath(toRepo)), 0777))
	check(t, os.WriteFile(store.LedgerPath(toRepo), data, 0600))
}

func s3RecordBoth(t *testing.T, goRepo, tsRepo string, entry *jsjson.Object) {
	t.Helper()
	got, err := store.Record(goRepo, entry, nil)
	check(t, err)
	want := tsGate(t, "record", tsRepo, "entry", entry)
	compareJSON(t, got, want.Get("result"))
	s3CompareFiles(t, store.LedgerPath(goRepo), store.LedgerPath(tsRepo))
}

func s3StripElapsed(t *testing.T, report *jsjson.Object) *jsjson.Object {
	t.Helper()
	elapsed, ok := report.Get("elapsedMs").(float64)
	if !ok || elapsed < 0 || elapsed != float64(int64(elapsed)) {
		t.Fatalf("invalid elapsedMs: %v", report.Get("elapsedMs"))
	}
	return report.Without("elapsedMs")
}

func s3StripCheckElapsed(t *testing.T, report *jsjson.Object) *jsjson.Object {
	t.Helper()
	out := jsjson.New("verdict", report.Get("verdict"))
	rawChecks, _ := report.Get("checks").([]any)
	checks := make([]any, len(rawChecks))
	for i, raw := range rawChecks {
		c := raw.(*jsjson.Object)
		copyObj := c.Without("review")
		copyObj.Set("review", s3StripElapsed(t, c.Get("review").(*jsjson.Object)))
		checks[i] = copyObj
	}
	out.Set("checks", checks)
	return out
}

type s3Schema struct {
	name string
	keys []string
}

var s3DefaultSchemas = []s3Schema{
	{"conversation_create", []string{"agent_id", "datapack_id", "metadata", "run_id", "session_id", "title"}},
	{"memory_add", []string{"agent_id", "conversation_id", "datapack_id", "messages", "metadata", "run_id", "text"}},
	{"memory_get_all", []string{"agent_id", "conversation_id", "datapack_id", "mine", "page", "page_size", "promoted", "run_id", "user_id"}},
	{"memory_promote", []string{"agent_id", "conversation_id", "datapack_id", "memory_ids"}},
	{"knowledgebase_search", []string{"agent_id", "conversation_id", "datapack_id", "limit", "query", "skip_conversation"}},
	{"conversation_add_message", []string{"agent_id", "conversation_id", "datapack_id", "input", "metadata", "output", "plan", "reasoning", "seed"}},
	{"knowledgebase_upload_document", []string{"agent_id", "content_hash", "content_head_base64", "conversation_id", "datapack_id", "filename", "size"}},
	{"knowledgebase_document_status", []string{"agent_id", "conversation_id", "datapack_id", "document_key"}},
	{"artifact_put", []string{"agent_id", "content_base64", "content_type", "conversation_id", "datapack_id", "filename"}},
}

type s3FakeMeko struct {
	mu          sync.Mutex
	server      *httptest.Server
	private     []*jsjson.Object
	promoted    []*jsjson.Object
	files       []string
	calls       []any
	requests    []any
	schemas     []s3Schema
	afterCall   func(name string)
	loseReplyOf string
}

func s3StartFakeMeko(t *testing.T) *s3FakeMeko {
	t.Helper()
	f := &s3FakeMeko{
		calls:    []any{},
		requests: []any{},
		schemas:  append([]s3Schema(nil), s3DefaultSchemas...),
	}
	f.server = httptest.NewServer(http.HandlerFunc(f.handle))
	t.Cleanup(f.server.Close)
	return f
}

func (f *s3FakeMeko) connect(key string) *meko.Client {
	return meko.New(key, "d1", f.server.URL+"/mcp")
}

func (f *s3FakeMeko) snapshot() *jsjson.Object {
	f.mu.Lock()
	defer f.mu.Unlock()
	priv := make([]any, len(f.private))
	for i, row := range f.private {
		priv[i] = row
	}
	prom := make([]any, len(f.promoted))
	for i, row := range f.promoted {
		prom[i] = row
	}
	files := make([]any, len(f.files))
	for i, s := range f.files {
		files[i] = s
	}
	return jsjson.New(
		"calls", append([]any(nil), f.calls...),
		"requests", append([]any(nil), f.requests...),
		"private", priv,
		"promoted", prom,
		"files", files,
	)
}

func (f *s3FakeMeko) schemaKeys(name string) ([]string, bool) {
	for _, s := range f.schemas {
		if s.name == name {
			return s.keys, true
		}
	}
	return nil, false
}

func (f *s3FakeMeko) containsKey(keys []string, key string) bool {
	for _, k := range keys {
		if k == key {
			return true
		}
	}
	return false
}

func (f *s3FakeMeko) runToolLocked(name string, args *jsjson.Object) *jsjson.Object {
	switch name {
	case "conversation_create":
		return jsjson.New("id", "c1")
	case "artifact_put":
		return jsjson.New("content_hash", "h")
	case "memory_add":
		row := jsjson.New("id", fmt.Sprintf("m%d", len(f.private)+1), "data", args.Get("text"))
		f.private = append(f.private, row)
		return jsjson.New("results", []any{})
	case "memory_get_all":
		promoted := args.Get("promoted") == true
		rows := f.private
		key := "memories"
		if promoted {
			rows = f.promoted
			key = "promoted_memories"
		}
		pageIdx := int(args.Get("page").(float64)) - 1
		pageSlice := []any{}
		if pageIdx >= 0 && pageIdx < len(rows) {
			pageSlice = append(pageSlice, rows[pageIdx])
		}
		totalPages := len(rows)
		if totalPages < 1 {
			totalPages = 1
		}
		return jsjson.New(key, pageSlice, "total_pages", float64(totalPages))
	case "memory_promote":
		rawIDs, _ := args.Get("memory_ids").([]any)
		want := map[string]bool{}
		for _, id := range rawIDs {
			if s, ok := id.(string); ok {
				want[s] = true
			}
		}
		var kept []*jsjson.Object
		for _, row := range f.private {
			if want[row.String("id")] {
				f.promoted = append(f.promoted, row)
			} else {
				kept = append(kept, row)
			}
		}
		f.private = kept
		return jsjson.New("inserted_ids", args.Get("memory_ids"))
	case "conversation_add_message":
		return jsjson.New("id", args.Get("seed"))
	case "knowledgebase_upload_document":
		wantHash := args.String("content_hash")
		known := false
		for _, content := range f.files {
			sum := sha256.Sum256([]byte(content))
			if hex.EncodeToString(sum[:]) == wantHash {
				known = true
				break
			}
		}
		if known {
			return jsjson.New("already_uploaded", true, "url", "")
		}
		return jsjson.New("url", f.server.URL+"/upload", "fields", jsjson.New("policy", "p"), "key", "k1")
	case "knowledgebase_document_status":
		return jsjson.New("state", "completed")
	default:
		results := make([]any, 0, len(f.promoted)+len(f.files))
		for _, row := range f.promoted {
			results = append(results, jsjson.New(
				"chunk_text", row.Get("data"),
				"metadata_filters", jsjson.New("source", "memory", "memory_id", row.Get("id")),
			))
		}
		for i, content := range f.files {
			results = append(results, jsjson.New(
				"document_id", fmt.Sprintf("d%d", i+1),
				"chunk_text", content,
				"metadata_filters", jsjson.New(),
			))
		}
		return jsjson.New("results", results)
	}
}

func (f *s3FakeMeko) handle(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path == "/upload" {
		if err := r.ParseMultipartForm(32 << 20); err != nil {
			w.WriteHeader(400)
			return
		}
		file, _, err := r.FormFile("file")
		if err != nil {
			w.WriteHeader(400)
			return
		}
		defer file.Close()
		data, err := io.ReadAll(file)
		if err != nil {
			w.WriteHeader(500)
			return
		}
		f.mu.Lock()
		f.files = append(f.files, string(data))
		f.mu.Unlock()
		w.WriteHeader(204)
		return
	}
	bodyBytes, err := io.ReadAll(r.Body)
	if err != nil {
		w.WriteHeader(500)
		return
	}
	parsed, err := jsjson.Parse(string(bodyBytes))
	if err != nil {
		w.WriteHeader(400)
		return
	}
	message := parsed.(*jsjson.Object)
	if r.Header.Get("Authorization") != "Bearer test-key" {
		w.WriteHeader(401)
		return
	}
	if message.Get("id") == jsjson.Undefined {
		w.WriteHeader(202)
		return
	}
	method := message.String("method")
	result := jsjson.New("protocolVersion", "2025-06-18", "capabilities", jsjson.New(), "serverInfo", jsjson.New())
	var after func(string)
	var calledName string
	lose := false
	switch method {
	case "tools/list":
		f.mu.Lock()
		tools := make([]any, len(f.schemas))
		for i, s := range f.schemas {
			props := jsjson.New()
			for _, k := range s.keys {
				props.Set(k, jsjson.New())
			}
			tools[i] = jsjson.New("name", s.name, "inputSchema", jsjson.New("properties", props))
		}
		f.mu.Unlock()
		result = jsjson.New("tools", tools)
	case "tools/call":
		params := message.Get("params").(*jsjson.Object)
		name := params.String("name")
		args := params.Get("arguments").(*jsjson.Object)
		f.mu.Lock()
		f.calls = append(f.calls, name)
		f.requests = append(f.requests, jsjson.New("name", name, "args", args))
		keys, exists := f.schemaKeys(name)
		var unknown []string
		for _, k := range args.Keys(false) {
			if !exists || !f.containsKey(keys, k) {
				unknown = append(unknown, k)
			}
		}
		var value *jsjson.Object
		if len(unknown) > 0 {
			value = jsjson.New("error", "unknown arguments: "+strings.Join(unknown, ","))
		} else {
			value = f.runToolLocked(name, args)
		}
		after = f.afterCall
		calledName = name
		if f.loseReplyOf == name {
			f.loseReplyOf = ""
			lose = true
		}
		f.mu.Unlock()
		if after != nil {
			after(calledName)
		}
		result = jsjson.New("content", []any{jsjson.New("type", "text", "text", jsjson.Stringify(value, 0))})
		if lose {
			if hj, ok := w.(http.Hijacker); ok {
				if conn, _, err := hj.Hijack(); err == nil {
					conn.Close()
					return
				}
			}
			w.WriteHeader(500)
			return
		}
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Mcp-Session-Id", "s1")
	payload := jsjson.Stringify(jsjson.New("jsonrpc", "2.0", "id", message.Get("id"), "result", result), 0)
	_, _ = fmt.Fprintf(w, "event: message\ndata: %s\n\n", payload)
}

func s3CloneFakeObj(f *s3FakeMeko) *jsjson.Object {
	f.mu.Lock()
	defer f.mu.Unlock()
	priv := make([]any, len(f.private))
	for i, r := range f.private {
		priv[i] = r
	}
	prom := make([]any, len(f.promoted))
	for i, r := range f.promoted {
		prom[i] = r
	}
	files := make([]any, len(f.files))
	for i, s := range f.files {
		files[i] = s
	}
	return jsjson.New("private", priv, "promoted", prom, "files", files)
}

func TestMekoParity(t *testing.T) {
	t.Run("checkMekoError", func(t *testing.T) {
		cases := []struct {
			name    string
			value   any
			isError bool
			text    string
		}{
			{"ok", jsjson.New("ok", true), false, ""},
			{"err-string", jsjson.New("error", "denied"), false, ""},
			{"err-obj", jsjson.New("error", jsjson.New("message", "denied")), false, ""},
			{"isError", jsjson.New("isError", true, "content", []any{jsjson.New("type", "text", "text", "denied")}), false, ""},
			{"success-false", jsjson.New("success", false, "detail", "denied"), false, ""},
			{"ok-false", jsjson.New("ok", false, "message", "denied"), false, ""},
			{"status-error", jsjson.New("status", "error", "message", "denied"), false, ""},
			{"status-failed", jsjson.New("status", "failed", "detail", "denied"), false, ""},
			{"fallback", jsjson.New("error", true), false, ""},
			{"zero-detail", jsjson.New("detail", float64(0), "isError", true), false, ""},
			{"truncate-emoji", jsjson.New("error", strings.Repeat("a", 299)+"😀"), false, ""},
			{"arg-isError", jsjson.New(), true, "raw text"},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				err := meko.CheckMekoError("knowledgebase_search", tc.value, tc.isError, tc.text)
				ts := s3Bridge(t, "check-meko-error", "", "name", "knowledgebase_search", "value", tc.value, "isError", tc.isError, "text", tc.text)
				if err == nil {
					if s3MustResult(t, ts) != nil {
						t.Fatalf("expected nil TS result, got %s", jsjson.Stringify(ts, 0))
					}
					return
				}
				s3CompareErr(t, err, ts)
			})
		}
	})

	t.Run("fromEnvironment missing", func(t *testing.T) {
		t.Setenv("MEKO_API_KEY", "")
		t.Setenv("MEKO_DATAPACK_ID", "")
		_, err := meko.FromEnvironment()
		ts := s3Bridge(t, "meko-from-env", "", "env", jsjson.New("MEKO_API_KEY", nil, "MEKO_DATAPACK_ID", nil))
		s3CompareErr(t, err, ts)
	})

	t.Run("checkTools and auth", func(t *testing.T) {
		fake := s3StartFakeMeko(t)
		problems, err := fake.connect("test-key").CheckTools()
		check(t, err)
		ts := s3MustResult(t, s3Bridge(t, "meko-check-tools", "")).(*jsjson.Object)
		compareJSON(t, jsjson.New("problems", problems, "state", fake.snapshot()), ts)

		_, authErr := fake.connect("wrong").Search("q", 5)
		tsAuth := s3Bridge(t, "meko-check-tools", "", "key", "wrong")
		// Wait: CheckTools fails at initialize with 401 too, compare directly.
		_, authErr2 := fake.connect("wrong").CheckTools()
		s3CompareErr(t, authErr2, tsAuth)
		if authErr == nil {
			t.Fatal("expected search auth failure")
		}

		fake2 := s3StartFakeMeko(t)
		schemaMap := jsjson.New()
		for i := range fake2.schemas {
			if fake2.schemas[i].name == "memory_promote" {
				fake2.schemas[i].keys = []string{"conversation_id"}
			}
			keys := make([]any, len(fake2.schemas[i].keys))
			for j, k := range fake2.schemas[i].keys {
				keys[j] = k
			}
			schemaMap.Set(fake2.schemas[i].name, keys)
		}
		problems2, err := fake2.connect("test-key").CheckTools()
		check(t, err)
		ts2 := s3MustResult(t, s3Bridge(t, "meko-check-tools", "", "fake", jsjson.New("schemas", schemaMap))).(*jsjson.Object)
		compareJSON(t, jsjson.New("problems", problems2, "state", fake2.snapshot()), ts2)
	})

	t.Run("findMemory pagination and rewording", func(t *testing.T) {
		id := "PM-0123456789abcdef"
		hash := "deadbeef"
		text := "[" + id + "] Original claim"
		fake := s3StartFakeMeko(t)
		fake.private = []*jsjson.Object{
			jsjson.New("id", "trace", "data", "Share "+id, "metadata", jsjson.New("receiptId", id)),
			jsjson.New("id", "bad", "data", "Reworded without id", "metadata", jsjson.Stringify(jsjson.New("receiptHash", hash), 0)),
			jsjson.New("id", "good", "data", "Reworded ["+id+"]", "metadata", jsjson.Stringify(jsjson.New("receiptHash", hash), 0)),
		}
		fakeObj := s3CloneFakeObj(fake)
		found, err := fake.connect("test-key").FindMemory(text, id, hash, false, nil)
		check(t, err)
		var goFound any
		if found != nil {
			goFound = found
		}
		ts := s3MustResult(t, s3Bridge(t, "meko-find-memory", "",
			"fake", fakeObj, "text", text, "receiptId", id, "receiptHash", hash, "promoted", false)).(*jsjson.Object)
		compareJSON(t, jsjson.New("found", goFound, "state", fake.snapshot()), ts)
	})

	t.Run("uploadDocument and search", func(t *testing.T) {
		fake := s3StartFakeMeko(t)
		content := "# Style\n\nUse two spaces.\n"
		client := fake.connect("test-key")
		first, err := client.UploadDocument("style.md", []byte(content))
		check(t, err)
		second, err := client.UploadDocument("style.md", []byte(content))
		check(t, err)
		searchRes, err := client.Search("style", 20)
		check(t, err)
		ts := s3MustResult(t, s3Bridge(t, "meko-upload-and-search", "",
			"filename", "style.md", "content", content, "query", "style", "limit", 20)).(*jsjson.Object)
		compareJSON(t, jsjson.New("first", first, "second", second, "search", searchRes, "state", fake.snapshot()), ts)
	})

	t.Run("http errors and unreadable replies", func(t *testing.T) {
		cases := []struct {
			name   string
			status int
			ctype  string
			body   string
		}{
			{"http-500", 500, "application/json", "{}"},
			{"bad-json", 200, "application/json", "not json"},
			{"rpc-error", 200, "application/json", `{"jsonrpc":"2.0","id":1,"error":{"message":"boom"}}`},
			{"missing-id", 200, "application/json", `{"jsonrpc":"2.0","id":99,"result":{}}`},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					w.Header().Set("Content-Type", tc.ctype)
					w.WriteHeader(tc.status)
					_, _ = w.Write([]byte(tc.body))
				}))
				defer srv.Close()
				_, err := meko.New("test-key", "d1", srv.URL).Search("q", 5)
				ts := s3Bridge(t, "meko-url-search", "", "url", srv.URL, "query", "q", "limit", 5)
				s3CompareErr(t, err, ts)
			})
		}
	})
}

func TestContextPackParity(t *testing.T) {
	diagnostics := contextfit.Diagnostics{
		Ref:                   "HEAD",
		Commit:                strings.Repeat("a", 40),
		Source:                "caller",
		NotTrueHere:           []contextfit.Warning{{ID: "PM-0000000000000003", RuleKey: "stale", Why: "Assertion failed"}},
		CouldNotCheck:         []contextfit.Warning{{ID: "PM-0000000000000004", RuleKey: "unknown", Why: "Proof test error"}},
		MissingReceiptIds:     []string{"PM-0000000000000005"},
		NextSteps:             []string{"Synchronise the trusted ledger for this project and retry recall."},
		IgnoredWithoutReceipt: 2,
	}
	diagToObj := func(d contextfit.Diagnostics) *jsjson.Object {
		nt := make([]any, len(d.NotTrueHere))
		for i, w := range d.NotTrueHere {
			nt[i] = jsjson.New("id", w.ID, "ruleKey", w.RuleKey, "why", w.Why)
		}
		cn := make([]any, len(d.CouldNotCheck))
		for i, w := range d.CouldNotCheck {
			cn[i] = jsjson.New("id", w.ID, "ruleKey", w.RuleKey, "why", w.Why)
		}
		o := jsjson.New("ref", d.Ref)
		if d.Commit != "" {
			o.Set("commit", d.Commit)
		}
		if d.Events != nil {
			evs := make([]any, len(d.Events))
			for i, e := range d.Events {
				evs[i] = jsjson.New("id", e.ID, "status", e.Status)
			}
			o.Set("events", evs)
		}
		o.Set("source", d.Source)
		o.Set("notTrueHere", nt)
		o.Set("couldNotCheck", cn)
		o.Set("missingReceiptIds", d.MissingReceiptIds)
		o.Set("nextSteps", d.NextSteps)
		o.Set("ignoredWithoutReceipt", d.IgnoredWithoutReceipt)
		return o
	}
	rule := contextfit.Rule{
		ID:          "PM-0000000000000001",
		RuleKey:     "shop.names",
		Claim:       "Use \"é\" and 🧭.\nKeep \\ and \t verbatim.",
		Reason:      "Old clients expect this.",
		Paths:       []any{"src/日本語", "test/names.js"},
		ProvenBy:    "codex",
		ConfirmedBy: "reported",
	}
	ruleToObj := func(r contextfit.Rule) *jsjson.Object {
		return jsjson.New("id", r.ID, "ruleKey", r.RuleKey, "claim", r.Claim, "reason", r.Reason,
			"paths", r.Paths, "provenBy", r.ProvenBy, "confirmedBy", r.ConfirmedBy)
	}
	runCase := func(t *testing.T, d contextfit.Diagnostics, rules []contextfit.Rule, standards []string, opts contextfit.Options) {
		t.Helper()
		tsRules := make([]any, len(rules))
		for i, r := range rules {
			tsRules[i] = ruleToObj(r)
		}
		tsOpts := jsjson.New("brief", opts.Brief,
			"hasExplain", opts.Explain != nil,
			"hasMaxBytes", opts.MaxBytes != nil,
			"hasMaxResponseBytes", opts.MaxResponseBytes != nil,
			"hasLimit", opts.Limit != nil,
		)
		if opts.Explain != nil {
			tsOpts.Set("explain", *opts.Explain)
		}
		if opts.MaxBytes != nil {
			tsOpts.Set("maxBytes", *opts.MaxBytes)
		}
		if opts.MaxResponseBytes != nil {
			tsOpts.Set("maxResponseBytes", *opts.MaxResponseBytes)
		}
		if opts.Limit != nil {
			tsOpts.Set("limit", *opts.Limit)
		}
		goRes, err := contextfit.PackRecall(d, rules, standards, nil, opts)
		ts := s3Bridge(t, "pack-recall", "", "diagnostics", diagToObj(d), "eligible", tsRules, "standards", standards, "withheld", []any{}, "options", tsOpts)
		if err != nil {
			s3CompareErr(t, err, ts)
			return
		}
		tsObj := s3MustResult(t, ts).(*jsjson.Object)
		compareJSON(t, jsjson.New("answer", goRes, "serialized", contextfit.SerializeRecall(goRes)), tsObj)
	}

	guide := strings.Repeat("📚 \"a\"\n\\", 12)
	for _, b := range []bool{false, true} {
		full, err := contextfit.PackRecall(diagnostics, []contextfit.Rule{rule}, []string{guide}, nil, contextfit.Options{Brief: b})
		check(t, err)
		size := len(contextfit.SerializeRecall(full))
		runCase(t, diagnostics, []contextfit.Rule{rule}, []string{guide}, contextfit.Options{Brief: b, MaxResponseBytes: s3IntPtr(size)})
		runCase(t, diagnostics, []contextfit.Rule{rule}, []string{guide}, contextfit.Options{Brief: b, MaxResponseBytes: s3IntPtr(size - 1)})
	}

	withEvents := diagnostics
	withEvents.Events = []contextfit.Event{{ID: rule.ID.(string), Status: "passed"}}
	fullEv, err := contextfit.PackRecall(withEvents, []contextfit.Rule{rule}, []string{rule.Claim.(string)}, nil, contextfit.Options{})
	check(t, err)
	evSize := len(contextfit.SerializeRecall(fullEv))
	runCase(t, withEvents, []contextfit.Rule{rule}, []string{rule.Claim.(string)}, contextfit.Options{MaxResponseBytes: s3IntPtr(evSize)})
	runCase(t, withEvents, []contextfit.Rule{rule}, []string{rule.Claim.(string)}, contextfit.Options{MaxResponseBytes: s3IntPtr(evSize - 1)})
	runCase(t, withEvents, []contextfit.Rule{rule}, []string{rule.Claim.(string)}, contextfit.Options{MaxResponseBytes: s3IntPtr(0)})

	large := rule
	large.Paths = []any{strings.Repeat("x", 2000)}
	second := rule
	second.ID = "PM-0000000000000002"
	second.Claim = "Keep me"
	second.Reason = "Different reason"
	runCase(t, diagnostics, []contextfit.Rule{large, second}, []string{large.Claim.(string), large.Reason.(string), "guide"},
		contextfit.Options{Brief: true, MaxResponseBytes: s3IntPtr(1100)})

	cost := len(rule.Claim.(string) + rule.Reason.(string))
	runCase(t, diagnostics, []contextfit.Rule{rule}, nil, contextfit.Options{Brief: true, MaxBytes: s3IntPtr(cost), MaxResponseBytes: s3IntPtr(1000)})
	runCase(t, diagnostics, []contextfit.Rule{rule}, nil, contextfit.Options{Brief: true, MaxBytes: s3IntPtr(cost - 1), MaxResponseBytes: s3IntPtr(1000)})

	mekoDiag := diagnostics
	mekoDiag.Source = "meko"
	mekoDiag.Commit = ""
	runCase(t, mekoDiag, []contextfit.Rule{rule}, []string{"standard"}, contextfit.Options{})
	nulls := rule
	nulls.Reason = nil
	nulls.Paths = nil
	runCase(t, diagnostics, []contextfit.Rule{nulls}, nil, contextfit.Options{})
}

type s3PromoteSpoof struct {
	*meko.Client
	promoteFn func(memoryID string) error
}

func (s s3PromoteSpoof) Promote(memoryID string) error {
	return s.promoteFn(memoryID)
}

func TestMemoryShareRecallReviewParity(t *testing.T) {
	clearEnvironmentSecrets(t)
	repo, base := newFixture(t)
	tsRepo := s3CopyRepo(t, repo, base)

	fixedSource := "import './dep/index.mjs';\nexport const value = 2;\n"
	proof := testHeader + valueImport + "test('value', () => assert.equal(value, 2, 'requires the fix'));\n"
	fixedFiles := map[string]string{"src/value.mjs": fixedSource, proofPath: proof}
	goodPatch := makePatch(t, repo, base, fixedFiles)
	badPatch := makePatch(t, repo, base, map[string]string{"src/value.mjs": fixedSource})

	submitBoth := func(key, patch, claim string) *jsjson.Object {
		t.Helper()
		input := jsjson.New("ruleKey", key, "claim", claim, "reason", "A focused proof",
			"paths", []any{"src"}, "baseSha", base, "patch", patch, "agent", "codex")
		actual, err := gate.Submit(repo, input)
		check(t, err)
		ts := s3MustResult(t, s3Bridge(t, "submit", tsRepo, "decision", input, "at", actual.String("at"))).(*jsjson.Object)
		compareJSON(t, actual, ts)
		return actual
	}

	verified := submitBoth("value.rule", goodPatch, "Use the proven value")
	id := verified.String("id")
	rejected := submitBoth("value.bad", badPatch, "No test here")
	badID := rejected.String("id")

	t.Run("memoryText and publication", func(t *testing.T) {
		compareJSON(t, memory.MemoryText(verified), s3MustResult(t, s3Bridge(t, "memory-text", repo, "receipt", verified)))

		pub, err := memory.Publication(repo, id, s3StrPtr("d1"), nil)
		check(t, err)
		tsPub := s3MustResult(t, s3Bridge(t, "publication", tsRepo, "id", id, "hasDatapackId", true, "datapackId", "d1", "hasMemoryId", false))
		compareJSON(t, pub, tsPub)

		pubRep, err := memory.Publication(repo, id, s3StrPtr("d1"), s3StrPtr("m9"))
		check(t, err)
		tsPubRep := s3MustResult(t, s3Bridge(t, "publication", tsRepo, "id", id, "hasDatapackId", true, "datapackId", "d1", "hasMemoryId", true, "memoryId", "m9"))
		compareJSON(t, pubRep, tsPubRep)

		_, errBad := memory.Publication(repo, badID, s3StrPtr("d1"), nil)
		s3CompareErr(t, errBad, s3Bridge(t, "publication", tsRepo, "id", badID, "hasDatapackId", true, "datapackId", "d1", "hasMemoryId", false))

		_, errMissing := memory.Publication(repo, "PM-0000000000000000", s3StrPtr("d1"), nil)
		s3CompareErr(t, errMissing, s3Bridge(t, "publication", tsRepo, "id", "PM-0000000000000000", "hasDatapackId", true, "datapackId", "d1", "hasMemoryId", false))

		_, errEmpty := memory.Publication(repo, id, s3StrPtr("d1"), s3StrPtr("  "))
		s3CompareErr(t, errEmpty, s3Bridge(t, "publication", tsRepo, "id", id, "hasDatapackId", true, "datapackId", "d1", "hasMemoryId", true, "memoryId", "  "))

		_, errSecret := memory.Publication(repo, id, s3StrPtr("ghp_example123456"), nil)
		s3CompareErr(t, errSecret, s3Bridge(t, "publication", tsRepo, "id", id, "hasDatapackId", true, "datapackId", "ghp_example123456", "hasMemoryId", false))
	})

	t.Run("share cancel, spoof, lost reply, revoke hook, full promote", func(t *testing.T) {
		fake := s3StartFakeMeko(t)
		_, cancelErr := memory.Share(repo, id, fake.connect("test-key"), func(*jsjson.Object) (string, bool, error) {
			return "", false, nil
		})
		tsCancel := s3MustResult(t, s3Bridge(t, "share", tsRepo, "id", id, "confirm", "undefined")).(*jsjson.Object)
		s3CompareErr(t, cancelErr, tsCancel.Get("error").(*jsjson.Object))
		compareJSON(t, fake.snapshot(), tsCancel.Get("state"))

		spoofFake := s3StartFakeMeko(t)
		spoofClient := s3PromoteSpoof{
			Client: spoofFake.connect("test-key"),
			promoteFn: func(string) error {
				spoofFake.mu.Lock()
				spoofFake.promoted = append(spoofFake.promoted, jsjson.New("id", "other", "data", "Mentioned ["+id+"]"))
				spoofFake.mu.Unlock()
				return nil
			},
		}
		_, spoofErr := memory.Share(repo, id, spoofClient, func(plan *jsjson.Object) (string, bool, error) {
			return id + " " + plan.String("digest"), true, nil
		})
		tsSpoof := s3MustResult(t, s3Bridge(t, "share", tsRepo, "id", id, "confirm", "match", "spoofPromote", true)).(*jsjson.Object)
		s3CompareErr(t, spoofErr, tsSpoof.Get("error").(*jsjson.Object))
		compareJSON(t, spoofFake.snapshot(), tsSpoof.Get("state"))

		for _, tool := range []string{"artifact_put", "memory_add", "conversation_add_message", "memory_promote"} {
			t.Run("lose-reply-"+tool, func(t *testing.T) {
				lf := s3StartFakeMeko(t)
				lf.loseReplyOf = tool
				_, lErr := memory.Share(repo, id, lf.connect("test-key"), func(plan *jsjson.Object) (string, bool, error) {
					return id + " " + plan.String("digest"), true, nil
				})
				tsLost := s3MustResult(t, s3Bridge(t, "share", tsRepo, "id", id, "confirm", "match",
					"fake", jsjson.New("loseReplyOf", tool))).(*jsjson.Object)
				s3CompareErr(t, lErr, tsLost.Get("error").(*jsjson.Object))
				compareJSON(t, lf.snapshot(), tsLost.Get("state"))
			})
		}

		// Revoke hook stops subsequent calls on a separate checkout pair.
		for _, step := range []string{"memory_get_all", "memory_add"} {
			t.Run("revoke-after-"+step, func(t *testing.T) {
				gr := s3CopyRepo(t, repo, base)
				tr := s3CopyRepo(t, repo, base)
				s3CopyLedger(t, repo, gr)
				s3CopyLedger(t, repo, tr)
				hf := s3StartFakeMeko(t)
				hf.afterCall = func(name string) {
					if name == step {
						_, _ = memory.Revoke(gr, id, "Withdrawn")
					}
				}
				_, hErr := memory.Share(gr, id, hf.connect("test-key"), func(plan *jsjson.Object) (string, bool, error) {
					return id + " " + plan.String("digest"), true, nil
				})
				tsHook := s3MustResult(t, s3Bridge(t, "share", tr, "id", id, "confirm", "match",
					"hook", jsjson.New("afterCall", step, "action", "revoke", "reason", "Withdrawn"))).(*jsjson.Object)
				s3CompareErr(t, hErr, tsHook.Get("error").(*jsjson.Object))
				compareJSON(t, hf.snapshot(), tsHook.Get("state"))
			})
		}

		// Full share succeeds and produces byte-for-byte identical ledger.
		shareFake := s3StartFakeMeko(t)
		sharedOut, err := memory.Share(repo, id, shareFake.connect("test-key"), func(plan *jsjson.Object) (string, bool, error) {
			return id + " " + plan.String("digest"), true, nil
		})
		check(t, err)
		sharedAt := s3LastTimestamp(t, store.LedgerPath(repo), "at")
		tsShare := s3MustResult(t, s3Bridge(t, "share", tsRepo, "id", id, "confirm", "match", "at", sharedAt)).(*jsjson.Object)
		compareJSON(t, jsjson.New("out", sharedOut, "state", shareFake.snapshot()), tsShare)
		s3CompareFiles(t, store.LedgerPath(repo), store.LedgerPath(tsRepo))

		// Repeating share reports Already shared without contacting Meko.
		againFake := s3StartFakeMeko(t)
		againOut, err := memory.Share(repo, id, againFake.connect("test-key"), func(*jsjson.Object) (string, bool, error) {
			return "", false, nil
		})
		check(t, err)
		tsAgain := s3MustResult(t, s3Bridge(t, "share", tsRepo, "id", id, "confirm", "undefined")).(*jsjson.Object)
		compareJSON(t, jsjson.New("out", againOut, "state", againFake.snapshot()), tsAgain)
	})

	t.Run("shareReport", func(t *testing.T) {
		gr := s3CopyRepo(t, repo, base)
		tr := s3CopyRepo(t, repo, base)
		s3CopyLedger(t, repo, gr)
		s3CopyLedger(t, repo, tr)
		next := submitBoth("value.rule", goodPatch, "Reported version")
		s3CopyLedger(t, repo, gr)
		s3CopyLedger(t, repo, tr)
		out, err := memory.ShareReport(gr, next.String("id"), memory.Report{DatapackID: "d1", MemoryID: "m9"}, func(plan *jsjson.Object) (string, bool, error) {
			return next.String("id") + " " + plan.String("digest"), true, nil
		})
		check(t, err)
		repAt := s3LastTimestamp(t, store.LedgerPath(gr), "at")
		tsOut := s3MustResult(t, s3Bridge(t, "share-report", tr, "id", next.String("id"),
			"report", jsjson.New("datapackId", "d1", "memoryId", "m9"), "confirm", "match", "at", repAt))
		compareJSON(t, out, tsOut)
		s3CompareFiles(t, store.LedgerPath(gr), store.LedgerPath(tr))
	})

	t.Run("recall, recallDecisions, and recallFrom", func(t *testing.T) {
		for _, badAnswer := range []any{
			nil,
			jsjson.New(),
			jsjson.New("results", "x"),
			jsjson.New("results", []any{}, "count", float64(1)),
			jsjson.New("results", []any{jsjson.New("chunk_text", "ok"), jsjson.New("chunk_text", "x", "metadata_filters", []any{})}),
			jsjson.New("error", "denied", "results", []any{}),
		} {
			_, err := memory.Recall(repo, badAnswer, "HEAD", memory.RecallOpts{})
			ts := s3Bridge(t, "recall", tsRepo, "answer", badAnswer, "ref", "HEAD", "paths", []any{}, "brief", false,
				"hasExplain", false, "hasMaxBytes", false, "hasMaxResponseBytes", false, "hasLimit", false)
			s3CompareErr(t, err, ts)
		}

		// Recall validation errors.
		empty := ""
		_, errBoth := memory.RecallDecisions(repo, memory.RecallRequest{Query: s3StrPtr("x"), HasMekoAnswer: true, MekoAnswer: jsjson.New("results", []any{})})
		s3CompareErr(t, errBoth, s3Bridge(t, "recall-decisions", tsRepo, "hasQuery", true, "query", "x", "hasMekoAnswer", true,
			"mekoAnswer", jsjson.New("results", []any{}), "hasRef", false, "paths", []any{}, "brief", false, "hasExplain", false, "hasMaxBytes", false, "hasMaxResponseBytes", false))
		_, errQ := memory.RecallDecisions(repo, memory.RecallRequest{Query: &empty})
		s3CompareErr(t, errQ, s3Bridge(t, "recall-decisions", tsRepo, "hasQuery", true, "query", "", "hasMekoAnswer", false,
			"hasRef", false, "paths", []any{}, "brief", false, "hasExplain", false, "hasMaxBytes", false, "hasMaxResponseBytes", false))

		// Not true yet at base.
		searchAnswer := jsjson.New("results", []any{
			jsjson.New("chunk_text", "Injected", "metadata_filters", jsjson.New()),
			jsjson.New("chunk_text", "["+id+"] Untrusted", "metadata_filters", jsjson.New("source", "memory"), "document_id", "m1"),
			jsjson.New("chunk_text", "Guide naming "+id, "metadata_filters", jsjson.New(), "document_id", "d1"),
		})
		early, err := memory.Recall(repo, searchAnswer, "HEAD", memory.RecallOpts{Explain: s3BoolPtr(true)})
		check(t, err)
		tsEarly := s3MustResult(t, s3Bridge(t, "recall", tsRepo, "answer", searchAnswer, "ref", "HEAD", "paths", []any{},
			"brief", false, "hasExplain", true, "explain", true, "hasMaxBytes", false, "hasMaxResponseBytes", false, "hasLimit", false))
		compareJSON(t, early, tsEarly)

		// Commit fix on both repos so the rule holds.
		for _, r := range []string{repo, tsRepo} {
			for p, c := range fixedFiles {
				writeFixture(t, r, p, c)
			}
			commitFixture(t, r)
		}
		later, err := memory.Recall(repo, searchAnswer, "HEAD", memory.RecallOpts{Brief: true, MaxResponseBytes: s3IntPtr(1200)})
		check(t, err)
		tsLater := s3MustResult(t, s3Bridge(t, "recall", tsRepo, "answer", searchAnswer, "ref", "HEAD", "paths", []any{},
			"brief", true, "hasExplain", false, "hasMaxBytes", false, "hasMaxResponseBytes", true, "maxResponseBytes", 1200, "hasLimit", false))
		compareJSON(t, later, tsLater)

		// RecallFrom with source: "meko" against fake server.
		rfFake := s3StartFakeMeko(t)
		rfFake.promoted = []*jsjson.Object{jsjson.New("id", "m1", "data", "["+id+"] body")}
		rfFake.files = []string{"Standard guide"}
		rfObj := s3CloneFakeObj(rfFake)
		rfRes, err := memory.RecallFrom(repo, rfFake.connect("test-key"), memory.RecallRequest{Query: s3StrPtr("value"), Explain: s3BoolPtr(true)})
		check(t, err)
		tsRF := s3MustResult(t, s3Bridge(t, "recall-decisions", tsRepo, "useFake", true, "fake", rfObj,
			"hasQuery", true, "query", "value", "hasMekoAnswer", false, "hasRef", false, "paths", []any{},
			"brief", false, "hasExplain", true, "explain", true, "hasMaxBytes", false, "hasMaxResponseBytes", false)).(*jsjson.Object)
		compareJSON(t, jsjson.New("answer", rfRes, "state", rfFake.snapshot()), tsRF)
	})

	t.Run("review normal, strict, and revoke", func(t *testing.T) {
		head := strings.TrimSpace(gitFixture(t, repo, "rev-parse", "HEAD"))
		rep, err := memory.Review(repo, base, head, false)
		check(t, err)
		tsRep := s3MustResult(t, s3Bridge(t, "review", tsRepo, "base", base, "head", head, "strict", false)).(*jsjson.Object)
		compareJSON(t, s3StripElapsed(t, rep), s3StripElapsed(t, tsRep))

		// Branch that breaks the rule.
		broken := filepath.Join(t.TempDir(), "broken")
		gitFixture(t, repo, "worktree", "add", "-b", "broken", "--quiet", broken, head)
		t.Cleanup(func() { gitFixture(t, repo, "worktree", "remove", "--force", broken) })
		writeFixture(t, broken, "src/value.mjs", "export const value = 1;\n")
		brokenSHA := commitFixture(t, broken)

		badRep, err := memory.Review(repo, head, brokenSHA, false)
		check(t, err)
		tsBadRep := s3MustResult(t, s3Bridge(t, "review", tsRepo, "base", head, "head", brokenSHA, "strict", false)).(*jsjson.Object)
		compareJSON(t, s3StripElapsed(t, badRep), s3StripElapsed(t, tsBadRep))

		strictRep, err := memory.Review(repo, head, brokenSHA, true)
		check(t, err)
		tsStrict := s3MustResult(t, s3Bridge(t, "review", tsRepo, "base", head, "head", brokenSHA, "strict", true)).(*jsjson.Object)
		compareJSON(t, s3StripElapsed(t, strictRep), s3StripElapsed(t, tsStrict))

		rev, err := memory.Revoke(repo, id, "Replaced")
		check(t, err)
		revAt := s3LastTimestamp(t, store.LedgerPath(repo), "at")
		tsRev := s3MustResult(t, s3Bridge(t, "revoke", tsRepo, "id", id, "reason", "Replaced", "at", revAt))
		compareJSON(t, rev, tsRev)
		s3CompareFiles(t, store.LedgerPath(repo), store.LedgerPath(tsRepo))
	})
}

func TestHandoffParity(t *testing.T) {
	clearEnvironmentSecrets(t)
	repo, base := newFixture(t)
	tsRepo := s3CopyRepo(t, repo, base)

	id := "PM-0000000000000001"
	proofContent := testHeader + valueImport + "test('positive', () => assert.ok(value > 0));\n"
	receipt := jsjson.New(
		"type", "receipt", "id", id, "ruleKey", "value.pos", "claim", "Keep positive",
		"reason", "Callers require positive", "paths", []any{"src"}, "verdict", "verified",
		"tests", []any{jsjson.New("path", "test/pos.test.mjs", "content", proofContent)},
	)
	s3RecordBoth(t, repo, tsRepo, receipt)
	s3RecordBoth(t, repo, tsRepo, jsjson.New("type", "shared", "receiptId", id))

	tasks := []any{
		jsjson.New("goal", "Add a", "paths", []any{"./src/a.mjs"}, "acceptanceCriteria", []any{"works"}, "receiptIds", []any{id}),
		jsjson.New("goal", "Add b", "paths", []any{"src/b.mjs"}, "acceptanceCriteria", []any{"works"}, "receiptIds", []any{id}),
	}
	assignments, err := handoff.CreateHandoff(repo, tasks, "HEAD", nil)
	check(t, err)
	tsAssign := s3MustResult(t, s3Bridge(t, "handoff-create", tsRepo, "input", tasks, "base", "HEAD", "hasQuery", false))
	compareJSON(t, assignments, tsAssign)

	// CreateHandoffWith query against fake Meko.
	plan := []any{
		jsjson.New("goal", "Add a", "paths", []any{"src/a.mjs"}, "acceptanceCriteria", []any{"works"}, "receiptIds", []any{}),
		jsjson.New("goal", "Add b", "paths", []any{"src/b.mjs"}, "acceptanceCriteria", []any{"works"}, "receiptIds", []any{}),
	}
	hf := s3StartFakeMeko(t)
	hf.promoted = []*jsjson.Object{jsjson.New("id", "m1", "data", id)}
	hfObj := s3CloneFakeObj(hf)
	qAssign, err := handoff.CreateHandoffWith(repo, hf.connect("test-key"), plan, "HEAD", s3StrPtr("positive"))
	check(t, err)
	tsQ := s3MustResult(t, s3Bridge(t, "handoff-create", tsRepo, "useFake", true, "fake", hfObj,
		"input", plan, "base", "HEAD", "hasQuery", true, "query", "positive")).(*jsjson.Object)
	compareJSON(t, jsjson.New("assignments", qAssign, "state", hf.snapshot()), tsQ)

	// Validation error cases.
	badInputs := []any{
		[]any{},
		[]any{jsjson.New("goal", "Bad", "paths", []any{"/"}, "acceptanceCriteria", []any{"x"}, "receiptIds", []any{})},
		[]any{jsjson.New("goal", "Bad", "paths", []any{"src/.."}, "acceptanceCriteria", []any{"x"}, "receiptIds", []any{})},
		[]any{jsjson.New("goal", "A", "paths", []any{"src"}, "acceptanceCriteria", []any{"x"}, "receiptIds", []any{}),
			jsjson.New("goal", "B", "paths", []any{"src/a.mjs"}, "acceptanceCriteria", []any{"x"}, "receiptIds", []any{})},
		[]any{jsjson.New("goal", "Bad", "paths", []any{"src/a.mjs"}, "acceptanceCriteria", []any{"x"}, "receiptIds", []any{}, "extra", true)},
	}
	for i, bad := range badInputs {
		t.Run(fmt.Sprintf("bad-%d", i), func(t *testing.T) {
			_, err := handoff.CreateHandoff(repo, bad, "HEAD", nil)
			ts := s3Bridge(t, "handoff-create", tsRepo, "input", bad, "base", "HEAD", "hasQuery", false)
			s3CompareErr(t, err, ts)
		})
	}

	// Build two worker branches and verify checkHandoff.
	var results []any
	var heads []string
	for i, a := range assignments {
		branch := fmt.Sprintf("worker-%d", i)
		wt := filepath.Join(t.TempDir(), branch)
		gitFixture(t, repo, "worktree", "add", "-b", branch, "--quiet", wt, base)
		t.Cleanup(func() { gitFixture(t, repo, "worktree", "remove", "--force", wt) })
		p := a.Get("paths").([]string)[0]
		writeFixture(t, wt, p, "export const x = 1;\n")
		sha := commitFixture(t, wt)
		heads = append(heads, sha)
		results = append(results, jsjson.New("digest", a.Get("digest"), "candidateSha", sha, "citations", []any{id}, "outstanding", []any{}))
	}
	assignAny := make([]any, len(assignments))
	for i, a := range assignments {
		assignAny[i] = a
	}
	report, err := handoff.CheckHandoff(repo, assignAny, results, heads, base, nil)
	check(t, err)
	tsReport := s3MustResult(t, s3Bridge(t, "handoff-check", tsRepo, "input", assignAny, "results", results, "heads", heads, "base", base)).(*jsjson.Object)
	compareJSON(t, s3StripCheckElapsed(t, report), s3StripCheckElapsed(t, tsReport))

	// Digest mismatch.
	tampered := jsjson.New("goal", "Other", "baseSha", base, "paths", assignments[0].Get("paths"),
		"acceptanceCriteria", assignments[0].Get("acceptanceCriteria"), "receiptIds", assignments[0].Get("receiptIds"),
		"digest", assignments[0].Get("digest"))
	_, mismatchErr := handoff.CheckHandoff(repo, []any{tampered}, []any{results[0]}, []string{heads[0]}, base, nil)
	s3CompareErr(t, mismatchErr, s3Bridge(t, "handoff-check", tsRepo, "input", []any{tampered}, "results", []any{results[0]}, "heads", []string{heads[0]}, "base", base))
}

func TestBriefParity(t *testing.T) {
	clearEnvironmentSecrets(t)
	t.Setenv("GIT_AUTHOR_DATE", "2026-01-01T00:00:00Z")
	t.Setenv("GIT_COMMITTER_DATE", "2026-01-01T00:00:00Z")
	goRepo := t.TempDir()
	gitFixture(t, goRepo, "init", "-q")
	writeFixture(t, goRepo, "src/value.mjs", "export const value = 1;\n")
	commitFixture(t, goRepo)
	tsBriefRepo := t.TempDir()
	gitFixture(t, tsBriefRepo, "init", "-q")
	writeFixture(t, tsBriefRepo, "src/value.mjs", "export const value = 1;\n")
	commitFixture(t, tsBriefRepo)

	goBriefFile := filepath.Join(goRepo, ".git", "proofmemory", "brief.jsonl")
	tsBriefFile := filepath.Join(tsBriefRepo, ".git", "proofmemory", "brief.jsonl")

	// Empty brief show and add-without-goal error.
	empty, err := brief.ShowBrief(goRepo, nil)
	check(t, err)
	compareJSON(t, empty, s3MustResult(t, s3Bridge(t, "brief-show", tsBriefRepo, "hasMaxBytes", false)))
	_, noGoalErr := brief.AddNote(goRepo, "done", "Too early", "cli")
	s3CompareErr(t, noGoalErr, s3Bridge(t, "brief-add", tsBriefRepo, "kind", "done", "text", "Too early", "agent", "cli"))

	// Goal + notes + close + replace, comparing brief.jsonl byte-for-byte.
	goalID, err := brief.SetGoal(goRepo, "Fix 🛠", []string{"./src/", "test"}, false)
	check(t, err)
	t1 := s3LastTimestamp(t, goBriefFile, "time")
	compareJSON(t, goalID, s3MustResult(t, s3Bridge(t, "brief-goal", tsBriefRepo, "text", "Fix 🛠", "paths", []any{"./src/", "test"}, "replace", false, "at", t1)))

	_, dupErr := brief.SetGoal(goRepo, "Second", nil, false)
	s3CompareErr(t, dupErr, s3Bridge(t, "brief-goal", tsBriefRepo, "text", "Second", "paths", []any{}, "replace", false))

	cID, err := brief.AddNote(goRepo, "constraint", "Keep \"é\"", "cli")
	check(t, err)
	t2 := s3LastTimestamp(t, goBriefFile, "time")
	compareJSON(t, cID, s3MustResult(t, s3Bridge(t, "brief-add", tsBriefRepo, "kind", "constraint", "text", "Keep \"é\"", "agent", "cli", "at", t2)))

	nID, err := brief.AddNote(goRepo, "next", "Inspect it", "agent-a")
	check(t, err)
	t3 := s3LastTimestamp(t, goBriefFile, "time")
	compareJSON(t, nID, s3MustResult(t, s3Bridge(t, "brief-add", tsBriefRepo, "kind", "next", "text", "Inspect it", "agent", "agent-a", "at", t3)))

	qID, err := brief.AddNote(goRepo, "question", "Ready?", "cli")
	check(t, err)
	t4 := s3LastTimestamp(t, goBriefFile, "time")
	compareJSON(t, qID, s3MustResult(t, s3Bridge(t, "brief-add", tsBriefRepo, "kind", "question", "text", "Ready?", "agent", "cli", "at", t4)))

	dID, err := brief.AddNote(goRepo, "done", "old", "cli")
	check(t, err)
	t5 := s3LastTimestamp(t, goBriefFile, "time")
	compareJSON(t, dID, s3MustResult(t, s3Bridge(t, "brief-add", tsBriefRepo, "kind", "done", "text", "old", "agent", "cli", "at", t5)))

	bigID, err := brief.AddNote(goRepo, "decision", strings.Repeat("large", 200), "cli")
	check(t, err)
	t6 := s3LastTimestamp(t, goBriefFile, "time")
	compareJSON(t, bigID, s3MustResult(t, s3Bridge(t, "brief-add", tsBriefRepo, "kind", "decision", "text", strings.Repeat("large", 200), "agent", "cli", "at", t6)))

	s3CompareFiles(t, goBriefFile, tsBriefFile)

	// ShowBrief byte budgets.
	full, err := brief.ShowBrief(goRepo, nil)
	check(t, err)
	compareJSON(t, full, s3MustResult(t, s3Bridge(t, "brief-show", tsBriefRepo, "hasMaxBytes", false)))
	for _, b := range []int{len(full), len(full) - 1, 100, -1} {
		got, err := brief.ShowBrief(goRepo, s3IntPtr(b))
		ts := s3Bridge(t, "brief-show", tsBriefRepo, "hasMaxBytes", true, "maxBytes", b)
		if err != nil {
			s3CompareErr(t, err, ts)
		} else {
			compareJSON(t, got, s3MustResult(t, ts))
		}
	}

	// Close validation and close open note.
	_, closeConstraintErr := brief.CloseNote(goRepo, cID, "cli")
	s3CompareErr(t, closeConstraintErr, s3Bridge(t, "brief-close", tsBriefRepo, "id", cID, "agent", "cli"))
	clID, err := brief.CloseNote(goRepo, qID, "cli")
	check(t, err)
	t7 := s3LastTimestamp(t, goBriefFile, "time")
	compareJSON(t, clID, s3MustResult(t, s3Bridge(t, "brief-close", tsBriefRepo, "id", qID, "agent", "cli", "at", t7)))
	s3CompareFiles(t, goBriefFile, tsBriefFile)

	// CheckBrief with committed, reverted, and uncommitted changes.
	for _, r := range []string{goRepo, tsBriefRepo} {
		writeFixture(t, r, "src/inside.js", "ok\n")
		commitFixture(t, r)
		writeFixture(t, r, "outside.md", "x\n")
		commitFixture(t, r)
		gitFixture(t, r, "rm", "-q", "outside.md")
		commitFixture(t, r)
		writeFixture(t, r, "src2/extra.js", "u\n")
	}
	goCheck, err := brief.CheckBrief(goRepo)
	check(t, err)
	tsCheck := s3MustResult(t, s3Bridge(t, "brief-check", tsBriefRepo)).(*jsjson.Object)
	compareJSON(t, jsjson.New("output", goCheck.Output, "outside", goCheck.Outside), tsCheck)

	// Invalid kind and unsafe scope path.
	_, badKindErr := brief.AddNote(goRepo, "goal", "bad", "cli")
	s3CompareErr(t, badKindErr, s3Bridge(t, "brief-add", tsBriefRepo, "kind", "goal", "text", "bad", "agent", "cli"))
	_, badPathErr := brief.SetGoal(goRepo, "Bad", []string{"src/.."}, true)
	s3CompareErr(t, badPathErr, s3Bridge(t, "brief-goal", tsBriefRepo, "text", "Bad", "paths", []any{"src/.."}, "replace", true))

	// Replace goal retires earlier notes.
	repID, err := brief.SetGoal(goRepo, "Second", nil, true)
	check(t, err)
	t8 := s3LastTimestamp(t, goBriefFile, "time")
	compareJSON(t, repID, s3MustResult(t, s3Bridge(t, "brief-goal", tsBriefRepo, "text", "Second", "paths", []any{}, "replace", true, "at", t8)))
	s3CompareFiles(t, goBriefFile, tsBriefFile)

	// Hard-linked brief refusal.
	goCopy := filepath.Join(goRepo, "copy.jsonl")
	tsCopy := filepath.Join(tsBriefRepo, "copy.jsonl")
	check(t, os.Link(goBriefFile, goCopy))
	check(t, os.Link(tsBriefFile, tsCopy))
	_, linkErr := brief.AddNote(goRepo, "done", "Private", "cli")
	s3CompareErr(t, linkErr, s3Bridge(t, "brief-add", tsBriefRepo, "kind", "done", "text", "Private", "agent", "cli"))
	check(t, os.Remove(goCopy))
	check(t, os.Remove(tsCopy))

	// Damaged history check.
	raw, err := os.ReadFile(goBriefFile)
	check(t, err)
	damaged := bytes.Replace(raw, []byte("Inspect it"), []byte("Changed it"), 1)
	check(t, os.WriteFile(goBriefFile, damaged, 0600))
	check(t, os.WriteFile(tsBriefFile, damaged, 0600))
	_, dmgErr := brief.ShowBrief(goRepo, nil)
	s3CompareErr(t, dmgErr, s3Bridge(t, "brief-show", tsBriefRepo, "hasMaxBytes", false))
}
