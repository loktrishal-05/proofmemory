package parity

import (
	"encoding/json"
	"fmt"
	"net/http"

	"testing"

	"github.com/loktrishal-05/proofmemory/internal/meko"
)

func TestMekoRedirectParity(t *testing.T) {
	seen := make(chan bool, 2)
	destination := fixtureHTTP(t, "destination", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seen <- r.Header.Get("Authorization") != ""
		w.WriteHeader(401)
	}))
	origin := fixtureHTTP(t, "origin", http.RedirectHandler(destination, 307))
	ts := nextRecordedObject(t, "slice-meko-url-search")
	_, err := meko.New("test-key", "d1", origin).Search("q", 1)
	s3CompareErr(t, err, ts)
	if len(seen) != 0 {
		t.Fatal("neither client may follow a redirect")
	}
}

func TestMekoResponseParity(t *testing.T) {
	for _, tc := range []struct {
		name, prefix, content string
		reject                bool
	}{
		{"bom", "\ufeff", "[]", false},
		{"invalid-content", "", "{}", true},
		{"null-part", "", "[null]", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			url := fixtureHTTP(t, "reply", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				var body struct {
					ID     int `json:"id"`
					Params struct{ Name string }
				}
				if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
					t.Error(err)
					return
				}
				w.Header().Set("Content-Type", "application/json")
				result := `{"structuredContent":{"id":"c"}}`
				if body.Params.Name == "knowledgebase_search" {
					result = fmt.Sprintf(`{"content":%s,"structuredContent":{"results":[]}}`, tc.content)
				}
				fmt.Fprintf(w, "%s{\"id\":%d,\"result\":%s}", tc.prefix, body.ID, result)
			}))
			ts := nextRecordedObject(t, "slice-meko-url-search")
			got, err := meko.New("test-key", "d1", url).Search("q", 1)
			if tc.reject {
				if ts.Get("kind") != "TypeError" || err == nil || s3ErrorKind(err) != "MekoUnavailable" {
					t.Fatalf("malformed tool reply must fail, TS %v, Go %v", ts.Get("kind"), err)
				}
				return
			}
			check(t, err)
			compareJSON(t, got, s3MustResult(t, ts))
		})
	}
}

func TestMekoPaginationErrorParity(t *testing.T) {
	for _, pages := range []string{`"0x2"`, `[2]`} {
		t.Run(pages, func(t *testing.T) {
			url := fixtureHTTP(t, "reply", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				var body struct {
					ID     int
					Params struct {
						Name      string
						Arguments struct{ Page int }
					}
				}
				if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
					t.Error(err)
					return
				}
				result := `{"id":"c"}`
				if body.Params.Name == "memory_get_all" {
					result = fmt.Sprintf(`{"promoted_memories":[],"total_pages":%s}`, pages)
					if body.Params.Arguments.Page > 1 {
						result = `{"error":"page unavailable"}`
					}
				}
				fmt.Fprintf(w, `{"id":%d,"result":{"structuredContent":%s}}`, body.ID, result)
			}))
			ts := nextRecordedObject(t, "slice-meko-url-find")
			_, err := meko.New("test-key", "d1", url).FindMemory("example", "id", "hash", true, nil)
			s3CompareErr(t, err, ts)
		})
	}
}
