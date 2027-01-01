package crawler

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"regexp"
	"sync"
	"testing"
)

func TestDocumentWriteScriptUsesNormalResolutionScopeAndSuffixPolicy(t *testing.T) {
	var mu sync.Mutex
	hits := map[string]int{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		hits[r.Method+" "+r.URL.RequestURI()]++
		mu.Unlock()
		switch r.URL.Path {
		case "/catalog/page/":
			w.Header().Set("Content-Type", "text/html")
			fmt.Fprint(w, `<base href="/public/"><script>
window.Loader || document.write('<script src="fallback/vendor.js"><\/script>');
document.write('<script src="excluded.css"><\/script>');
document.write('<script src="/outside.js"><\/script>');
function local(document){document.write('<script src="/shadowed.js"><\/script>');}
if(false)document.write('<script src="/dead.js"><\/script>');
</script>`)
		case "/public/fallback/vendor.js":
			w.Header().Set("Content-Type", "text/javascript")
			fmt.Fprint(w, `fetch('/api/items?mode=actual');`)
		case "/api/items":
			w.Header().Set("Content-Type", "application/json")
			fmt.Fprint(w, `{}`)
		default:
			t.Errorf("unexpected request: %s %s", r.Method, r.URL)
		}
	}))
	defer server.Close()
	opts := testNoProbeOptions()
	opts.JSEngine, opts.RouteExec = JSEngineGoja, false
	opts.FollowRobots, opts.FollowSitemap, opts.FollowLLMS = false, false, false
	opts.Scope, opts.ScopeRegex = ScopeRegex, regexp.MustCompile("^"+regexp.QuoteMeta(server.URL)+"/(?:catalog/page/|public/.*|api/items.*)$")
	opts.Concurrency, opts.MaxURLs = 1, 12
	c, err := New(opts)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	rows, err := c.Crawl(context.Background(), server.URL+"/catalog/page/")
	if err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	defer mu.Unlock()
	for _, target := range []string{"GET /catalog/page/", "GET /public/fallback/vendor.js", "GET /api/items?mode=actual"} {
		if hits[target] != 1 {
			t.Fatalf("missing or duplicated %s: %v, rows=%+v", target, hits, rows)
		}
	}
	if len(hits) != 3 {
		t.Fatalf("unproven, out-of-scope or CSS request sent: %v", hits)
	}
}

func TestDocumentWriteDefaultExecutionKeepsUnobservedFallbackAsClue(t *testing.T) {
	var mu sync.Mutex
	hits := map[string]int{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		hits[r.URL.Path]++
		mu.Unlock()
		w.Header().Set("Content-Type", "text/html")
		fmt.Fprint(w, `<script>window.Library || document.write('<script src="/vendor.js"><\/script>');</script>`)
	}))
	defer server.Close()
	opts := testNoProbeOptions()
	opts.FollowRobots, opts.FollowSitemap, opts.FollowLLMS = false, false, false
	opts.Concurrency, opts.MaxURLs = 1, 12
	if !opts.RouteExec {
		t.Fatal("test must exercise the default execution mode")
	}
	c, err := New(opts)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	rows, err := c.Crawl(context.Background(), server.URL+"/")
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, row := range rows {
		if row.URL != server.URL+"/vendor.js" {
			continue
		}
		found = true
		if row.Method != "GET" || !row.Conditional || row.Confidence != "clue" || row.Evidence != "module-load" || row.StatusCode != 0 {
			t.Fatalf("unobserved fallback lost its evidence boundary: %+v", row)
		}
	}
	if !found {
		t.Fatalf("fallback clue missing: %+v", rows)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(hits) != 1 || hits["/"] != 1 {
		t.Fatalf("unobserved fallback caused an HTTP request: %v", hits)
	}
}
