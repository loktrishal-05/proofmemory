package parity

import (
	"fmt"
	"strings"
	"testing"

	"github.com/loktrishal-05/proofmemory/internal/handoff"
	"github.com/loktrishal-05/proofmemory/internal/jsjson"
	"github.com/loktrishal-05/proofmemory/internal/memory"
	"github.com/loktrishal-05/proofmemory/internal/store"
)

type discoverySearch struct{ answer *jsjson.Object }

func (s discoverySearch) Search(string, int) (any, error) {
	return s.answer, nil
}

func TestLocalDiscoveryAndHandoffParity(t *testing.T) {
	clearEnvironmentSecrets(t)
	repo, base := newFixture(t)
	tsRepo := s3CopyRepo(t, repo, base)
	id := func(n int) string { return fmt.Sprintf("PM-%016x", n) }
	add := func(receiptID, key, claim string, paths any, passes bool) {
		t.Helper()
		content := fmt.Sprintf("%stest('proof', () => assert.ok(%t));\n", testHeader, passes)
		_, err := store.Record(repo, jsjson.New(
			"type", "receipt", "id", receiptID, "ruleKey", key, "claim", claim,
			"reason", "Fixture proof", "paths", paths, "verdict", "verified",
			"tests", []any{jsjson.New("path", "test/proof.test.mjs", "content", content)},
		), nil)
		check(t, err)
		_, err = store.Record(repo, jsjson.New("type", "shared", "receiptId", receiptID), nil)
		check(t, err)
	}
	paths := []string{"src/value.mjs", "features"}
	add(id(0), "root", "Root scope", []string{"."}, true)
	add(id(1), "remote", "Remote match", []string{"ops/remote.mjs"}, true)
	add(id(2), "known", "Known match", []string{"src/value.mjs"}, true)
	add(id(3), "local.pass", "Use LocalEnvelope", []string{"./src/"}, true)
	add(id(4), "local.fail", "Broken rule", []string{"features/validation.ts"}, false)
	add(id(5), "local.revoked", "Use WithdrawnToken", []string{"src"}, true)
	_, err := store.Record(repo, jsjson.New("type", "revoked", "receiptId", id(5), "note", "Withdrawn"), nil)
	check(t, err)
	add(id(6), "claim", "Use QueueEnvelope", []string{"ops/queue.mjs"}, true)
	add(id(7), "quorumFence", "Use the guard", []string{"ops/lock.mjs"}, true)
	add(id(8), "nearby", "Conventional rule", []string{"src/value.mjs.bak"}, true)
	add(id(9), "common", "Conventional guard", []string{"ops/other.mjs"}, true)
	add(id(10), "docs", "Docs rule", []any{123, "./docs/"}, true)
	add(id(11), "global", "Global rule", []string{}, true)
	add(id(12), "malformed", "Legacy paths", "src", true)
	add("\U0001f60a", "batchWindow", "Batch rule", []string{"ops/batches.mjs"}, true)
	add("\ue000", "entryCursor", "Cursor rule", []string{"ops/cursor.mjs"}, true)
	s3CopyLedger(t, repo, tsRepo)

	searchAnswer := func(ids ...string) *jsjson.Object {
		return jsjson.New("results", []any{jsjson.New("chunk_text", strings.Join(ids, " "))})
	}

	objectIDs := func(raw any) []string {
		var ids []string
		items, _ := raw.([]any)
		for _, item := range items {
			ids = append(ids, item.(*jsjson.Object).String("id"))
		}
		return ids
	}

	t.Run("direct discovery and caller isolation", func(t *testing.T) {
		search := searchAnswer(id(1), id(2), id(2))
		query := "queueenvelope quorumFence Conventional batchWindow entryCursor LocalEnvelope WithdrawnToken"
		answer, err := memory.RecallFrom(repo, discoverySearch{search}, memory.RecallRequest{
			Query: &query, Paths: paths, Explain: s3BoolPtr(true), MaxResponseBytes: s3IntPtr(4096),
		})
		check(t, err)
		compareJSON(t, answer.Get("localReceiptIds"), []string{id(3), id(4), id(6), id(7), "\U0001f60a"})
		compareJSON(t, objectIDs(answer.Get("rules")), []string{id(2), id(3), id(1), id(6), id(7)})
		compareJSON(t, objectIDs(answer.Get("notTrueHere")), []string{id(4)})
		compareJSON(t, objectIDs(answer.Get("events")), []string{id(1), id(2), id(3), id(4), id(6), id(7), "\U0001f60a"})
		tsAnswer := s3MustResult(t, s3Bridge(t, "recall-decisions", tsRepo, "searchAnswer", search,
			"hasQuery", true, "query", query, "paths", paths,
			"hasExplain", true, "explain", true, "hasMaxResponseBytes", true, "maxResponseBytes", 4096))
		compareJSON(t, answer, tsAnswer)

		callerSearch := jsjson.New("source", "meko", "results", []any{})
		caller, err := memory.RecallDecisions(repo, memory.RecallRequest{
			HasMekoAnswer: true, MekoAnswer: callerSearch, Paths: paths,
		})
		check(t, err)
		compareJSON(t, caller.Get("rules"), []any{})
		if caller.Get("localReceiptIds") != jsjson.Undefined {
			t.Fatal("caller-supplied results triggered local discovery")
		}
		tsCaller := s3MustResult(t, s3Bridge(t, "recall-decisions", tsRepo,
			"hasMekoAnswer", true, "mekoAnswer", callerSearch, "paths", paths))
		compareJSON(t, caller, tsCaller)

		query = "offline lookup"
		file := []string{"src/dep/index.mjs"}
		empty := jsjson.New("results", []any{})
		pathOnly, err := memory.RecallFrom(repo, discoverySearch{empty}, memory.RecallRequest{
			Query: &query, Paths: file,
		})
		check(t, err)
		compareJSON(t, pathOnly.Get("localReceiptIds"), []string{id(3)})
		compareJSON(t, objectIDs(pathOnly.Get("rules")), []string{id(3)})
		tsPathOnly := s3MustResult(t, s3Bridge(t, "recall-decisions", tsRepo, "searchAnswer", empty,
			"hasQuery", true, "query", query, "paths", file))
		compareJSON(t, pathOnly, tsPathOnly)
	})

	t.Run("per-worker suggestions", func(t *testing.T) {
		search := searchAnswer(id(1), id(2), id(11), id(12))
		plan := []any{
			jsjson.New("goal", "Update source", "paths", []string{"SRC"}, "acceptanceCriteria", []string{"works"}, "receiptIds", []string{}),
			jsjson.New("goal", "Update guide", "paths", []string{"docs/guide.md"}, "acceptanceCriteria", []string{"works"}, "receiptIds", []string{id(1)}),
		}
		query := "worker suggestions"
		assignments, err := handoff.CreateHandoffWith(repo, discoverySearch{search}, plan, base, &query)
		check(t, err)
		compareJSON(t, assignments[0].Get("receiptIds"), []string{id(2), id(11)})
		compareJSON(t, assignments[1].Get("receiptIds"), []string{id(1), id(10), id(11)})
		tsAssignments := s3MustResult(t, s3Bridge(t, "handoff-create", tsRepo, "searchAnswer", search,
			"input", plan, "base", base, "hasQuery", true, "query", query))
		compareJSON(t, assignments, tsAssignments)
	})
}
