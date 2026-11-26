package crawler

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
)

func TestQueryContextHandlerReportsPOSTContractWithoutSending(t *testing.T) {
	var postRequests atomic.Int32
	var server *httptest.Server
	server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/":
			w.Header().Set("Content-Type", "text/html")
			fmt.Fprint(w, `<script src="/app.js"></script>`)
		case "/app.js":
			w.Header().Set("Content-Type", "application/javascript")
			fmt.Fprint(w, `const site = new URLSearchParams(location.search).get("site") || "fallback";
async function search(event) {
  event.preventDefault();
  await fetch("/api/"+site+"/search", {method:"POST", headers:{"Content-Type":"application/json"}, body:JSON.stringify({query:new FormData(event.target).get("query")})});
}
createElement("form", {onSubmit: search});`)
		default:
			if r.Method == http.MethodPost {
				postRequests.Add(1)
			}
			w.Header().Set("Content-Type", "application/json")
			fmt.Fprint(w, `{"ok":true}`)
		}
	}))
	defer server.Close()

	opts := testNoProbeOptions()
	opts.FollowRobots = false
	opts.FollowSitemap = false
	opts.FollowLLMS = false
	opts.RouteExec = false
	opts.MaxDepth = 1
	opts.MaxURLs = 8
	opts.Concurrency = 1
	c, err := New(opts)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()

	results, err := c.Crawl(context.Background(), server.URL+"/?site=actual")
	if err != nil {
		t.Fatal(err)
	}
	for _, result := range results {
		if result.URL != server.URL+"/api/actual/search" {
			continue
		}
		if result.Method != http.MethodPost || result.StatusCode != 0 || result.Confidence != "interface" {
			t.Fatalf("POST interface result = %+v", result)
		}
		if len(result.JSONBodyParams) != 1 || result.JSONBodyParams[0] != "query" {
			t.Fatalf("body metadata = %v", result.JSONBodyParams)
		}
		if result.Headers["Content-Type"] != "application/json" {
			t.Fatalf("headers = %v", result.Headers)
		}
		if got := postRequests.Load(); got != 0 {
			t.Fatalf("unexpected POST requests sent: %d", got)
		}
		return
	}
	t.Fatalf("concrete POST contract was not reported: %+v", results)
}
