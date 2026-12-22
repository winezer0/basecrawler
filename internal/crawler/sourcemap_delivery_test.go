package crawler

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestCrawlerProcessesSourceMapHeadersAndInlineMaps(t *testing.T) {
	headerMap := sourceMapDeliveryDocument(t, `fetch("/api/header?source=map");
const options = {method: "POST", headers: {"Content-Type": "application/json"}, body: JSON.stringify({id: "header"})};
fetch("/api/header/submit", options);`)
	inlineMap := sourceMapDeliveryDocument(t, `fetch("/api/inline?source=map");
const options = {method: "POST", headers: {"Content-Type": "application/json"}, body: JSON.stringify({id: "inline"})};
fetch("/api/inline/submit", options);`)
	inlineURL := "data:application/json;base64," + base64.StdEncoding.EncodeToString(inlineMap)

	var mu sync.Mutex
	requests := map[string]int{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		requests[r.Method+" "+r.URL.RequestURI()]++
		mu.Unlock()
		w.Header().Set("Connection", "close")
		switch r.URL.Path {
		case "/":
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			_, _ = fmt.Fprint(w, `<script src="/assets/header.js"></script><script src="/assets/inline.js"></script>`)
		case "/assets/header.js":
			w.Header().Set("Content-Type", "application/javascript")
			w.Header().Set("SourceMap", "../maps/header.js.map")
			_, _ = fmt.Fprint(w, "//# sourceMappingURL=/maps/stale.js.map\n")
		case "/assets/inline.js":
			w.Header().Set("Content-Type", "application/javascript")
			_, _ = fmt.Fprintf(w, "//# sourceMappingURL=%s\n", inlineURL)
		case "/maps/header.js.map":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write(headerMap)
		case "/maps/stale.js.map":
			http.NotFound(w, r)
		case "/api/header", "/api/inline":
			w.Header().Set("Content-Type", "application/json")
			_, _ = fmt.Fprint(w, `{"ok":true}`)
		case "/api/header/submit", "/api/inline/submit":
			w.WriteHeader(http.StatusMethodNotAllowed)
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	var discoveryMu sync.Mutex
	var discoveries []Result
	opts := DefaultOptions()
	opts.MaxDepth = 3
	opts.MaxURLs = 32
	opts.MaxSeen = 128
	opts.Concurrency = 1
	opts.PerHostConcurrency = 1
	opts.Timeout = 5 * time.Second
	opts.MaxBodySize = 2 << 20
	opts.Scope = ScopeSameHost
	opts.FollowRobots = false
	opts.FollowSitemap = false
	opts.FollowLLMS = false
	opts.ProbeOpenAPI = false
	opts.FuzzPaths = false
	opts.ExtractChunkGraph = false
	opts.RouteExec = false
	opts.OnDiscovery = func(result Result) {
		discoveryMu.Lock()
		discoveries = append(discoveries, result)
		discoveryMu.Unlock()
	}

	crawler, err := New(opts)
	if err != nil {
		t.Fatal(err)
	}
	defer crawler.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	results, err := crawler.Crawl(ctx, server.URL+"/")
	if err != nil {
		t.Fatalf("crawl failed: %v", err)
	}

	mu.Lock()
	requestCounts := make(map[string]int, len(requests))
	for key, count := range requests {
		requestCounts[key] = count
	}
	mu.Unlock()
	for _, key := range []string{
		"GET /maps/header.js.map",
		"GET /api/header?source=map",
		"GET /api/inline?source=map",
	} {
		if requestCounts[key] != 1 {
			t.Errorf("request count for %q = %d, want 1; all requests: %v", key, requestCounts[key], requestCounts)
		}
	}
	if requestCounts["GET /maps/stale.js.map"] != 0 {
		t.Errorf("annotation map should be suppressed by SourceMap header: %v", requestCounts)
	}
	if requestCounts["POST /api/header/submit"] != 0 || requestCounts["POST /api/inline/submit"] != 0 {
		t.Errorf("discovered POST contracts must not be sent by the crawler: %v", requestCounts)
	}

	if !hasCrawlerResult(results, "/api/header?source=map", http.StatusOK) ||
		!hasCrawlerResult(results, "/api/inline?source=map", http.StatusOK) {
		t.Fatalf("map-backed GET endpoints were not fetched successfully: %+v", results)
	}
	discoveryMu.Lock()
	defer discoveryMu.Unlock()
	for _, endpoint := range []string{"/api/header/submit", "/api/inline/submit"} {
		found := false
		for _, result := range discoveries {
			if result.Method == http.MethodPost && result.URL == server.URL+endpoint && result.Source == "sourcemap:content" {
				found = true
				break
			}
		}
		if !found {
			t.Errorf("POST contract %s was not retained in discoveries: %+v", endpoint, discoveries)
		}
	}
}

func sourceMapDeliveryDocument(t *testing.T, content string) []byte {
	t.Helper()
	body, err := json.Marshal(map[string]any{
		"version":        3,
		"sources":        []string{"src/client.ts"},
		"sourcesContent": []string{content},
	})
	if err != nil {
		t.Fatal(err)
	}
	return body
}

func hasCrawlerResult(results []Result, path string, status int) bool {
	for _, result := range results {
		if result.URL != "" && result.StatusCode == status &&
			strings.HasSuffix(result.URL, path) {
			return true
		}
	}
	return false
}
