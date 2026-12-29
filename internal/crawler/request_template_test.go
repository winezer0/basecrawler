package crawler

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
)

func TestRequestTemplatesRemainEvidenceAcrossEntryPoints(t *testing.T) {
	for _, html := range []bool{false, true} {
		for _, probe := range []bool{false, true} {
			t.Run(fmt.Sprintf("html=%t/probe=%t", html, probe), func(t *testing.T) {
				var mu sync.Mutex
				hits := map[string]int{}
				source := `function act(input){if(input){
fetch('/api/items/{id}');fetch('/api/items/%257Bid%257D');
fetch('/api/unknown-method',{method:unknownMethod});
fetch('/api/unknown-query?q='+unknownValue);
}}
fetch('/api/known?page=1');
fetch('/api/filter?filter=%7B%22name%22%3A%22a%26b%22%7D');
fetch('/api/write',{method:'POST',body:JSON.stringify({query:'blue'})});`
				server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					mu.Lock()
					hits[r.Method+" "+r.URL.Path]++
					mu.Unlock()
					switch r.URL.Path {
					case "/":
						w.Header().Set("Content-Type", "text/html")
						fmt.Fprint(w, `<html><script src="/entry.js"></script></html>`)
					case "/entry.js":
						w.Header().Set("Content-Type", "text/javascript")
						fmt.Fprint(w, source)
					default:
						w.Header().Set("Content-Type", "application/json")
						w.WriteHeader(http.StatusUnauthorized)
						fmt.Fprint(w, `{}`)
					}
				}))
				defer server.Close()
				opts := testNoProbeOptions()
				opts.Scope, opts.Concurrency, opts.MaxURLs = ScopeSameHost, 1, 30
				opts.MaxDepth, opts.MaxResourceDepth = 2, 8
				opts.FollowRobots, opts.FollowSitemap, opts.FollowLLMS = false, false, false
				opts.JSEngine, opts.ProbeConditionalGET = JSEngineGoja, probe
				c, err := New(opts)
				if err != nil {
					t.Fatal(err)
				}
				defer c.Close()
				entry := server.URL + "/entry.js"
				if html {
					entry = server.URL + "/"
				}
				results, err := c.Crawl(context.Background(), entry)
				if err != nil {
					t.Fatal(err)
				}
				mu.Lock()
				defer mu.Unlock()
				want := map[string]int{"GET /entry.js": 1, "GET /api/known": 1, "GET /api/filter": 1}
				if html {
					want["GET /"] = 1
				}
				if len(hits) != len(want) {
					t.Fatalf("unexpected requests: got %v want %v", hits, want)
				}
				for request, count := range want {
					if hits[request] != count {
						t.Fatalf("request %s: got %d want %d", request, hits[request], count)
					}
				}
				templates, unknownMethod, unauthorized := 0, false, false
				for _, r := range results {
					u, _ := url.Parse(r.URL)
					if strings.HasPrefix(u.Path, "/api/items/") {
						if r.StatusCode != 0 || r.Confidence != "template" {
							t.Fatalf("template sent or evidence lost: %+v", r)
						}
						templates++
					}
					unknownMethod = unknownMethod || u.Path == "/api/unknown-method" && r.Method == "" && r.StatusCode == 0
					unauthorized = unauthorized || u.Path == "/api/known" && r.StatusCode == 401
				}
				if templates != 2 || !unknownMethod || !unauthorized {
					t.Fatalf("missing evidence: templates=%d unknownMethod=%t unauthorized=%t", templates, unknownMethod, unauthorized)
				}
			})
		}
	}
}

func TestCompleteRequestTargetKeepsConcreteQueryValues(t *testing.T) {
	for _, tc := range []struct {
		raw  string
		want bool
	}{
		{"/api/items/{id}", false},
		{"/api/items/%257Bid%257D", false},
		{"/api/items/EXPR", false},
		{"/api/items?q=EXPR", false},
		{"/api/items?q=%257Bid%257D", false},
		{"/api/items?filter=%7B%22name%22%3A%22a%26b%22%7D", true},
		{"/api/items?filter=%7B%22name%22%3A%22undefined%22%7D", true},
		{"/api/items?progress=100%25", true},
		{"/api/items?q=blue", true},
		{"/api/EXPRESSION?q=not-undefined", true},
		{"/api/undefined-behavior", true},
	} {
		if got := completeRequestTarget(tc.raw); got != tc.want {
			t.Errorf("%q complete=%t want=%t", tc.raw, got, tc.want)
		}
	}
}
