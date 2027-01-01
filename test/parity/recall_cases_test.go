package parity

import (
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/loktrishal-05/proofmemory/internal/jsjson"
	"github.com/loktrishal-05/proofmemory/internal/memory"
	"github.com/loktrishal-05/proofmemory/internal/store"
)

func recordEvent(t *testing.T, repo string, fields ...any) {
	t.Helper()
	_, err := store.Record(repo, jsjson.New(fields...), nil)
	check(t, err)
}

func recordProof(t *testing.T, repo, id, key, claim, reason string, paths []any, content string) {
	t.Helper()
	recordEvent(t, repo, "type", "receipt", "id", id, "ruleKey", key, "verdict", "verified",
		"claim", claim, "reason", reason, "paths", paths, "tests",
		[]any{jsjson.New("path", proofPath, "content", content)})
}

func recallProof(t *testing.T, repo string, n int, key string, paths []any, body string) string {
	t.Helper()
	id := "PM-000000000000000" + strconv.Itoa(n)
	recordProof(t, repo, id, key, "é"+strconv.Itoa(n), "why"+strconv.Itoa(n), paths,
		testHeader+"test('proof', () => "+body+");\n")
	recordEvent(t, repo, "type", "shared", "receiptId", id, "memoryId", id)
	return id
}

func recallAnswer(text string, guides ...string) *jsjson.Object {
	results := []any{}
	if text != "" {
		results = append(results, jsjson.New("chunk_text", text, "metadata_filters", jsjson.New("source", "memory")))
	}
	for _, guide := range guides {
		results = append(results, jsjson.New("chunk_text", guide, "metadata_filters", jsjson.New(), "document_id", "d1"))
	}
	return jsjson.New("results", results)
}

func fieldValues(obj *jsjson.Object, list, field string) []any {
	var values []any
	items, _ := obj.Get(list).([]any)
	for _, item := range items {
		values = append(values, item.(*jsjson.Object).Get(field))
	}
	return values
}

func TestRecallLimitsAndSearchOrder(t *testing.T) {
	repo, base := newFixture(t)
	stale := recallProof(t, repo, 1, "stale", nil, "assert.fail('stale')")
	extra := recallProof(t, repo, 2, "extra", nil, "assert.ok(true)")
	first := recallProof(t, repo, 3, "first", nil, "assert.ok(true)")
	broken := recallProof(t, repo, 4, "broken", nil, "import('./missing.mjs')")
	late := recallProof(t, repo, 5, "late", nil, "assert.fail('also stale')")
	answer := recallAnswer(strings.Join([]string{stale, first, first, extra, broken, late}, " "), "First guide", "Second guide")
	opts := memory.RecallOpts{Limit: s3IntPtr(1)}
	got, err := memory.Recall(repo, answer, base, opts)
	check(t, err)
	compareJSON(t, fieldValues(got, "rules", "id"), []any{first})
	compareJSON(t, fieldValues(got, "notTrueHere", "id"), []any{stale, late})
	compareJSON(t, fieldValues(got, "notTrueHere", "why"), []any{"Assertion failed", "Assertion failed"})
	compareJSON(t, fieldValues(got, "couldNotCheck", "id"), []any{broken})
	compareJSON(t, fieldValues(got, "couldNotCheck", "why"), []any{"Proof test error"})
	compareJSON(t, got.Get("omitted"), []any{jsjson.New("id", extra, "why", "over the limit")})
	compareJSON(t, got.Get("unverifiedGuidance"), []any{"First guide"})
	compareJSON(t, got.Get("omittedStandards"), 1)
	brief, err := memory.Recall(repo, answer, "HEAD", memory.RecallOpts{
		Brief: true, Limit: s3IntPtr(1), MaxResponseBytes: s3IntPtr(1200),
	})
	check(t, err)
	compareJSON(t, brief.Get("commit"), base)
	compareJSON(t, brief.Get("notTrueHere"), got.Get("notTrueHere"))
	compareJSON(t, brief.Get("couldNotCheck"), got.Get("couldNotCheck"))
	compareJSON(t, brief.Get("omitted"), []any{
		jsjson.New("id", extra, "why", "over the limit"),
		jsjson.New("standard", 1, "why", "over the limit"),
	})
	if len(jsjson.Stringify(brief, 0)) > 1200 {
		t.Fatal("brief exceeds response budget")
	}
	search := &fixtureSearch{answer: answer}
	explained, err := memory.RecallFrom(repo, search, memory.RecallRequest{Query: s3StrPtr("proof"), Explain: s3BoolPtr(true)})
	check(t, err)
	if search.calls != 1 {
		t.Fatalf("search called %d times", search.calls)
	}
	compareJSON(t, fieldValues(explained, "events", "status"), []any{"failed", "passed", "passed", "unknown", "failed"})
}

type fixtureSearch struct {
	answer any
	calls  int
}

func (s *fixtureSearch) Search(string, int) (any, error) {
	s.calls++
	return s.answer, nil
}

func TestRecallRanksExactFolderAndRootBeforeUnrelatedPaths(t *testing.T) {
	repo, base := newFixture(t)
	var ids []any
	for i, paths := range [][]any{{"src/ap"}, {"other", "test/orders.test.js"}, {"docs"}, {"src/api"}, {"."}} {
		ids = append(ids, recallProof(t, repo, i+1, "rule-"+strconv.Itoa(i), paths, "assert.ok(true)"))
	}
	var hits []string
	for _, id := range ids {
		hits = append(hits, id.(string))
	}
	answer := recallAnswer(strings.Join(hits, " "))
	plain, err := memory.Recall(repo, answer, base, memory.RecallOpts{})
	check(t, err)
	compareJSON(t, fieldValues(plain, "rules", "id"), ids)
	if plain.Get("events") != jsjson.Undefined {
		t.Fatal("recall showed events without explain")
	}
	ranked, err := memory.Recall(repo, answer, base, memory.RecallOpts{
		Paths: []string{"src/api/new.js", "test/orders.test.js"}, Limit: s3IntPtr(4), Explain: s3BoolPtr(true),
	})
	check(t, err)
	compareJSON(t, fieldValues(ranked, "events", "id"), ids)
	compareJSON(t, fieldValues(ranked, "events", "status")[2], "omitted")
	compareJSON(t, fieldValues(ranked, "rules", "id"), []any{ids[1], ids[3], ids[4], ids[0]})
	compareJSON(t, ranked.Get("omitted"), []any{jsjson.New("id", ids[2], "why", "over the limit")})
}

func TestRecallContentBudgets(t *testing.T) {
	t.Run("unicode-fit", func(t *testing.T) {
		repo, base := newFixture(t)
		first := recallProof(t, repo, 1, "first", []any{"src"}, "assert.ok(true)")
		second := recallProof(t, repo, 2, "second", []any{"src"}, "assert.ok(true)")
		got, err := memory.Recall(repo, recallAnswer(first+second, "€", "ok"), base, memory.RecallOpts{MaxBytes: s3IntPtr(9)})
		check(t, err)
		compareJSON(t, fieldValues(got, "rules", "id"), []any{first})
		compareJSON(t, got.Get("unverifiedGuidance"), []any{"ok"})
		compareJSON(t, got.Get("omitted"), []any{
			jsjson.New("id", second, "why", "over the byte budget"),
			jsjson.New("standard", 0, "why", "over the byte budget"),
		})
		compareJSON(t, got.Get("omittedStandards"), 1)
		for _, text := range []string{"é2", "why2", "€"} {
			if strings.Contains(jsjson.Stringify(got, 0), text) {
				t.Errorf("omitted text returned: %q", text)
			}
		}
	})
	t.Run("zero-with-withheld-quote", func(t *testing.T) {
		repo, base := newFixture(t)
		stale := recallProof(t, repo, 1, "stale", []any{"src"}, "assert.fail()")
		valid := recallProof(t, repo, 2, "valid", []any{"src"}, "assert.ok(true)")
		answer := recallAnswer(stale+valid, "é1", "guide")
		opts := memory.RecallOpts{MaxBytes: s3IntPtr(0)}
		got, err := memory.Recall(repo, answer, base, opts)
		check(t, err)
		for _, list := range []string{"rules", "approvedStandards", "unverifiedGuidance"} {
			compareJSON(t, got.Get(list), []any{})
		}
		compareJSON(t, fieldValues(got, "notTrueHere", "id"), []any{stale})
		compareJSON(t, got.Get("omitted"), []any{
			jsjson.New("id", valid, "why", "over the byte budget"),
			jsjson.New("standard", 0, "why", "quotes a withheld rule"),
			jsjson.New("standard", 1, "why", "over the byte budget"),
		})
		for _, text := range []string{"é1", "é2", "guide"} {
			if strings.Contains(jsjson.Stringify(got, 0), text) {
				t.Errorf("withheld text returned: %q", text)
			}
		}
		opts.Brief = true
		opts.MaxResponseBytes = s3IntPtr(800)
		brief, err := memory.Recall(repo, answer, base, opts)
		check(t, err)
		got.Set("commit", base)
		compareJSON(t, brief, got)
	})
	t.Run("standard-count", func(t *testing.T) {
		repo, base := newFixture(t)
		got, err := memory.Recall(repo, recallAnswer("", "one", "two"), base,
			memory.RecallOpts{Limit: s3IntPtr(1), MaxBytes: s3IntPtr(6)})
		check(t, err)
		compareJSON(t, got.Get("unverifiedGuidance"), []any{"one"})
		compareJSON(t, got.Get("omitted"), []any{jsjson.New("standard", 1, "why", "over the limit")})
		compareJSON(t, got.Get("omittedStandards"), 1)
	})
}

func TestRecallDistinguishesMissingFromRejectedIDs(t *testing.T) {
	repo, base := newFixture(t)
	id := recallProof(t, repo, 1, "valid", []any{"src"}, "assert.ok(true)")
	const missing = "PM-aaaaaaaaaaaaaaaa"
	const rejected = "PM-bbbbbbbbbbbbbbbb"
	recordEvent(t, repo, "type", "receipt", "id", rejected, "verdict", "rejected")
	got, err := memory.Recall(repo, recallAnswer(missing+id+" "+missing+" "+rejected+" forged claim"), base, memory.RecallOpts{})
	check(t, err)
	compareJSON(t, got.Get("missingReceiptIds"), []any{missing})
	compareJSON(t, fieldValues(got, "rules", "id"), []any{id})
	if !strings.Contains(strings.ToLower(strings.Join(stringItems(got.Get("nextSteps")), " ")), "synchronise the trusted ledger") ||
		strings.Contains(jsjson.Stringify(got, 0), "forged claim") {
		t.Fatalf("unexpected recall: %s", jsjson.Stringify(got, 0))
	}
	answer := jsjson.New("results", []any{jsjson.New("chunk_text", missing+" "+rejected+" "+missing,
		"replacement", jsjson.New("claim", "forged claim"))})
	explained, err := memory.Recall(repo, answer, base, memory.RecallOpts{Explain: s3BoolPtr(true)})
	check(t, err)
	compareJSON(t, explained.Get("events"), []any{jsjson.New("id", missing, "status", "missing")})
	if slices.ContainsFunc([]string{"forged claim", rejected}, func(text string) bool {
		return strings.Contains(jsjson.Stringify(explained, 0), text)
	}) {
		t.Fatalf("untrusted text returned: %s", jsjson.Stringify(explained, 0))
	}
}

func stringItems(value any) []string {
	var values []string
	items, _ := value.([]any)
	for _, item := range items {
		values = append(values, item.(string))
	}
	return values
}
