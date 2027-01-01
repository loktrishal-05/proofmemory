package parity

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
)

type parityRoundTripper func(*http.Request) (*http.Response, error)

func (roundTrip parityRoundTripper) RoundTrip(req *http.Request) (*http.Response, error) {
	return roundTrip(req)
}

type fixtureResponse struct {
	*httptest.ResponseRecorder
	dropped bool
}

// fixtureHTTP exercises the client's HTTP handling without opening a socket.
func fixtureHTTP(t *testing.T, name string, handler http.Handler) string {
	t.Helper()
	host := name + ".invalid"
	fixtureHTTPHost(t, host, handler)
	return "http://" + host
}

func fixtureHTTPHost(t *testing.T, host string, handler http.Handler) {
	t.Helper()
	previous := http.DefaultTransport
	http.DefaultTransport = parityRoundTripper(func(req *http.Request) (*http.Response, error) {
		if req.URL.Host != host {
			if _, ok := previous.(parityRoundTripper); ok {
				return previous.RoundTrip(req)
			}
			return nil, fmt.Errorf("unexpected HTTP request to %s", req.URL)
		}
		if req.Body != nil {
			defer req.Body.Close()
		}
		w := &fixtureResponse{ResponseRecorder: httptest.NewRecorder()}
		handler.ServeHTTP(w, req)
		if w.dropped {
			return nil, io.EOF
		}
		return w.Result(), nil
	})
	t.Cleanup(func() {
		http.DefaultTransport = previous
	})
}
