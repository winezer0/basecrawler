package crawler

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestCrawlParsesExplicitModuleWithGenericContentType(t *testing.T) {
	fetched := map[string]bool{}
	var discoveries []Result
	moduleAccept := ""
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fetched[r.URL.Path] = true
		switch r.URL.Path {
		case "/":
			w.Header().Set("Content-Type", "text/html")
			fmt.Fprint(w, `<script type="module" src="/entry.js"></script>`)
		case "/entry.js":
			w.Header().Set("Content-Type", "text/javascript")
			fmt.Fprint(w, `import "./component.js"; import "./html.js";`)
		case "/component.js":
			moduleAccept = r.Header.Get("Accept")
			if strings.Contains(moduleAccept, "text/html") {
				w.Header().Set("Content-Type", "text/plain")
				fmt.Fprint(w, `<script>fetch("/api/from-wrong-negotiation");</script>`)
				break
			}
			w.Header().Set("Content-Type", "application/octet-stream")
			fmt.Fprint(w, `fetch("/api/from-module");fetch("/api/search",{method:"POST",headers:{"Content-Type":"application/json"},body:JSON.stringify({query:new FormData(document.querySelector("form")).get("query")})});`)
		case "/html.js":
			w.Header().Set("Content-Type", "text/html")
			fmt.Fprint(w, `<html><body>/api/not-module-source</body></html>`)
		case "/api/from-module":
			w.Header().Set("Content-Type", "application/json")
			fmt.Fprint(w, `{"ok":true}`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	opts := testNoProbeOptions()
	opts.FollowRobots, opts.FollowSitemap, opts.FollowLLMS = false, false, false
	opts.Concurrency, opts.MaxDepth, opts.MaxResourceDepth, opts.MaxURLs = 1, 2, 4, 20
	opts.RouteExec = true
	opts.OnDiscovery = func(result Result) { discoveries = append(discoveries, result) }
	c, err := New(opts)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()

	rows, err := c.Crawl(context.Background(), server.URL)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	foundPostResult := false
	foundPostDiscovery := false
	for _, row := range rows {
		if row.URL == server.URL+"/api/from-module" && row.Method == http.MethodGet {
			found = true
		}
		if row.URL == server.URL+"/api/not-module-source" {
			t.Fatalf("HTML response to a module request was parsed as JavaScript: %+v", row)
		}
		if row.URL == server.URL+"/api/search" && row.Method == http.MethodPost {
			foundPostResult = true
		}
		if row.URL == server.URL+"/api/from-wrong-negotiation" {
			t.Fatalf("module request used a document Accept header: %+v", row)
		}
	}
	for _, row := range discoveries {
		if row.URL == server.URL+"/api/search" && row.Method == http.MethodPost && row.Evidence == "request-call" {
			foundPostDiscovery = true
		}
	}
	if !found || !fetched["/api/from-module"] {
		t.Fatalf("explicit module request with generic MIME did not expose its request: found=%v fetched=%v rows=%+v", found, fetched, rows)
	}
	if !foundPostDiscovery {
		t.Fatalf("explicit module POST contract was not retained in discoveries: %+v", discoveries)
	}
	if !foundPostResult || moduleAccept != "*/*" || fetched["/api/search"] {
		t.Fatalf("module request semantics were not preserved: postResult=%v accept=%q fetched=%v rows=%+v", foundPostResult, moduleAccept, fetched, rows)
	}
	if _, ok := c.moduleBodies[server.URL+"/component.js"]; !ok {
		t.Fatal("generic-MIME JavaScript module was not retained for route replay")
	}
	if _, ok := c.moduleBodies[server.URL+"/html.js"]; ok {
		t.Fatal("HTML response was retained as a JavaScript module")
	}
}
