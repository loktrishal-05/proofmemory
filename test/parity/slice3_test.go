package parity

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"

	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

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
		t.Fatalf("expected Go error matching recording %s", jsjson.Stringify(ts, 0))
	}
	if ts.Get("kind") == jsjson.Undefined {
		t.Fatalf("expected recorded error matching Go %s: %s, got %s", s3ErrorKind(goErr), goErr.Error(), jsjson.Stringify(ts, 0))
	}
	compareJSON(t, jsjson.New("kind", s3ErrorKind(goErr), "message", goErr.Error()), ts)
}

func s3MustResult(t *testing.T, ts *jsjson.Object) any {
	t.Helper()
	if ts.Get("kind") != jsjson.Undefined {
		t.Fatalf("unexpected error in recording: %s", jsjson.Stringify(ts, 0))
	}
	return ts.Get("result")
}

func verifyPublication(t *testing.T, publication, receipt *jsjson.Object) {
	t.Helper()
	canonicalReceipt := jsjson.CanonicalJSON(receipt)
	compareRecordedText(t, jsjson.CanonicalJSON(publication.Get("receipt")), canonicalReceipt)
	artifact := publication.Get("artifact").(*jsjson.Object)
	metadata := publication.Get("metadata").(*jsjson.Object)
	wantArtifactHash := ledger.SHA256(canonicalReceipt)
	if got := metadata.String("receiptHash"); got != receipt.String("hash") {
		t.Errorf("publication receiptHash = %q, want %q", got, receipt.String("hash"))
	}
	if got := metadata.String("artifactHash"); got != wantArtifactHash {
		t.Errorf("publication artifactHash = %q, want %q", got, wantArtifactHash)
	}
	if got := artifact.String("hash"); got != wantArtifactHash {
		t.Errorf("publication artifact.hash = %q, want %q", got, wantArtifactHash)
	}
	wantDigest := ledger.SHA256(jsjson.CanonicalJSON(publication.Without("digest")))
	if got := publication.String("digest"); got != wantDigest {
		t.Errorf("publication digest = %q, want %q", got, wantDigest)
	}
}

func s3CopyRepo(t *testing.T, src, base string) string {
	t.Helper()
	dst := filepath.Join(t.TempDir(), "isolated checkout")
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

func recordAndCompare(t *testing.T, repo string, entry *jsjson.Object) {
	t.Helper()
	got, err := store.Record(repo, entry, nil)
	check(t, err)
	verifyReceiptHash(t, "Go", got)
	compareJSON(t, got, nextRecordedObject(t, "gate-record").Get("result"))
	compareRecordedLines(t, store.LedgerPath(repo), "file-ledger.jsonl", false)
}

func assertCanonicalLedger(t *testing.T, repo string, records []any) {
	t.Helper()
	var want strings.Builder
	for _, entry := range records {
		want.WriteString(jsjson.CanonicalJSON(entry))
		want.WriteByte('\n')
	}
	got, err := os.ReadFile(store.LedgerPath(repo))
	check(t, err)
	compareRecordedText(t, string(got), want.String())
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
	url         string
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
	f.url = fixtureHTTP(t, "meko", http.HandlerFunc(f.handle))
	return f
}

func (f *s3FakeMeko) connect(key string) *meko.Client {
	return meko.New(key, "d1", f.url+"/mcp")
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
		row := jsjson.New("id", fmt.Sprintf("m%d", len(f.private)+len(f.promoted)+1), "data", args.Get("text"))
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
		return jsjson.New("url", f.url+"/upload", "fields", jsjson.New("policy", "p"), "key", "k1")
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
			w.(*fixtureResponse).dropped = true
			return
		}
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Mcp-Session-Id", "s1")
	payload := jsjson.Stringify(jsjson.New("jsonrpc", "2.0", "id", message.Get("id"), "result", result), 0)
	_, _ = fmt.Fprintf(w, "event: message\ndata: %s\n\n", payload)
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
				ts := nextRecordedObject(t, "slice-check-meko-error")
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
		ts := nextRecordedObject(t, "slice-meko-from-env")
		s3CompareErr(t, err, ts)
	})

	t.Run("checkTools and auth", func(t *testing.T) {
		fake := s3StartFakeMeko(t)
		problems, err := fake.connect("test-key").CheckTools()
		check(t, err)
		ts := s3MustResult(t, nextRecordedObject(t, "slice-meko-check-tools")).(*jsjson.Object)
		compareJSON(t, jsjson.New("problems", problems, "state", fake.snapshot()), ts)

		_, authErr := fake.connect("wrong").Search("q", 5)
		tsAuth := nextRecordedObject(t, "slice-meko-check-tools")
		// Wait: CheckTools fails at initialize with 401 too, compare directly.
		_, authErr2 := fake.connect("wrong").CheckTools()
		s3CompareErr(t, authErr2, tsAuth)
		if authErr == nil {
			t.Fatal("expected search auth failure")
		}

		fake2 := s3StartFakeMeko(t)
		for i := range fake2.schemas {
			if fake2.schemas[i].name == "memory_promote" {
				fake2.schemas[i].keys = []string{"conversation_id"}
			}
		}
		problems2, err := fake2.connect("test-key").CheckTools()
		check(t, err)
		ts2 := s3MustResult(t, nextRecordedObject(t, "slice-meko-check-tools")).(*jsjson.Object)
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
		found, err := fake.connect("test-key").FindMemory(text, id, hash, false, nil)
		check(t, err)
		var goFound any
		if found != nil {
			goFound = found
		}
		ts := s3MustResult(t, nextRecordedObject(t, "slice-meko-find-memory")).(*jsjson.Object)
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
		ts := s3MustResult(t, nextRecordedObject(t, "slice-meko-upload-and-search")).(*jsjson.Object)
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
				url := fixtureHTTP(t, "reply", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					w.Header().Set("Content-Type", tc.ctype)
					w.WriteHeader(tc.status)
					_, _ = w.Write([]byte(tc.body))
				}))
				_, err := meko.New("test-key", "d1", url).Search("q", 5)
				ts := nextRecordedObject(t, "slice-meko-url-search")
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
	rule := contextfit.Rule{
		ID:          "PM-0000000000000001",
		RuleKey:     "shop.names",
		Claim:       "Use \"é\" and 🧭.\nKeep \\ and \t verbatim.",
		Reason:      "Old clients expect this.",
		Paths:       []any{"src/日本語", "test/names.js"},
		ProvenBy:    "codex",
		ConfirmedBy: "reported",
	}
	runCase := func(t *testing.T, d contextfit.Diagnostics, rules []contextfit.Rule, standards []string, opts contextfit.Options) {
		t.Helper()
		goRes, err := contextfit.PackRecall(d, rules, standards, nil, opts)
		ts := nextRecordedObject(t, "slice-pack-recall")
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
	mekoDiag.Repo = t.TempDir()
	cliWriteFile(t, filepath.Join(mekoDiag.Repo, ".proofmemory", "standards", "style.md"), "standard")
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

	fixedSource := "import './dep/index.mjs';\nexport const value = 2;\n"
	proof := testHeader + valueImport + "test('value', () => assert.equal(value, 2, 'requires the fix'));\n"
	fixedFiles := map[string]string{"src/value.mjs": fixedSource, proofPath: proof}
	goodPatch := makePatch(t, repo, base, fixedFiles)
	badPatch := makePatch(t, repo, base, map[string]string{"src/value.mjs": fixedSource})

	submit := func(key, patch, claim string) *jsjson.Object {
		t.Helper()
		input := jsjson.New("ruleKey", key, "claim", claim, "reason", "A focused proof",
			"paths", []any{"src"}, "baseSha", base, "patch", patch, "agent", "codex")
		actual, err := gate.Submit(repo, input)
		check(t, err)
		ts := s3MustResult(t, nextRecordedObject(t, "slice-submit")).(*jsjson.Object)
		compareReceiptJSON(t, actual, ts)
		return actual
	}

	verified := submit("value.rule", goodPatch, "Use the proven value")
	id := verified.String("id")
	rejected := submit("value.bad", badPatch, "No test here")
	badID := rejected.String("id")

	t.Run("memoryText and publication", func(t *testing.T) {
		compareJSON(t, memory.MemoryText(verified), s3MustResult(t, nextRecordedObject(t, "slice-memory-text")))

		pub, err := memory.Publication(repo, id, s3StrPtr("d1"), nil)
		check(t, err)
		verifyPublication(t, pub, verified)
		tsPub := s3MustResult(t, nextRecordedObject(t, "slice-publication"))
		compareJSON(t, pub, tsPub)

		pubRep, err := memory.Publication(repo, id, s3StrPtr("d1"), s3StrPtr("m9"))
		check(t, err)
		verifyPublication(t, pubRep, verified)
		tsPubRep := s3MustResult(t, nextRecordedObject(t, "slice-publication"))
		compareJSON(t, pubRep, tsPubRep)

		_, errBad := memory.Publication(repo, badID, s3StrPtr("d1"), nil)
		s3CompareErr(t, errBad, nextRecordedObject(t, "slice-publication"))

		_, errMissing := memory.Publication(repo, "PM-0000000000000000", s3StrPtr("d1"), nil)
		s3CompareErr(t, errMissing, nextRecordedObject(t, "slice-publication"))

		_, errEmpty := memory.Publication(repo, id, s3StrPtr("d1"), s3StrPtr("  "))
		s3CompareErr(t, errEmpty, nextRecordedObject(t, "slice-publication"))

		_, errSecret := memory.Publication(repo, id, s3StrPtr("ghp_example123456"), nil)
		s3CompareErr(t, errSecret, nextRecordedObject(t, "slice-publication"))
	})

	t.Run("share cancel, spoof, lost reply, revoke hook, full promote", func(t *testing.T) {
		fake := s3StartFakeMeko(t)
		_, cancelErr := memory.Share(repo, id, fake.connect("test-key"), func(*jsjson.Object) (string, bool, error) {
			return "", false, nil
		})
		tsCancel := s3MustResult(t, nextRecordedObject(t, "slice-share")).(*jsjson.Object)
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
		tsSpoof := s3MustResult(t, nextRecordedObject(t, "slice-share")).(*jsjson.Object)
		s3CompareErr(t, spoofErr, tsSpoof.Get("error").(*jsjson.Object))
		compareJSON(t, spoofFake.snapshot(), tsSpoof.Get("state"))

		for _, tool := range []string{"artifact_put", "memory_add", "conversation_add_message", "memory_promote"} {
			t.Run("lose-reply-"+tool, func(t *testing.T) {
				lf := s3StartFakeMeko(t)
				lf.loseReplyOf = tool
				_, lErr := memory.Share(repo, id, lf.connect("test-key"), func(plan *jsjson.Object) (string, bool, error) {
					return id + " " + plan.String("digest"), true, nil
				})
				tsLost := s3MustResult(t, nextRecordedObject(t, "slice-share")).(*jsjson.Object)
				s3CompareErr(t, lErr, tsLost.Get("error").(*jsjson.Object))
				compareJSON(t, lf.snapshot(), tsLost.Get("state"))
			})
		}

		// Revoke hook stops subsequent calls on a separate checkout.
		for _, step := range []string{"memory_get_all", "memory_add"} {
			t.Run("revoke-after-"+step, func(t *testing.T) {
				gr := s3CopyRepo(t, repo, base)
				s3CopyLedger(t, repo, gr)
				hf := s3StartFakeMeko(t)
				hf.afterCall = func(name string) {
					if name == step {
						_, _ = memory.Revoke(gr, id, "Withdrawn")
					}
				}
				_, hErr := memory.Share(gr, id, hf.connect("test-key"), func(plan *jsjson.Object) (string, bool, error) {
					return id + " " + plan.String("digest"), true, nil
				})
				tsHook := s3MustResult(t, nextRecordedObject(t, "slice-share")).(*jsjson.Object)
				s3CompareErr(t, hErr, tsHook.Get("error").(*jsjson.Object))
				compareJSON(t, hf.snapshot(), tsHook.Get("state"))
			})
		}

		// Full share succeeds and appends the recorded ledger event.
		shareFake := s3StartFakeMeko(t)
		var artifactHash string
		sharedOut, err := memory.Share(repo, id, shareFake.connect("test-key"), func(plan *jsjson.Object) (string, bool, error) {
			verifyPublication(t, plan, verified)
			artifactHash = plan.Get("artifact").(*jsjson.Object).String("hash")
			return id + " " + plan.String("digest"), true, nil
		})
		check(t, err)
		state := shareFake.snapshot()
		var uploads int
		for _, call := range state.Get("requests").([]any) {
			tool := call.(*jsjson.Object)
			args := tool.Get("args").(*jsjson.Object)
			if tool.String("name") == "memory_add" {
				metadata := parse(t, args.String("metadata")).(*jsjson.Object)
				if metadata.String("artifactHash") != artifactHash || metadata.String("receiptHash") != verified.String("hash") {
					t.Error("memory_add metadata hashes do not match the publication")
				}
			}
			if tool.String("name") != "artifact_put" {
				continue
			}
			uploads++
			data, err := base64.StdEncoding.DecodeString(args.String("content_base64"))
			check(t, err)
			compareRecordedText(t, string(data), jsjson.CanonicalJSON(verified))
			if got := ledger.SHA256(string(data)); got != artifactHash {
				t.Errorf("uploaded artifact hash = %q, want %q", got, artifactHash)
			}
		}
		if uploads != 1 {
			t.Fatalf("got %d artifact uploads, want 1", uploads)
		}
		tsShare := s3MustResult(t, nextRecordedObject(t, "slice-share")).(*jsjson.Object)
		compareJSON(t, jsjson.New("out", sharedOut, "state", state), tsShare)
		compareRecordedLines(t, store.LedgerPath(repo), "file-ledger.jsonl", false)

		// Repeating share reports Already shared without contacting Meko.
		againFake := s3StartFakeMeko(t)
		againOut, err := memory.Share(repo, id, againFake.connect("test-key"), func(*jsjson.Object) (string, bool, error) {
			return "", false, nil
		})
		check(t, err)
		tsAgain := s3MustResult(t, nextRecordedObject(t, "slice-share")).(*jsjson.Object)
		compareJSON(t, jsjson.New("out", againOut, "state", againFake.snapshot()), tsAgain)
	})

	t.Run("shareReport", func(t *testing.T) {
		gr := s3CopyRepo(t, repo, base)
		s3CopyLedger(t, repo, gr)
		next := submit("value.rule", goodPatch, "Reported version")
		s3CopyLedger(t, repo, gr)
		out, err := memory.ShareReport(gr, next.String("id"), memory.Report{DatapackID: "d1", MemoryID: "m9"}, func(plan *jsjson.Object) (string, bool, error) {
			return next.String("id") + " " + plan.String("digest"), true, nil
		})
		check(t, err)
		tsOut := s3MustResult(t, nextRecordedObject(t, "slice-share-report"))
		compareJSON(t, out, tsOut)
		compareRecordedLines(t, store.LedgerPath(gr), "file-ledger.jsonl", false)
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
			ts := nextRecordedObject(t, "slice-recall")
			s3CompareErr(t, err, ts)
		}

		// Recall validation errors.
		empty := ""
		_, errBoth := memory.RecallDecisions(repo, memory.RecallRequest{Query: s3StrPtr("x"), HasMekoAnswer: true, MekoAnswer: jsjson.New("results", []any{})})
		s3CompareErr(t, errBoth, nextRecordedObject(t, "slice-recall-decisions"))
		_, errQ := memory.RecallDecisions(repo, memory.RecallRequest{Query: &empty})
		s3CompareErr(t, errQ, nextRecordedObject(t, "slice-recall-decisions"))

		// Not true yet at base.
		searchAnswer := jsjson.New("results", []any{
			jsjson.New("chunk_text", "Injected", "metadata_filters", jsjson.New()),
			jsjson.New("chunk_text", "["+id+"] Untrusted", "metadata_filters", jsjson.New("source", "memory"), "document_id", "m1"),
			jsjson.New("chunk_text", "Guide naming "+id, "metadata_filters", jsjson.New(), "document_id", "d1"),
		})
		early, err := memory.Recall(repo, searchAnswer, "HEAD", memory.RecallOpts{Explain: s3BoolPtr(true)})
		check(t, err)
		tsEarly := s3MustResult(t, nextRecordedObject(t, "slice-recall"))
		compareJSON(t, early, tsEarly)

		// Keep the timestamped ledger out of the fixture commit.
		for path, content := range fixedFiles {
			writeFixture(t, repo, path, content)
		}
		commitFixture(t, repo, "src/value.mjs", proofPath)
		later, err := memory.Recall(repo, searchAnswer, "HEAD", memory.RecallOpts{Brief: true, MaxResponseBytes: s3IntPtr(1200)})
		check(t, err)
		tsLater := s3MustResult(t, nextRecordedObject(t, "slice-recall"))
		compareJSON(t, later, tsLater)

		// RecallFrom with source: "meko" against fake server.
		rfFake := s3StartFakeMeko(t)
		rfFake.promoted = []*jsjson.Object{jsjson.New("id", "m1", "data", "["+id+"] body")}
		rfFake.files = []string{"Standard guide"}
		cliWriteFile(t, filepath.Join(repo, ".proofmemory", "standards", "style.md"), "Standard guide")
		rfRes, err := memory.RecallFrom(repo, rfFake.connect("test-key"), memory.RecallRequest{Query: s3StrPtr("value"), Explain: s3BoolPtr(true)})
		check(t, err)
		tsRF := s3MustResult(t, nextRecordedObject(t, "slice-recall-decisions")).(*jsjson.Object)
		compareJSON(t, jsjson.New("answer", rfRes, "state", rfFake.snapshot()), tsRF)
	})

	t.Run("review normal, strict, and revoke", func(t *testing.T) {
		head := strings.TrimSpace(gitFixture(t, repo, "rev-parse", "HEAD"))
		rep, err := memory.Review(repo, base, head, false)
		check(t, err)
		tsRep := s3MustResult(t, nextRecordedObject(t, "slice-review")).(*jsjson.Object)
		compareJSON(t, s3StripElapsed(t, rep), s3StripElapsed(t, tsRep))

		// Branch that breaks the rule.
		broken := filepath.Join(t.TempDir(), "broken")
		gitFixture(t, repo, "worktree", "add", "-b", "broken", "--quiet", broken, head)
		t.Cleanup(func() { gitFixture(t, repo, "worktree", "remove", "--force", broken) })
		writeFixture(t, broken, "src/value.mjs", "export const value = 1;\n")
		brokenSHA := commitFixture(t, broken, "src/value.mjs")

		badRep, err := memory.Review(repo, head, brokenSHA, false)
		check(t, err)
		tsBadRep := s3MustResult(t, nextRecordedObject(t, "slice-review")).(*jsjson.Object)
		compareJSON(t, s3StripElapsed(t, badRep), s3StripElapsed(t, tsBadRep))

		strictRep, err := memory.Review(repo, head, brokenSHA, true)
		check(t, err)
		tsStrict := s3MustResult(t, nextRecordedObject(t, "slice-review")).(*jsjson.Object)
		compareJSON(t, s3StripElapsed(t, strictRep), s3StripElapsed(t, tsStrict))

		rev, err := memory.Revoke(repo, id, "Replaced")
		check(t, err)
		tsRev := s3MustResult(t, nextRecordedObject(t, "slice-revoke"))
		compareJSON(t, rev, tsRev)
		compareRecordedLines(t, store.LedgerPath(repo), "file-ledger.jsonl", false)
	})
}

func TestHandoffParity(t *testing.T) {
	clearEnvironmentSecrets(t)
	repo, base := newFixture(t)

	id := "PM-0000000000000001"
	proofContent := testHeader + valueImport + "test('positive', () => assert.ok(value > 0));\n"
	receipt := jsjson.New(
		"type", "receipt", "id", id, "ruleKey", "value.pos", "claim", "Keep positive",
		"reason", "Callers require positive", "paths", []any{"src"}, "verdict", "verified",
		"tests", []any{jsjson.New("path", "test/pos.test.mjs", "content", proofContent)},
	)
	recordAndCompare(t, repo, receipt)
	recordAndCompare(t, repo, jsjson.New("type", "shared", "receiptId", id))

	tasks := []any{
		jsjson.New("goal", "Add a", "paths", []any{"./src/a.mjs"}, "acceptanceCriteria", []any{"works"}, "receiptIds", []any{id}),
		jsjson.New("goal", "Add b", "paths", []any{"src/b.mjs"}, "acceptanceCriteria", []any{"works"}, "receiptIds", []any{id}),
	}
	assignments, err := handoff.CreateHandoff(repo, tasks, "HEAD", nil)
	check(t, err)
	tsAssign := s3MustResult(t, nextRecordedObject(t, "slice-handoff-create"))
	compareJSON(t, assignments, tsAssign)

	// CreateHandoffWith query against fake Meko.
	plan := []any{
		jsjson.New("goal", "Add a", "paths", []any{"src/a.mjs"}, "acceptanceCriteria", []any{"works"}, "receiptIds", []any{}),
		jsjson.New("goal", "Add b", "paths", []any{"src/b.mjs"}, "acceptanceCriteria", []any{"works"}, "receiptIds", []any{}),
	}
	hf := s3StartFakeMeko(t)
	hf.promoted = []*jsjson.Object{jsjson.New("id", "m1", "data", id)}
	qAssign, err := handoff.CreateHandoffWith(repo, hf.connect("test-key"), plan, "HEAD", s3StrPtr("positive"))
	check(t, err)
	tsQ := s3MustResult(t, nextRecordedObject(t, "slice-handoff-create")).(*jsjson.Object)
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
			ts := nextRecordedObject(t, "slice-handoff-create")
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
	tsReport := s3MustResult(t, nextRecordedObject(t, "slice-handoff-check")).(*jsjson.Object)
	compareJSON(t, s3StripCheckElapsed(t, report), s3StripCheckElapsed(t, tsReport))

	// Digest mismatch.
	tampered := jsjson.New("goal", "Other", "baseSha", base, "paths", assignments[0].Get("paths"),
		"acceptanceCriteria", assignments[0].Get("acceptanceCriteria"), "receiptIds", assignments[0].Get("receiptIds"),
		"digest", assignments[0].Get("digest"))
	_, mismatchErr := handoff.CheckHandoff(repo, []any{tampered}, []any{results[0]}, []string{heads[0]}, base, nil)
	s3CompareErr(t, mismatchErr, nextRecordedObject(t, "slice-handoff-check"))
}

func TestBriefParity(t *testing.T) {
	clearEnvironmentSecrets(t)
	t.Setenv("GIT_AUTHOR_DATE", "2026-01-01T00:00:00Z")
	t.Setenv("GIT_COMMITTER_DATE", "2026-01-01T00:00:00Z")
	goRepo := t.TempDir()
	gitFixture(t, goRepo, "init", "-q")
	writeFixture(t, goRepo, "src/value.mjs", "export const value = 1;\n")
	commitFixture(t, goRepo)

	goBriefFile := filepath.Join(goRepo, ".git", "proofmemory", "brief.jsonl")

	// Empty brief show and add-without-goal error.
	empty, err := brief.ShowBrief(goRepo, nil)
	check(t, err)
	compareJSON(t, empty, s3MustResult(t, nextRecordedObject(t, "slice-brief-show")))
	_, noGoalErr := brief.AddNote(goRepo, "done", "Too early", "cli")
	s3CompareErr(t, noGoalErr, nextRecordedObject(t, "slice-brief-add"))

	// Goal + notes + close + replace, checking each saved record and its chain.
	goalID, err := brief.SetGoal(goRepo, "Fix 🛠", []string{"./src/", "test"}, false)
	check(t, err)
	compareBriefReply(t, goBriefFile, goalID, s3MustResult(t, nextRecordedObject(t, "slice-brief-goal")))

	_, dupErr := brief.SetGoal(goRepo, "Second", nil, false)
	s3CompareErr(t, dupErr, nextRecordedObject(t, "slice-brief-goal"))

	cID, err := brief.AddNote(goRepo, "constraint", "Keep \"é\"", "cli")
	check(t, err)
	compareBriefReply(t, goBriefFile, cID, s3MustResult(t, nextRecordedObject(t, "slice-brief-add")))

	nID, err := brief.AddNote(goRepo, "next", "Inspect it", "agent-a")
	check(t, err)
	compareBriefReply(t, goBriefFile, nID, s3MustResult(t, nextRecordedObject(t, "slice-brief-add")))

	qID, err := brief.AddNote(goRepo, "question", "Ready?", "cli")
	check(t, err)
	compareBriefReply(t, goBriefFile, qID, s3MustResult(t, nextRecordedObject(t, "slice-brief-add")))

	dID, err := brief.AddNote(goRepo, "done", "old", "cli")
	check(t, err)
	compareBriefReply(t, goBriefFile, dID, s3MustResult(t, nextRecordedObject(t, "slice-brief-add")))

	bigID, err := brief.AddNote(goRepo, "decision", strings.Repeat("large", 200), "cli")
	check(t, err)
	compareBriefReply(t, goBriefFile, bigID, s3MustResult(t, nextRecordedObject(t, "slice-brief-add")))

	compareRecordedLines(t, goBriefFile, "file-brief.jsonl", true)

	// ShowBrief byte budgets.
	full, err := brief.ShowBrief(goRepo, nil)
	check(t, err)
	compareBriefReply(t, goBriefFile, full, s3MustResult(t, nextRecordedObject(t, "slice-brief-show")))
	for _, b := range []int{len(full), len(full) - 1, 100, -1} {
		got, err := brief.ShowBrief(goRepo, s3IntPtr(b))
		ts := nextRecordedObject(t, "slice-brief-show")
		if err != nil {
			s3CompareErr(t, err, ts)
		} else {
			compareBriefReply(t, goBriefFile, got, s3MustResult(t, ts))
		}
	}

	// Close validation and close open note.
	_, closeConstraintErr := brief.CloseNote(goRepo, cID, "cli")
	s3CompareErr(t, closeConstraintErr, nextRecordedObject(t, "slice-brief-close"))
	clID, err := brief.CloseNote(goRepo, qID, "cli")
	check(t, err)
	compareBriefReply(t, goBriefFile, clID, s3MustResult(t, nextRecordedObject(t, "slice-brief-close")))
	compareRecordedLines(t, goBriefFile, "file-brief.jsonl", true)

	// CheckBrief with committed, reverted, and uncommitted changes.
	{
		r := goRepo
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
	tsCheck := s3MustResult(t, nextRecordedObject(t, "slice-brief-check")).(*jsjson.Object)
	compareBriefReply(t, goBriefFile, jsjson.New("output", goCheck.Output, "outside", goCheck.Outside), tsCheck)

	// Invalid kind and unsafe scope path.
	_, badKindErr := brief.AddNote(goRepo, "goal", "bad", "cli")
	s3CompareErr(t, badKindErr, nextRecordedObject(t, "slice-brief-add"))
	_, badPathErr := brief.SetGoal(goRepo, "Bad", []string{"src/.."}, true)
	s3CompareErr(t, badPathErr, nextRecordedObject(t, "slice-brief-goal"))

	// Replace goal retires earlier notes.
	repID, err := brief.SetGoal(goRepo, "Second", nil, true)
	check(t, err)
	compareBriefReply(t, goBriefFile, repID, s3MustResult(t, nextRecordedObject(t, "slice-brief-goal")))
	compareRecordedLines(t, goBriefFile, "file-brief.jsonl", true)

	// Hard-linked brief refusal.
	goCopy := filepath.Join(goRepo, "copy.jsonl")
	check(t, os.Link(goBriefFile, goCopy))
	beforeLinkWrite := cliReadFile(t, goCopy)
	_, linkErr := brief.AddNote(goRepo, "done", "Private", "cli")
	s3CompareErr(t, linkErr, nextRecordedObject(t, "slice-brief-add"))
	if got := cliReadFile(t, goCopy); got != beforeLinkWrite {
		t.Fatal("brief write changed the hard-linked file")
	}
	check(t, os.Remove(goCopy))

	// Damaged history check.
	raw, err := os.ReadFile(goBriefFile)
	check(t, err)
	damaged := bytes.Replace(raw, []byte("Inspect it"), []byte("Changed it"), 1)
	check(t, os.WriteFile(goBriefFile, damaged, 0600))
	_, dmgErr := brief.ShowBrief(goRepo, nil)
	s3CompareErr(t, dmgErr, nextRecordedObject(t, "slice-brief-show"))
}
