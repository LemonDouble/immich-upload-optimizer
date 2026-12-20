package main

import (
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"testing"
)

func TestResumableUploadsAreBlocked(t *testing.T) {
	forwardedPaths := make(chan string, 10)
	upstream := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		forwardedPaths <- r.URL.Path
	}))
	t.Cleanup(upstream.Close)

	previousProxy, previousLogger := proxy, baseLogger
	t.Cleanup(func() { proxy, baseLogger = previousProxy, previousLogger })
	parsedUpstreamURL, _ := url.Parse(upstream.URL)
	proxy = httputil.NewSingleHostReverseProxy(parsedUpstreamURL)
	baseLogger = log.New(io.Discard, "", 0)

	for _, test := range []struct {
		method, path string
		blocked      bool
	}{
		{"POST", "/api/uploads", true},
		{"OPTIONS", "/api/uploads", true},
		{"PATCH", "/api/uploads/0b7c1f5e-8d1c-4a53-9a43-5f4d6f0c2b11", true},
		{"PUT", "/api/uploads/0b7c1f5e-8d1c-4a53-9a43-5f4d6f0c2b11/sidecar", true},
		{"GET", "/api/uploads-unrelated", false},
		{"GET", "/api/server/ping", false},
	} {
		t.Run(test.method+" "+test.path, func(t *testing.T) {
			recorder := httptest.NewRecorder()
			handleRequest(recorder, httptest.NewRequest(test.method, test.path, nil))

			wantStatus, wantForwarded := http.StatusOK, 1
			if test.blocked {
				wantStatus, wantForwarded = http.StatusInternalServerError, 0
			}
			if recorder.Code != wantStatus {
				t.Errorf("status = %d, want %d", recorder.Code, wantStatus)
			}
			if forwarded := len(forwardedPaths); forwarded != wantForwarded {
				t.Errorf("forwarded %d requests to immich, want %d", forwarded, wantForwarded)
			}
			for len(forwardedPaths) > 0 {
				<-forwardedPaths
			}
		})
	}
}
