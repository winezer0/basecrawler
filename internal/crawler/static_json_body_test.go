package crawler

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
)

func TestStaticJSONBodySurvivesScriptAndMapWithoutPOST(t *testing.T) {
	var mu sync.Mutex
	var hits []string
	source := `fetch('/submit',{method:'POST',headers:{'Content-Type':'application/json'},body:JSON.stringify({query:'blue'})});fetch('/submit',{method:'POST',headers:{'Content-Type':'application/json'},body:JSON.stringify({query:'green'})});`
	for _, mapEntry := range []bool{false, true} {
		t.Run(fmt.Sprint(mapEntry), func(t *testing.T) {
			hits = nil
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				mu.Lock()
				hits = append(hits, r.Method+" "+r.URL.Path)
				mu.Unlock()
				if r.URL.Path == "/entry.js.map" {
					w.Header().Set("Content-Type", "application/json")
					_ = json.NewEncoder(w).Encode(map[string]any{"version": 3, "sources": []string{"source.ts"}, "sourcesContent": []string{source}, "names": []string{}, "mappings": ""})
				} else {
					w.Header().Set("Content-Type", "text/javascript")
					if mapEntry {
						fmt.Fprint(w, "void 0;\n//# sourceMappingURL=entry.js.map")
					} else {
						fmt.Fprint(w, source)
					}
				}
			}))
			defer server.Close()
			opts := testNoProbeOptions()
			opts.Scope, opts.Concurrency = ScopeSameHost, 1
			opts.MaxDepth, opts.MaxResourceDepth = 2, 8
			opts.FollowRobots, opts.FollowSitemap, opts.FollowLLMS = false, false, false
			opts.JSEngine, opts.ProbeConditionalGET = JSEngineGoja, true
			c, err := New(opts)
			if err != nil {
				t.Fatal(err)
			}
			defer c.Close()
			results, err := c.Crawl(context.Background(), server.URL+"/entry.js")
			if err != nil {
				t.Fatal(err)
			}
			bodies := map[string]bool{}
			for _, r := range results {
				if !strings.HasSuffix(r.URL, "/submit") {
					continue
				}
				if r.StaticRequestBody == nil || r.RequestBody != nil || r.StatusCode != 0 ||
					r.Method != "POST" || r.Evidence != "request-call" || r.Headers["Content-Type"] != "application/json" {
					t.Fatalf("contract changed or observed evidence invented: %+v", r)
				}
				bodies[*r.StaticRequestBody] = true
			}
			if len(bodies) != 2 || !bodies[`{"query":"blue"}`] || !bodies[`{"query":"green"}`] {
				t.Fatalf("distinct bodies lost: %v", bodies)
			}
			mu.Lock()
			defer mu.Unlock()
			for _, hit := range hits {
				if !strings.HasPrefix(hit, "GET /entry.js") {
					t.Fatalf("unexpected request: %s", hit)
				}
			}
			if len(hits) != 1+boolCount(mapEntry) {
				t.Fatalf("unexpected requests: %v", hits)
			}
		})
	}
}

func boolCount(value bool) int {
	if value {
		return 1
	}
	return 0
}
