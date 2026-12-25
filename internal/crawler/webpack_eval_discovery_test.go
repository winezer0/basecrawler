package crawler

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"sync"
	"sync/atomic"
	"testing"
)

func TestWebpackEvalSourceMapRetainsConditionalAPIContracts(t *testing.T) {
	module := `function Actions() {
  async function load() { return fetch("/api/catalog"); }
  async function search(event) {
    event.preventDefault();
    return fetch("/api/search", {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ query: new FormData(event.currentTarget).get("query") })
    });
  }
  return jsxDEV("section", { children: [
    jsxDEV("button", { onClick: load }),
    jsxDEV("form", { onSubmit: search })
  ] });
}`
	webpackModule := "eval(__webpack_require__.ts(" + strconv.Quote(module) + "));"

	var runtimeHits, catalogHits, searchHits atomic.Int32
	var discoveryMu sync.Mutex
	var discoveries []Result
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/":
			w.Header().Set("Content-Type", "text/html")
			fmt.Fprint(w, `<script src="/app.js"></script>`)
		case "/app.js":
			w.Header().Set("Content-Type", "application/javascript")
			fmt.Fprint(w, `fetch("/api/runtime");`, webpackModule)
		case "/api/runtime":
			runtimeHits.Add(1)
			w.Header().Set("Content-Type", "application/json")
			fmt.Fprint(w, `{"ok":true}`)
		case "/api/catalog":
			catalogHits.Add(1)
			fmt.Fprint(w, `{"items":[]}`)
		case "/api/search":
			searchHits.Add(1)
			fmt.Fprint(w, `{"accepted":true}`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	opts := testNoProbeOptions()
	opts.MaxDepth, opts.MaxURLs, opts.Concurrency = 2, 16, 1
	opts.FollowRobots, opts.FollowSitemap, opts.FollowLLMS = false, false, false
	opts.ExtractChunkGraph = false
	opts.RouteExec = true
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
	results, err := crawler.Crawl(context.Background(), server.URL)
	if err != nil {
		t.Fatal(err)
	}
	if runtimeHits.Load() != 1 {
		t.Errorf("top-level request hits = %d, want 1", runtimeHits.Load())
	}
	if catalogHits.Load() != 0 || searchHits.Load() != 0 {
		t.Errorf("uninvoked event handlers sent requests: catalog=%d search=%d", catalogHits.Load(), searchHits.Load())
	}

	discoveryMu.Lock()
	defer discoveryMu.Unlock()
	foundCatalog, foundSearch := false, false
	for _, result := range discoveries {
		switch result.URL {
		case server.URL + "/api/catalog":
			foundCatalog = true
			if result.Method != "GET" || !result.Conditional || result.Evidence != "request-call" || result.Confidence != "clue" {
				t.Errorf("catalog discovery contract = %+v", result)
			}
		case server.URL + "/api/search":
			foundSearch = true
			if result.Method != "POST" || !result.Conditional || result.Evidence != "request-call" || result.Confidence != "clue" ||
				len(result.JSONBodyParams) != 1 || result.JSONBodyParams[0] != "query" || result.Headers["Content-Type"] != "application/json" {
				t.Errorf("search discovery contract = %+v", result)
			}
		}
	}
	if !foundCatalog || !foundSearch {
		t.Fatalf("webpack eval handler clues missing: catalog=%t search=%t discoveries=%+v final=%+v", foundCatalog, foundSearch, discoveries, results)
	}
}
