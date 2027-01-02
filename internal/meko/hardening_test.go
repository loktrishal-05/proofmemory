package meko

import (
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/loktrishal-05/proofmemory/internal/jsjson"
)

type fixtureTransport func(*http.Request) (*http.Response, error)

func (f fixtureTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	return f(req)
}

func fixtureClient(key, body string) *Client {
	c := New(key, "fixture", "https://example.invalid")
	c.httpClient.Transport = fixtureTransport(func(*http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body))}, nil
	})
	return c
}

func TestClientScrubsKeyFromRemoteErrors(t *testing.T) {
	const key = "synthetic-test-key"
	for _, reply := range []string{
		`{"id":1,"error":{"message":"server echoed synthetic-test-key"}}`,
		`{"id":1,"result":{"isError":true,"content":[{"type":"text","text":"server echoed synthetic-test-key"}]}}`,
	} {
		c := fixtureClient(key, reply)
		c.ready = true
		_, err := c.call("fixture", nil, nil)
		if err == nil || strings.Contains(err.Error(), key) || !strings.Contains(err.Error(), "[REDACTED]") {
			t.Fatalf("expected scrubbed error, got %v", err)
		}
	}
}

func TestMekoResponseLimit(t *testing.T) {
	c := fixtureClient("key", strings.Repeat(" ", (8<<20)+1))
	if _, err := c.send(jsjson.New()); err == nil || !strings.Contains(err.Error(), "exceeds 8 MiB") {
		t.Fatalf("expected response size error, got %v", err)
	}
}
