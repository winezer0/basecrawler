package crawler

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestSourceMapESMFetchContractsDefaultBudgetThreeRounds(t *testing.T) {
	content := `import { encode } from "./codec.js";
const payload = {sku: "sku-7", quantity: 1};
const body = payload;
const headers = {"Content-Type": "application/json", "X-Trace": "trace-1"};
const options = {method: "POST", headers, body: JSON.stringify(body)};
const postOptions = options;
const getOptions = {headers: {"X-Mode": "catalog"}};
export function load() {
  fetch("/api/catalog?section=featured", getOptions);
  fetch("/api/checkout?mode=fast", postOptions);
}`
	mapBody, err := json.Marshal(map[string]any{
		"version":        3,
		"sources":        []string{"src/client.ts"},
		"sourcesContent": []string{content},
	})
	if err != nil {
		t.Fatal(err)
	}
	counts := map[string]int{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		counts[r.Method+" "+r.URL.Path]++
		switch r.URL.Path {
		case "/entry.js":
			w.Header().Set("Content-Type", "application/javascript")
			_, _ = fmt.Fprint(w, `//# sourceMappingURL=/bad.map\n`+"\n"+`//# sourceMappingURL=/app.js.map`)
		case "/app.js.map":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write(mapBody)
		case "/api/catalog":
			w.Header().Set("Content-Type", "application/json")
			_, _ = fmt.Fprint(w, `{"items":[]}`)
		case "/api/checkout":
			w.WriteHeader(http.StatusCreated)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer server.Close()

	for round := 1; round <= 3; round++ {
		before := make(map[string]int, len(counts))
		for key, value := range counts {
			before[key] = value
		}
		opts := DefaultOptions()
		opts.MaxDepth = 2
		opts.MaxURLs = 64
		opts.MaxBodySize = 2 << 20
		opts.Concurrency = 1
		opts.PerHostConcurrency = 1
		opts.Retries = 0
		opts.FollowRobots = false
		opts.FollowRobotsDisallow = false
		opts.FollowSitemap = false
		opts.FollowLLMS = false
		opts.ProbeOpenAPI = false
		opts.FuzzPaths = false
		opts.RouteExec = false
		opts.RouteExpand = false
		opts.ExtractChunkGraph = false
		opts.Deobfuscate = false
		opts.DeobfExec = false
		var discoveries []Result
		opts.OnDiscovery = func(result Result) { discoveries = append(discoveries, result) }
		crawler, err := New(opts)
		if err != nil {
			t.Fatal(err)
		}
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		results, crawlErr := crawler.Crawl(ctx, server.URL+"/entry.js")
		cancel()
		_ = crawler.Close()
		if crawlErr != nil {
			t.Fatalf("round %d crawl: %v", round, crawlErr)
		}
		if counts["GET /app.js.map"]-before["GET /app.js.map"] != 1 {
			t.Errorf("round %d valid source map fetch count=%d, want 1", round, counts["GET /app.js.map"]-before["GET /app.js.map"])
		}
		if counts["GET /bad.map"]-before["GET /bad.map"] != 0 {
			t.Errorf("round %d malformed source map fetched", round)
		}
		if counts["POST /api/checkout"]-before["POST /api/checkout"] != 0 {
			t.Errorf("round %d sent a POST request", round)
		}
		if counts["GET /api/catalog"]-before["GET /api/catalog"] != 1 {
			t.Errorf("round %d GET API fetch count=%d, want 1", round, counts["GET /api/catalog"]-before["GET /api/catalog"])
		}
		var mapOK, getOK, postContract bool
		for _, result := range results {
			if result.URL == server.URL+"/app.js.map" && result.StatusCode == http.StatusOK && result.ContentType == "application/json" {
				mapOK = true
			}
			if result.URL == server.URL+"/api/catalog?section=featured" && result.Method == "GET" && result.StatusCode == http.StatusOK &&
				len(result.Params) == 1 && result.Params[0] == "section" {
				getOK = true
			}
			if result.URL == server.URL+"/api/checkout?mode=fast" && result.Method == "POST" && result.StatusCode == 0 &&
				len(result.Params) == 1 && result.Params[0] == "mode" &&
				len(result.JSONBodyParams) == 2 && result.JSONBodyParams[0] == "sku" && result.JSONBodyParams[1] == "quantity" &&
				result.Headers["Content-Type"] == "application/json" {
				postContract = true
			}
		}
		if !mapOK || !getOK || !postContract {
			t.Errorf("round %d missing ESM source map contract: map=%t get=%t post=%t results=%+v discoveries=%+v", round, mapOK, getOK, postContract, results, discoveries)
		}
		if !hasDiscoveredRequest(discoveries, server.URL+"/api/checkout?mode=fast", "POST", []string{"mode"}, []string{"sku", "quantity"}) {
			t.Errorf("round %d POST discovery evidence missing: %+v", round, discoveries)
		}
	}
}

func hasDiscoveredRequest(discoveries []Result, raw, method string, params, body []string) bool {
	for _, result := range discoveries {
		if result.URL == raw && result.Method == method && equalStrings(result.Params, params) && equalStrings(result.JSONBodyParams, body) {
			return true
		}
	}
	return false
}

func equalStrings(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func TestSourceMapNegativeCacheUsesObservedRedirectAliasesPerCrawl(t *testing.T) {
	statuses := []int{http.StatusNotFound, http.StatusGone, http.StatusUnauthorized, http.StatusForbidden, http.StatusMethodNotAllowed, http.StatusInternalServerError}
	hits := map[string]int{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits[r.URL.Path]++
		if strings.HasSuffix(r.URL.Path, "/") && strings.Contains(r.URL.Path, ".map/") {
			status := statusFromMapPath(r.URL.Path)
			w.Header().Set("Location", fmt.Sprintf("/z-%d.map-target", status))
			w.WriteHeader(http.StatusPermanentRedirect)
			return
		}
		if strings.Contains(r.URL.Path, ".map-target") {
			w.WriteHeader(statusFromMapPath(r.URL.Path))
			return
		}
		if r.URL.Path == "/entry.js" {
			w.Header().Set("Content-Type", "application/javascript")
			var source strings.Builder
			for _, status := range statuses {
				fmt.Fprintf(&source, "//# sourceMappingURL=/a-%d.map/\n//# sourceMappingURL=/z-%d.map-target\n", status, status)
			}
			_, _ = w.Write([]byte(source.String()))
			return
		}
		w.WriteHeader(http.StatusNotFound)
	}))
	defer server.Close()

	for round := 1; round <= 3; round++ {
		before := map[string]int{}
		for path, count := range hits {
			before[path] = count
		}
		opts := DefaultOptions()
		opts.MaxDepth = 1
		opts.MaxURLs = 64
		opts.MaxBodySize = 2 << 20
		opts.Concurrency = 1
		opts.PerHostConcurrency = 1
		opts.Timeout = 3 * time.Second
		opts.Retries = 0
		opts.FollowRobots = false
		opts.FollowRobotsDisallow = false
		opts.FollowSitemap = false
		opts.FollowLLMS = false
		opts.ProbeOpenAPI = false
		opts.FuzzPaths = false
		opts.RouteExec = false
		opts.RouteExpand = false
		opts.ExtractChunkGraph = false
		opts.Deobfuscate = false
		opts.DeobfExec = false
		var discoveries []Result
		opts.OnDiscovery = func(result Result) { discoveries = append(discoveries, result) }
		crawler, err := New(opts)
		if err != nil {
			t.Fatal(err)
		}
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		results, crawlErr := crawler.Crawl(ctx, server.URL+"/entry.js")
		cancel()
		_ = crawler.Close()
		if crawlErr != nil {
			t.Fatalf("round %d crawl: %v", round, crawlErr)
		}

		for _, status := range statuses {
			aliasPath := fmt.Sprintf("/a-%d.map/", status)
			targetPath := fmt.Sprintf("/z-%d.map-target", status)
			wantTargetHits := 2
			if status == http.StatusNotFound || status == http.StatusGone {
				wantTargetHits = 1
			}
			if got := hits[aliasPath] - before[aliasPath]; got != 1 {
				t.Errorf("round %d status %d redirect alias requests=%d, want 1", round, status, got)
			}
			if got := hits[targetPath] - before[targetPath]; got != wantTargetHits {
				t.Errorf("round %d status %d target requests=%d, want %d", round, status, got, wantTargetHits)
			}
			if status == http.StatusNotFound || status == http.StatusGone {
				if !hasDiscoveredSourceMapURL(discoveries, server.URL+aliasPath) || !hasDiscoveredSourceMapURL(discoveries, server.URL+targetPath) {
					t.Errorf("round %d status %d lost original source map discoveries: %+v", round, status, discoveries)
				}
			}
			var sawResponse bool
			for _, result := range results {
				if result.StatusCode == status && result.Source == "sourcemap" &&
					(result.RequestedURL == server.URL+aliasPath || result.RequestedURL == server.URL+targetPath) {
					sawResponse = true
					break
				}
			}
			if !sawResponse {
				t.Errorf("round %d status %d response evidence missing: %+v", round, status, results)
			}
		}
	}
}

func statusFromMapPath(path string) int {
	for _, status := range []int{404, 410, 401, 403, 405, 500} {
		if strings.Contains(path, fmt.Sprintf("-%d.map", status)) {
			return status
		}
	}
	return http.StatusNotFound
}

func hasDiscoveredSourceMapURL(discoveries []Result, want string) bool {
	for _, discovery := range discoveries {
		if discovery.URL == want && discovery.Source == "sourcemap" {
			return true
		}
	}
	return false
}

func TestSourceMapNegativeCacheRecognizesCommentReferenceAliasPerCrawl(t *testing.T) {
	hits := map[string]int{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits[r.URL.Path]++
		switch r.URL.Path {
		case "/":
			w.Header().Set("Content-Type", "text/html")
			_, _ = fmt.Fprint(w, `<script src="/app.js"></script>`)
		case "/app.js":
			w.Header().Set("Content-Type", "application/javascript")
			_, _ = fmt.Fprint(w, `//# sourceMappingURL=/maps/app.js.map/`)
		case "/maps/app.js.map/":
			w.Header().Set("Location", "/maps/app.js.map")
			w.WriteHeader(http.StatusPermanentRedirect)
		case "/maps/app.js.map":
			w.WriteHeader(http.StatusNotFound)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer server.Close()

	for round := 1; round <= 3; round++ {
		beforeTarget := hits["/maps/app.js.map"]
		opts := DefaultOptions()
		opts.MaxDepth = 2
		opts.MaxURLs = 32
		opts.MaxBodySize = 2 << 20
		opts.Concurrency = 1
		opts.PerHostConcurrency = 1
		opts.Retries = 0
		opts.FollowRobots = false
		opts.FollowRobotsDisallow = false
		opts.FollowSitemap = false
		opts.FollowLLMS = false
		opts.ProbeOpenAPI = false
		opts.FuzzPaths = false
		opts.RouteExec = false
		opts.RouteExpand = false
		opts.ExtractChunkGraph = false
		opts.Deobfuscate = false
		opts.DeobfExec = false
		var discoveries []Result
		opts.OnDiscovery = func(result Result) { discoveries = append(discoveries, result) }
		crawler, err := New(opts)
		if err != nil {
			t.Fatal(err)
		}
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		results, crawlErr := crawler.Crawl(ctx, server.URL+"/")
		cancel()
		_ = crawler.Close()
		if crawlErr != nil {
			t.Fatalf("round %d crawl: %v", round, crawlErr)
		}
		if got := hits["/maps/app.js.map"] - beforeTarget; got != 1 {
			t.Errorf("round %d redirected missing source map target requests=%d, want 1", round, got)
		}
		var sawCommentDiscovery, sawMissingResponse bool
		for _, discovery := range discoveries {
			if discovery.URL == server.URL+"/maps/app.js.map/" && discovery.Evidence == "comment-reference" {
				sawCommentDiscovery = true
			}
		}
		for _, result := range results {
			if result.StatusCode == http.StatusNotFound &&
				(result.RequestedURL == server.URL+"/maps/app.js.map/" || result.URL == server.URL+"/maps/app.js.map") {
				sawMissingResponse = true
			}
		}
		if !sawCommentDiscovery {
			t.Errorf("round %d lost source-map comment evidence: %+v", round, discoveries)
		}
		if !sawMissingResponse {
			t.Errorf("round %d lost the observed 404 response: %+v", round, results)
		}
	}
}
