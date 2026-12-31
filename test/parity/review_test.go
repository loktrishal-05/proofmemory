package parity

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/loktrishal-05/proofmemory/internal/counter"
	"github.com/loktrishal-05/proofmemory/internal/handoff"
	"github.com/loktrishal-05/proofmemory/internal/jsjson"
	"github.com/loktrishal-05/proofmemory/internal/memory"
	"github.com/loktrishal-05/proofmemory/internal/store"
)

type movingClient struct {
	memory.MekoClient
	destination string
}

func (c *movingClient) DatapackID() string { return c.destination }

func TestPublicationRecheckParity(t *testing.T) {
	clearEnvironmentSecrets(t)
	for _, change := range []bool{true, false} {
		name := "numeric-id"
		if change {
			name = "destination-changed"
		}
		t.Run(name, func(t *testing.T) {
			repo, tsRepo := t.TempDir(), t.TempDir()
			id := cliSeedVerified(t, repo, "test.rule", "Example", "Reason", []string{"src"}, strings.Repeat("a", 40), "agent", "patch", nil, []map[string]any{{"path": "a.test.js", "content": "test()"}}, "failed")
			s3CopyLedger(t, repo, tsRepo)
			fake := s3StartFakeMeko(t)
			pub, err := memory.Publication(repo, id, s3StrPtr("d1"), nil)
			check(t, err)
			fake.promoted = []*jsjson.Object{jsjson.New("id", float64(42), "data", pub.String("text"))}
			client := &movingClient{fake.connect("test-key"), "d1"}
			result, err := memory.Share(repo, id, client, func(plan *jsjson.Object) (string, bool, error) {
				if change {
					client.destination = "changed"
				}
				return id + " " + plan.String("digest"), true, nil
			})
			ts := s3MustResult(t, s3Bridge(t, "share", tsRepo, "id", id, "confirm", "match", "changeDestination", change,
				"fake", jsjson.New("promoted", fake.promoted), "at", s3LastTimestamp(t, store.LedgerPath(repo), "at"))).(*jsjson.Object)
			if change {
				s3CompareErr(t, err, ts.Get("error").(*jsjson.Object))
				if len(fake.requests) != 0 {
					t.Fatal("contacted Meko after destination changed")
				}
			} else {
				check(t, err)
				compareJSON(t, result, ts.Get("out"))
			}
			s3CompareFiles(t, store.LedgerPath(repo), store.LedgerPath(tsRepo))
		})
	}
}

func TestPathCaseParity(t *testing.T) {
	clearEnvironmentSecrets(t)
	repo, base := newFixture(t)
	for _, paths := range [][]any{{"src/İ", "src/i\u0307/file"}, {"src/ΟΣ", "src/ος/file"}, {"src/İ", "src/i/file"}} {
		t.Run(paths[0].(string), func(t *testing.T) {
			input := []any{jsjson.New("goal", "Work", "paths", paths, "acceptanceCriteria", []any{"done"}, "receiptIds", []any{})}
			got, err := handoff.CreateHandoff(repo, input, base, nil)
			ts := s3Bridge(t, "handoff-create", repo, "input", input, "base", base)
			if ts.Get("kind") != jsjson.Undefined {
				s3CompareErr(t, err, ts)
			} else {
				check(t, err)
				compareJSON(t, got, s3MustResult(t, ts))
			}
		})
	}
	t.Run("counter", func(t *testing.T) {
		id := cliSeedVerified(t, repo, "test.rule", "Example", "Reason", []string{"src"}, base, "agent", "patch", nil, []map[string]any{{"path": "test/İ.test.mjs", "content": testHeader + "test('ok',()=>assert.ok(true));\n"}}, "failed")
		file := filepath.Join(t.TempDir(), "test.patch")
		check(t, os.WriteFile(file, []byte(makePatch(t, repo, base, map[string]string{"test/i\u0307.test.mjs": "// new\n"})), 0600))
		patches := []string{file}
		got, err := counter.Counter(repo, id, patches, base)
		check(t, err)
		compareJSON(t, goJSON(t, got), tsGate(t, "counter", repo, "id", id, "patches", patches, "ref", base).Get("result"))
	})
}
