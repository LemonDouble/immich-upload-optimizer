package main

import (
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"strings"
	"testing"

	"github.com/gorilla/websocket"
)

const publicHost = "immich.example.com"

// immich v4 blocks cookie-authenticated requests when Origin and Host differ, so every
// request forwarded on behalf of a client must carry the Host the client used.
func TestUpstreamReceivesClientHost(t *testing.T) {
	receivedHosts := make(chan string, 10)
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		receivedHosts <- r.Host
		if websocket.IsWebSocketUpgrade(r) {
			upgrader := websocket.Upgrader{CheckOrigin: func(*http.Request) bool { return true }}
			if conn, err := upgrader.Upgrade(w, r, nil); err == nil {
				conn.Close()
			}
			return
		}
		_, _ = io.Copy(io.Discard, r.Body)
		_, _ = w.Write([]byte("{\"results\":[]}\n"))
	}))
	t.Cleanup(upstream.Close)

	previousUpstreamURL, previousDevMITMproxy, previousProxy, previousLogger := upstreamURL, DevMITMproxy, proxy, baseLogger
	t.Cleanup(func() {
		upstreamURL, DevMITMproxy, proxy, baseLogger = previousUpstreamURL, previousDevMITMproxy, previousProxy, previousLogger
	})
	parsedUpstreamURL, _ := url.Parse(upstream.URL)
	upstreamURL, DevMITMproxy = upstream.URL, false
	proxy = httputil.NewSingleHostReverseProxy(parsedUpstreamURL)
	baseLogger = log.New(io.Discard, "", 0)

	optimizer := httptest.NewServer(http.HandlerFunc(handleRequest))
	t.Cleanup(optimizer.Close)

	expectPublicHost := func(t *testing.T) {
		t.Helper()
		if host := <-receivedHosts; host != publicHost {
			t.Errorf("upstream received Host %q, want %q", host, publicHost)
		}
	}

	for _, path := range []string{"/api/albums", "/api/assets/bulk-upload-check", "/api/sync/stream"} {
		t.Run(path, func(t *testing.T) {
			request, _ := http.NewRequest("POST", optimizer.URL+path, strings.NewReader(`{"assets":[]}`))
			request.Host = publicHost
			response, err := http.DefaultClient.Do(request)
			if err != nil {
				t.Fatal(err)
			}
			response.Body.Close()
			expectPublicHost(t)
		})
	}

	t.Run("upload", func(t *testing.T) {
		request := newUploadRequest(t, "valid")
		request.Host = publicHost
		if err := newJob(request, httptest.NewRecorder(), newCustomLogger(baseLogger, "")); err != nil {
			t.Fatal(err)
		}
		expectPublicHost(t) // permission check
		expectPublicHost(t) // upload
	})

	t.Run("websocket", func(t *testing.T) {
		conn, _, err := websocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(optimizer.URL, "http")+"/api/socket.io/", http.Header{"Host": {publicHost}})
		if err != nil {
			t.Fatal(err)
		}
		defer conn.Close()
		expectPublicHost(t)
	})
}
